"""Read what a harness costs by itself, for scripts/bench-compare.py many and start.

A desktop app does its work in a service behind its window. Here each harness
holds its Sessions as such an app does: in one service where it has one, and in a
process for each Session where it has none. Every Session gets the same reply at
the same pace from a provider on this machine, and a client reads all of it.

There is no window and no tool runs, so this is what the streams cost a harness.

The mode start gives a command one prompt, which the same provider answers at
once. What is left is the harness's own time, from its start to its end.
"""

import contextlib
import json
import os
import subprocess
import sys
import threading
import time
import urllib.request
from pathlib import Path

from bench_crowds import CROWDS, end, free_port
from bench_harness import READY_WITHIN_S, answers, wait_for
from bench_proc import footprint_mb, read_trees

SIZES = (1, 12, 50)
SETTLE_S = 5  # once every Session streams, and once every Session has ended
SAMPLE_S = 15  # of the time in which all of them stream
REPLY_S = 35  # long enough for the slowest start, and for both of these
START_WITHIN_S = 120  # after which a command that did not end is killed


@contextlib.contextmanager
def provider():
    """Serve the replies in a process of its own, and give its port."""
    port = free_port()
    script = Path(__file__).with_name("bench_provider.py")
    process = subprocess.Popen([sys.executable, str(script), str(port)])
    try:
        wait_for(lambda: answers(f"http://127.0.0.1:{port}"))
        yield port
    finally:
        end([process])


def ask(port, path):
    """Ask the provider."""
    url = f"http://127.0.0.1:{port}{path}"
    with urllib.request.urlopen(url, timeout=READY_WITHIN_S) as answer:
        return json.load(answer)


def last(port, seconds):
    """Set for how long the next long replies stream."""
    ask(port, f"/seconds/{seconds}")


def replies(port):
    """Count the long replies that are on their way, and those that are done."""
    said = ask(port, "/count")
    return said["open"], said["done"]


def read_many(harness, folder, port, size):
    """Read a harness with so many Sessions at work, and then at rest."""
    crowd = CROWDS[harness.id](harness, folder, port)
    done = replies(port)[1]

    def now():
        return read_trees([each.pid for each in crowd.started], harness.home)

    try:
        crowd.settle()
        crowd.open()
        for _ in range(size):
            crowd.send()
        wait_for(lambda: replies(port) == (size, done))
        time.sleep(SETTLE_S)
        before = now()
        time.sleep(SAMPLE_S)
        after = now()
        if not after.pids:
            raise ValueError(f"{harness.id}: no process left during streaming")
        work = footprint_mb(after.pids)
        if replies(port) != (size, done):
            raise SystemExit(f"{harness.id}: a reply ended before the reading did")
        wait_for(lambda: replies(port) == (0, done + size))
        # The provider numbers its replies from zero. Its last write can finish
        # before the harness delivers that reply to its client.
        expected = range(done, done + size)
        wait_for(lambda: all(number in crowd.ear.ended for number in expected))
        time.sleep(SETTLE_S)
        rest = now()
        return {
            "sessions": size,
            "how": crowd.how,
            "processes": len(after.pids),
            "footprint_mb": round(work, 1),
            "rss_mb": round(after.rss_mb, 1),
            "cpu_pct": round((after.cpu_s - before.cpu_s) / SAMPLE_S * 100, 1),
            "rest_mb": round(footprint_mb(rest.pids), 1),
        }
    finally:
        crowd.close()


def read_start(harness, folder, port):
    """Read the time of one command whose reply comes at once."""
    with contextlib.closing(CROWDS[harness.id](harness, folder, port)) as crowd:
        crowd.settle()
        done = replies(port)[1]
        began = time.monotonic()
        process = crowd.start(crowd.once())
        process.stdin.close()
        limit = threading.Timer(START_WITHIN_S, process.kill)
        limit.start()
        try:
            _, status, used = os.wait4(process.pid, 0)
            took = time.monotonic() - began
            process.returncode = os.waitstatus_to_exitcode(status)
        finally:
            limit.cancel()
    if process.returncode or replies(port) != (0, done + 1):
        raise SystemExit(f"{harness.id} did not answer the prompt")
    return {"wall_s": round(took, 3), "cpu_s": round(used.ru_utime + used.ru_stime, 3)}
