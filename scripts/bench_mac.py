"""Give a desktop app a home of its own on macOS, for scripts/bench_apps.py.

A person may have the same app open while it is measured. What is here keeps the
two apart: the app under measure gets an empty home with an empty keychain, runs
from a place where it updates no copy of the person, and leaves no settings.
"""

import contextlib
import json
import os
import pathlib
import shutil
import subprocess

LIBRARY = pathlib.Path.home() / "Library"
# An app names these after itself, in the real home whatever home it was given.
TRACES = (
    "HTTPStorages/{}",
    "Caches/{}",
    "WebKit/{}",
    "Saved Application State/{}.savedState",
)
SETTINGS = "Preferences/{}.plist"
IMAGE_S = 45  # for one try at an image, which takes a few seconds
IMAGE_TRIES = 3
LOOK = pathlib.Path(__file__).with_name("bench-windows.js")
FRONT = """ObjC.import("AppKit");
const app = $.NSRunningApplication.runningApplicationWithProcessIdentifier(%d);
if (!app.isNil()) app.activateWithOptions($.NSApplicationActivateAllWindows);"""


def _quietly(*command, **more):
    subprocess.run(command, check=True, stdout=subprocess.DEVNULL, **more)


def new_home(home):
    """Make an empty home, with the empty keychain that every person has.

    An app that finds no keychain in its home asks for one in a dialog.
    """
    keychain = home / "Library" / "Keychains" / "login.keychain-db"
    keychain.parent.mkdir(parents=True)
    given = environment(home)
    _quietly("security", "create-keychain", "-p", "", str(keychain), env=given)
    _quietly("security", "set-keychain-settings", str(keychain), env=given)


def environment(home):
    """Name what an app finds around it when a person opens it, and no more."""
    kept = {name: os.environ[name] for name in ("USER", "LOGNAME", "TMPDIR", "SHELL")}
    return kept | {
        "HOME": str(home),
        "CFFIXED_USER_HOME": str(home),
        "PATH": "/usr/bin:/bin:/usr/sbin:/sbin",
    }


@contextlib.contextmanager
def in_place(bundle, _):
    """Run a bundle where it is, for an app that refuses to run elsewhere."""
    yield bundle


@contextlib.contextmanager
def copied(bundle, folder):
    """Run a copy of a bundle, for an app that needs to write beside itself."""
    _quietly("cp", "-R", str(bundle), str(folder))
    yield folder / bundle.name


@contextlib.contextmanager
def read_only(bundle, folder):
    """Copy a bundle into a read-only image, where it cannot update itself.

    An update would change what is measured, and would take the place of an
    update that waits for the person's own copy of the app.
    """
    image, mounted = folder / "image.dmg", folder / "image"
    _make_image(bundle, image)
    held = ("hdiutil", "attach", "-quiet", "-readonly", "-nobrowse", "-mountpoint")
    _quietly(*held, str(mounted), str(image))
    try:
        yield mounted / bundle.name
    finally:
        _quietly("hdiutil", "detach", "-quiet", "-force", str(mounted))


def _make_image(bundle, image):
    """Make an image, again when hdiutil hangs, as it does now and then."""
    kind = ("-quiet", "-ov", "-format", "UDRO", "-fs", "HFS+")
    made = ("hdiutil", "create", *kind, "-srcfolder", str(bundle), str(image))
    for left in reversed(range(IMAGE_TRIES)):
        try:
            return _quietly(*made, timeout=IMAGE_S)
        except subprocess.TimeoutExpired:
            if not left:
                raise


@contextlib.contextmanager
def no_traces(identifiers):
    """Remove what apps wrote into the real home, unless it was there before."""
    names = list(identifiers)
    traces = [LIBRARY / each.format(name) for name in names for each in TRACES]
    new = [trace for trace in traces if not trace.exists()]
    unset = [name for name in names if not (LIBRARY / SETTINGS.format(name)).exists()]
    try:
        yield
    finally:
        for trace in filter(pathlib.Path.is_dir, new):
            shutil.rmtree(trace)
        # macOS writes the file of the settings later, so nobody looks for it.
        for name in unset:
            told = ("defaults", "delete", name)
            subprocess.run(told, stderr=subprocess.DEVNULL, check=False)


@contextlib.contextmanager
def lit():
    """Keep the display on, since nobody touches the machine for minutes."""
    held = subprocess.Popen(["caffeinate", "-di"])
    try:
        yield
    finally:
        held.terminate()
        held.wait()


def bring_forward(pid):
    """Put an app in front of the others, as a click on its icon does.

    It does nothing for an app so new that macOS does not list it yet.
    """
    _quietly("osascript", "-l", "JavaScript", "-e", FRONT % pid)


def look():
    """Say whether the screen is locked, and which processes show a window."""
    told = subprocess.run(
        ["osascript", "-l", "JavaScript", str(LOOK)],
        capture_output=True,
        text=True,
        check=True,
    ).stdout
    seen = json.loads(told)
    return seen["locked"], set(seen["shown"])
