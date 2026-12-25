"""Read desktop apps at rest, for scripts/bench-compare.py apps.

Gotato Desktop, OpenCode Desktop and Pi Roam start together in every round,
each in an empty home, and are read over the same minute. None is signed in and
none holds a conversation. Claude and Codex belong to the person at the machine:
they are read as they run, and never compared with the three.

A window opens for each of the three. The bundles come from /Applications, or
from the folder that GOTATO_BENCH_APPS names.
"""

import os
import pathlib
import plistlib
import re
import signal
import subprocess
import time
from typing import NamedTuple

from bench_harness import code_version
from bench_proc import Tree, end_all, idle_readings, processes

ROOT = pathlib.Path(__file__).resolve().parent.parent
FOLDERS = [os.environ.get("GOTATO_BENCH_APPS", ""), "/Applications"]
SETTLE_S = 60  # the first start of an app may unpack a runtime
SAMPLE_S = 60
END_S = 5  # that an app has to leave by itself

OPENED = {"opencode": "OpenCode.app", "pi": "Pi Roam.app"}
RUNNING = {"claude": "Claude.app", "codex": "ChatGPT.app"}


class App(NamedTuple):
    """An app that is open: what a reading calls it, and what counts with it."""

    id: str
    version: str
    state: str
    tree: Tree


def _bundle(name):
    for folder in filter(None, FOLDERS):
        path = pathlib.Path(folder, name)
        if path.exists():
            return path.resolve()
    raise SystemExit(f"{name} is in none of {', '.join(filter(None, FOLDERS))}")


def _main_processes(bundle):
    """List the processes of a bundle that no other process of it started."""
    inside = re.compile(re.escape(f"{bundle}/Contents/MacOS/"))
    parents = {pid: up for pid, up, command in processes() if inside.match(command)}
    return {pid for pid, up in parents.items() if up not in parents}


def _version(bundle):
    info = plistlib.loads((bundle / "Contents" / "Info.plist").read_bytes())
    return "v" + info["CFBundleShortVersionString"]


def _opened(name, bundle, home):
    """Start a bundle of its own in an empty home, behind the other windows."""
    home.mkdir(parents=True)
    before = _main_processes(bundle)
    homes = [f"HOME={home}", f"CFFIXED_USER_HOME={home}"]
    given = [part for each in homes for part in ("--env", each)]
    subprocess.run(["open", "-n", "-g", *given, "-a", str(bundle)], check=True)
    while not (new := _main_processes(bundle) - before):
        time.sleep(0.2)
    version = code_version() if name == "gotato" else _version(bundle)
    return App(name, version, "fresh", Tree(sorted(new), home))


def _running():
    """Find the apps of the person that are read as they are."""
    for name, bundle in RUNNING.items():
        path = pathlib.Path("/Applications", bundle)
        if roots := path.exists() and sorted(_main_processes(path)):
            yield App(name, _version(path), "in use", Tree(roots))


def _close(app):
    for wait, how in ((END_S, signal.SIGTERM), (0, signal.SIGKILL)):
        for pid in app.tree.roots:
            if any(pid == each for each, _, _ in processes()):
                os.kill(pid, how)
        time.sleep(wait)
    end_all(app.tree.home)


def build(work):
    """Build Gotato Desktop as the bundle that a person installs."""
    bundle = work / "Gotato.app"
    script = ROOT / "scripts" / "desktop-app.sh"
    subprocess.run(
        [str(script), "--out", str(bundle)], check=True, stdout=subprocess.DEVNULL
    )
    return bundle.resolve()


def one_round(gotato, homes):
    """Open the three, let them settle, and read every app over one minute."""
    bundles = {"gotato": gotato} | {id_: _bundle(app) for id_, app in OPENED.items()}
    ours = []
    try:
        for name, bundle in bundles.items():
            ours.append(_opened(name, bundle, homes / name))
        time.sleep(SETTLE_S)
        apps = [*ours, *_running()]
        readings = idle_readings([app.tree for app in apps], SAMPLE_S)
        for app, reading in zip(apps, readings, strict=True):
            named = {"id": app.id, "version": app.version, "state": app.state}
            yield named | reading
    finally:
        for app in ours:
            _close(app)
