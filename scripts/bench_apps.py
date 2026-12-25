"""Read desktop apps at rest, for scripts/bench-compare.py apps.

Every app is read in the same state: opened in a home of its own that holds no
account and no conversation, on its first screen, over the same minute as the
others. Each has started once before in that home, since a first start may
download a runtime, and each is in front of the others in one of the rounds.

An app that a person has open stays open and is not read. The one under measure
runs beside it, in the ways that scripts/bench_mac.py gives. It has a folder of
its own with its home and its bundle, so a service that it leaves behind is
known by its command, and counts.

The windows open on the screen, which must be unlocked: Codex shows none before
it was in front once, and on a locked screen no app is. The bundles come from
/Applications, or from the folder that GOTATO_BENCH_APPS names.
"""

import contextlib
import logging
import os
import pathlib
import plistlib
import re
import signal
import subprocess
import time
from collections.abc import Callable
from typing import NamedTuple

from bench_harness import code_version
from bench_mac import (
    bring_forward,
    copied,
    environment,
    in_place,
    lit,
    look,
    new_home,
    no_traces,
    read_only,
)
from bench_proc import (
    Tree,
    end_all,
    footprint_mb,
    idle_readings,
    processes,
    read_trees,
)

LOG = logging.getLogger("bench")
ROOT = pathlib.Path(__file__).resolve().parent.parent
FOLDERS = [os.environ.get("GOTATO_BENCH_APPS", ""), "/Applications"]
START_S = 30  # that an app has to show a process, and then a window
GROWS_S = 20  # a home that did not grow for so long has what its app installs
SET_UP_S = 1800  # a first start may download more than a gigabyte
SETTLE_S = 60
SAMPLE_S = 60
END_S = 5  # that an app has to leave by itself, and then its services
SUPPORT = "{home}/Library/Application Support"


class Start(NamedTuple):
    """How an app starts beside the one that a person has open."""

    bundle: str
    variables: tuple = ()
    arguments: tuple = ()
    settings: tuple = ()  # the files that its home holds, each with its text
    place: Callable = read_only  # gives the bundle to run


STARTS = {
    # Its service has one port on a machine, which that of a person may hold.
    "opencode": Start(
        "OpenCode.app",
        settings=((".config/opencode/service.json", '{"port": 49399}'),),
    ),
    # From a read-only place it starts without its service, and with no page.
    "pi": Start("Pi Roam.app", place=copied),
    "claude": Start("Claude.app", arguments=(f"--user-data-dir={SUPPORT}/Claude",)),
    # It offers to install itself when it runs from anywhere else.
    "codex": Start(
        "ChatGPT.app",
        variables=(
            f"CODEX_ELECTRON_USER_DATA_PATH={SUPPORT}/Codex",
            "CODEX_HOME={home}/.codex",
            "CODEX_SPARKLE_ENABLED=false",
        ),
        place=in_place,
    ),
}


class App(NamedTuple):
    """An app under measure: what a reading calls it, its bundle and its folder."""

    id: str
    version: str
    bundle: pathlib.Path
    folder: pathlib.Path
    start: Start

    @property
    def home(self):
        """Name the home that it runs in."""
        return self.folder / "home"


def _found(name):
    for folder in filter(None, FOLDERS):
        path = pathlib.Path(folder, name)
        if path.exists():
            return path.resolve()
    raise SystemExit(f"{name} is in none of {', '.join(filter(None, FOLDERS))}")


def _told(bundle, key):
    return plistlib.loads((bundle / "Contents" / "Info.plist").read_bytes())[key]


def _built(folder):
    """Build Gotato Desktop as the bundle that a person installs."""
    bundle = folder / "Gotato.app"
    script = ROOT / "scripts" / "desktop-app.sh"
    subprocess.run(
        [str(script), "--out", str(bundle)], check=True, stdout=subprocess.DEVNULL
    )
    return bundle


@contextlib.contextmanager
def ready(work):
    """Give every app a bundle and a home where its first start is behind it."""
    _need_the_screen()
    with contextlib.ExitStack() as held:
        held.enter_context(lit())
        ours = _built(work / "gotato")
        start = Start(ours.name)
        apps = [App("gotato", code_version(), ours, work / "gotato", start)]
        for id_, start in STARTS.items():
            bundle, folder = _found(start.bundle), work / id_
            folder.mkdir()
            version = "v" + _told(bundle, "CFBundleShortVersionString")
            placed = held.enter_context(start.place(bundle, folder))
            apps.append(App(id_, version, placed, folder, start))
        held.enter_context(
            no_traces(_told(app.bundle, "CFBundleIdentifier") for app in apps)
        )
        for app in apps:
            _give_home(app)
        with _opened(apps):
            _wait_until_set_up([app.home for app in apps])
        yield apps


def _need_the_screen():
    if look()[0]:
        raise SystemExit("the screen is locked, and an app at rest there reads low")


def _give_home(app):
    new_home(app.home)
    for name, text in app.start.settings:
        path = app.home / name
        path.parent.mkdir(parents=True)
        path.write_text(text)


def _size(home):
    said = subprocess.run(["du", "-sk", home], capture_output=True, check=False).stdout
    return int(said.split()[0])


def _wait_until_set_up(homes):
    """Wait until no app adds to its home, since a first start may download."""
    sizes = []
    for _ in range(SET_UP_S // GROWS_S):
        time.sleep(GROWS_S)
        before, sizes = sizes, [_size(home) >> 10 for home in homes]
        LOG.info("the homes hold %s MB", sizes)
        if sizes == before:
            return
    raise SystemExit("an app still adds to its home after its first start")


def _main_processes(bundle):
    """List the processes of a bundle that no other process of it started."""
    inside = re.compile(re.escape(f"{bundle.resolve()}/Contents/MacOS/"))
    parents = {pid: up for pid, up, command in processes() if inside.match(command)}
    return {pid for pid, up in parents.items() if up not in parents}


def _eventually(what, found):
    """Return what a call finds, once it finds something."""
    until = time.monotonic() + START_S
    while not (it := found()):
        if time.monotonic() > until:
            raise SystemExit(f"{what} after {START_S} s")
        time.sleep(0.2)
    return it


def _open(app):
    """Open an app as a person does, which brings its window to the front."""
    before = _main_processes(app.bundle)
    around = [part.format(home=app.home) for part in app.start.variables]
    given = [part.format(home=app.home) for part in app.start.arguments]
    named = [f"CFFIXED_USER_HOME={app.home}", *around]
    command = ["open", "-n", *(part for each in named for part in ("--env", each))]
    command += ["-a", str(app.bundle), *(["--args", *given] if given else [])]
    subprocess.run(command, check=True, env=environment(app.home))
    return Tree(
        sorted(
            _eventually(
                f"{app.id} shows no process",
                lambda: _main_processes(app.bundle) - before,
            )
        ),
        app.folder,
    )


@contextlib.contextmanager
def _opened(apps):
    """Open apps one after the other, and close them all whatever happens."""
    trees = []
    try:
        for app in apps:
            tree = _open(app)
            trees.append(tree)
            _eventually(
                f"{app.id} shows no window", lambda roots=tree.roots: _shows(roots)
            )
        yield trees
    finally:
        _close(trees)


def _shows(roots):
    """Look for the window of an app, which may wait until the app is in front."""
    if not (found := look()[1] & set(roots)):
        bring_forward(roots[0])
    return found


def _close(trees):
    """Ask apps to leave, then the services they left, and end what stays."""
    roots = {pid for tree in trees for pid in tree.roots}
    _signal(roots, signal.SIGTERM)
    time.sleep(END_S)
    left = {pid for tree in trees for pid in read_trees([], tree.home).pids}
    _signal(left, signal.SIGTERM)
    time.sleep(END_S)
    _signal(roots, signal.SIGKILL)
    for tree in trees:
        end_all(tree.home)


def _signal(pids, how):
    for pid in pids.intersection(pid for pid, _, _ in processes()):
        with contextlib.suppress(ProcessLookupError):
            os.kill(pid, how)


def one_round(apps, number):
    """Open every app, let them settle, and read them all over one minute."""
    turn = number % len(apps)
    apps = apps[turn:] + apps[:turn]
    with _opened(apps) as trees:
        bring_forward(trees[-1].roots[0])
        time.sleep(SETTLE_S)
        early = [footprint_mb(read_trees(*tree).pids) for tree in trees]
        readings = idle_readings(trees, SAMPLE_S)
        _need_the_screen()
        for app, reading, before in zip(apps, readings, early, strict=True):
            named = {"id": app.id, "version": app.version}
            yield named | reading | {"footprint_before_mb": round(before, 1)}
