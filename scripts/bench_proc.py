"""Read the memory, the processes and the CPU time of process trees on macOS.

scripts/bench-compare.py measures every harness through this module, so all
of them are counted in the same way.
"""

import contextlib
import ctypes
import os
import re
import signal
import subprocess
import threading
import time
from collections import defaultdict
from typing import NamedTuple

SAMPLE_EVERY_S = 0.1
WEB_VIEW = "com.apple.WebKit."  # in the path of each process of a web view
MB_OF_UNIT = {"B": 1 / 1024**2, "KB": 1 / 1024, "MB": 1, "GB": 1024}


class Tree(NamedTuple):
    """The processes that count as one program: its first ones and its home."""

    roots: list
    home: object = None


class Trees(NamedTuple):
    """What some processes and everything under them hold at one moment."""

    pids: list
    rss_mb: float
    cpu_s: float


def _seconds(clock):
    """Read a CPU time of ps, as 62:03.45."""
    total = 0.0
    for part in clock.split(":"):
        total = total * 60 + float(part)
    return total


def _listing():
    """Yield the pid, parent, memory, CPU time and command of each process."""
    listing = subprocess.run(
        ["ps", "-axo", "pid=,ppid=,stat=,rss=,time=,args="],
        capture_output=True,
        text=True,
        check=True,
    ).stdout
    for line in listing.splitlines():
        pid, parent, state, rss, clock, *command = line.split(None, 5)
        if not state.startswith("Z"):
            yield int(pid), int(parent), int(rss), _seconds(clock), "".join(command)


def processes():
    """List the pid, the parent and the command of every process."""
    return [(pid, parent, command) for pid, parent, _, _, command in _listing()]


def _app_of(pid):
    """Name the app that macOS holds responsible for a process."""
    return ctypes.CDLL(None).responsibility_get_pid_responsible_for_pid(pid)


def read_trees(roots, home=None):
    """Sum the processes under roots, and those that left them but run from home.

    A program may start a service that outlives it and has no parent. The web
    views of an app count with it too, though macOS starts them outside its tree.
    An app that a person runs has no home here, so a service it left is missed.
    """
    children, held, left = defaultdict(list), {}, list(roots)
    for pid, parent, rss, cpu, command in _listing():
        children[parent].append(pid)
        held[pid] = (rss, cpu)
        if home and str(home) in command:
            left.append(pid)
        if WEB_VIEW in command:
            children[_app_of(pid)].append(pid)
    pids = set()
    while left:
        pid = left.pop()
        if pid in held and pid not in pids:
            pids.add(pid)
            left += children[pid]
    return Trees(
        sorted(pids),
        sum(held[pid][0] for pid in pids) / 1024,
        sum(held[pid][1] for pid in pids),
    )


def end_all(folder):
    """End every process that was started from a folder and still runs."""
    for pid, _, _, _, command in _listing():
        if str(folder) in command and pid != os.getpid():
            with contextlib.suppress(ProcessLookupError):
                os.kill(pid, signal.SIGKILL)


def footprint_mb(pids):
    """Sum what macOS charges to each process, its physical footprint."""
    if not pids:
        return 0.0
    listing = subprocess.run(
        ["footprint", *map(str, pids)], capture_output=True, text=True, check=True
    ).stdout
    found = re.findall(r"phys_footprint: +([\d.]+) (B|KB|MB|GB)", listing)
    if len(found) != len(pids):
        raise ValueError(f"footprint reported {len(found)} of {len(pids)} processes")
    return sum(float(value) * MB_OF_UNIT[unit] for value, unit in found)


class Peak:
    """The highest memory and process count of a harness while it is open.

    roots may grow while it samples. The memory is a sum of resident sizes at
    one moment, so a page that two processes share counts twice.
    """

    def __init__(self, roots, home):
        """Prepare to watch the trees under roots, and what runs from home."""
        self.rss_mb = 0.0
        self.processes = 0
        self._roots, self._home = roots, home
        self._done = threading.Event()
        self._thread = threading.Thread(target=self._sample)

    def _sample(self):
        while not self._done.is_set():
            began = time.monotonic()
            now = read_trees(list(self._roots), self._home)
            self.rss_mb = max(self.rss_mb, now.rss_mb)
            self.processes = max(self.processes, len(now.pids))
            self._done.wait(max(0, SAMPLE_EVERY_S - (time.monotonic() - began)))

    def __enter__(self):
        """Start to sample."""
        self._thread.start()
        return self

    def __exit__(self, *_):
        """Stop, and keep the highest values."""
        self._done.set()
        self._thread.join()


def idle_readings(trees, seconds, wait=time.sleep):
    """Read trees at rest over the same seconds: memory at the end, and CPU."""
    before = [read_trees(*tree) for tree in trees]
    wait(seconds)
    after = [read_trees(*tree) for tree in trees]
    return [
        {
            "processes": len(now.pids),
            "footprint_mb": round(footprint_mb(now.pids), 1),
            "rss_mb": round(now.rss_mb, 1),
            "idle_cpu_pct": round(max(0, now.cpu_s - then.cpu_s) / seconds * 100, 2),
            "sample_s": seconds,
        }
        for then, now in zip(before, after, strict=True)
    ]
