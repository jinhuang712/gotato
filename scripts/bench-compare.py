#!/usr/bin/env python3
"""Measure Gotato beside other agent harnesses on this machine.

It sets no limit and fails on no number. Every harness starts in an empty
home and works on one model, so none carries a person's own settings.

  cli     one small file-edit task through the headless command of each
          harness: wall time, peak memory, processes and tokens
  dozen   12 of these commands at work at the same time
  daemon  12 Sessions of one Gotato Daemon, sent over HTTP with no command
  many    1, 12 and 50 Sessions at work in the service of each harness, on a
          provider of our own that gives all of them one reply at one pace
  start   one prompt that the same provider answers at once: the command's own
          time
  tui     each terminal interface at rest on its prompt, with no model call
  apps    five desktop apps at rest, opened together in empty homes. Their
          windows come to the front of the screen, which must be unlocked

The rounds of cli and dozen take turns between the harnesses, so a slow
minute of the provider does not fall on one of them alone. The mode apps has a
round for each app, which opens last in it and stays in front. Each reading is
one line of JSON in <out-dir>/<mode>.jsonl, beside the log of its command.

Usage: scripts/bench-compare.py cli|dozen|daemon|many|start|tui|apps [out-dir]
"""

import argparse
import contextlib
import http.client
import json
import logging
import os
import pathlib
import re
import socket
import subprocess
import tempfile
import time

import bench_apps
import bench_many
from bench_harness import (
    MODEL,
    PROVIDER,
    TASK,
    Claude,
    Codex,
    Gotato,
    OpenCode,
    Pi,
)
from bench_proc import Peak, Tree, end_all, idle_readings, read_trees
from bench_terminal import Terminal

LOG = logging.getLogger("bench")
ROOT = pathlib.Path(__file__).resolve().parent.parent
OUT = ROOT / "notes" / "bench"
ROUNDS = int(os.environ.get("GOTATO_BENCH_ROUNDS", "3"))
STARTS = 10  # of each command, since one takes about a second
TASKS = 12  # at the same time
STAGGER_S = 0.25  # between two starts, so 12 at work are not 12 at one instant
COOLDOWN_S = 60  # after each dozen, since the provider limits calls per minute
SETTLE_S = 8  # before a program counts as at rest
TUI_SAMPLE_S = 20
BUSY = 0.5  # the load per CPU above which a reading waits


class Bench:
    """One measurement: the harnesses, where they work and where readings go."""

    def __init__(self, work, out, mode):
        """Build Gotato and give each harness an empty home under work."""
        self.work, self.out, self.mode = work, out, mode
        self.readings = out / f"{mode}.jsonl"
        self.readings.write_text("", encoding="utf-8")
        homes = work / "homes"
        homes.mkdir()
        binary = work / "gotato"
        build = ["go", "build", "-o", str(binary), "./gotato"]
        env = os.environ | {"CGO_ENABLED": "0"}
        subprocess.run(build, cwd=ROOT / "harness" / "cmd", env=env, check=True)
        # The provider of these modes is our own, so none of them reads a real key.
        key = "none" if mode in ("many", "start") else None
        self.gotato = Gotato(homes, str(binary), key)
        self.harnesses = [
            self.gotato,
            *(kind(homes, key=key) for kind in (Claude, Codex, OpenCode, Pi)),
        ]

    def folder(self, name):
        """Make a folder that holds the task's input."""
        folder = self.work / name
        folder.mkdir()
        (folder / "list.txt").write_text("alpha\nbeta\ngamma\n", encoding="utf-8")
        return folder

    def log(self, name):
        """Name the file that keeps what a command printed."""
        return self.out / f"{self.mode}-{name}.log"

    def write(self, harness, **reading):
        """Keep one reading, and show it."""
        line = {"id": harness.id, "version": harness.version(), **reading}
        text = json.dumps(line)
        LOG.info(text)
        with self.readings.open("a", encoding="utf-8") as kept:
            kept.write(text + "\n")


def start(harness, command, folder, log):
    """Start a command of a harness in a folder; its errors go beside its log."""
    with log.open("w") as said, log.with_suffix(".err").open("w") as errors:
        return subprocess.Popen(
            command,
            cwd=folder,
            env=harness.env(),
            stdin=subprocess.DEVNULL,
            stdout=said,
            stderr=errors,
        )


def solved(folder):
    """Say whether the task's file holds the three words in the right order."""
    written = folder / "sorted.md"
    words = (
        re.findall("alpha|beta|gamma", written.read_text()) if written.exists() else []
    )
    return words == ["gamma", "beta", "alpha"]


def refused(log):
    """Say whether a command reported the provider's limit of calls per minute."""
    said = log.read_text(errors="replace") + log.with_suffix(".err").read_text()
    return bool(re.search("too many requests|rate limit exceeded", said, re.IGNORECASE))


def quiet():
    """Wait until the machine is calm enough for a reading, and return its load."""
    limit = (os.cpu_count() or 1) * BUSY
    while os.getloadavg()[0] > limit:
        LOG.info("waiting for a calm machine: load %.1f", os.getloadavg()[0])
        time.sleep(15)
    return round(os.getloadavg()[0], 1)


def cli(bench):
    """Read one task at a time; an uncounted first task fills each home."""
    for harness in bench.harnesses:
        _one_task(bench, harness, 0)
    for number in range(1, ROUNDS + 1):
        for harness in bench.harnesses:
            load = quiet()
            bench.write(
                harness, run=number, load=load, **_one_task(bench, harness, number)
            )


def _one_task(bench, harness, number):
    name = f"{harness.id}-{number}"
    folder, log = bench.folder(name), bench.log(name)
    began = time.monotonic()
    process = start(harness, harness.one_task(), folder, log)
    with Peak([process.pid], harness.home) as peak:
        status = process.wait()
    took = time.monotonic() - began
    tokens = harness.tokens(log.read_text(encoding="utf-8")) if status == 0 else None
    return {
        "wall_s": round(took, 2),
        "peak_rss_mb": round(peak.rss_mb, 1),
        "processes": peak.processes,
        "prompt_tokens": tokens and tokens.prompt,
        "cached_tokens": tokens and tokens.cached,
        "output_tokens": tokens and tokens.output,
        "passed": int(solved(folder)),
    }


def dozen(bench):
    """Read 12 commands at work together; a server starts before the clock."""
    for harness in bench.harnesses:
        _one_task(bench, harness, 0)
    for number in range(1, ROUNDS + 1):
        for harness in bench.harnesses:
            load = quiet()
            bench.write(
                harness, round=number, load=load, **_dozen_of(bench, harness, number)
            )
            time.sleep(COOLDOWN_S)


def _dozen_of(bench, harness, number):
    names = [f"{harness.id}-{number}-{task}" for task in range(1, TASKS + 1)]
    folders = [bench.folder(name) for name in names]
    with harness.server(bench.log(f"{harness.id}-{number}-server")) as server:
        if server:
            time.sleep(SETTLE_S)
        roots = [server.pid] if server else []
        reading = (
            {"idle_rss_mb": round(read_trees(roots, harness.home).rss_mb, 1)}
            if server
            else {}
        )
        began = time.monotonic()
        started = []
        with Peak(roots, harness.home) as peak:
            for name, folder in zip(names, folders, strict=True):
                command = harness.shared_task(server)
                started.append(start(harness, command, folder, bench.log(name)))
                roots.append(started[-1].pid)
                time.sleep(STAGGER_S)
            for process in started:
                process.wait()
        took = time.monotonic() - began
    return reading | {
        "wall_s": round(took, 2),
        "peak_rss_mb": round(peak.rss_mb, 1),
        "processes": peak.processes,
        "passed": sum(map(solved, folders)),
        "refused": sum(refused(bench.log(name)) for name in names),
    }


class DaemonClient:
    """The Daemon's routes, over its Unix socket."""

    def __init__(self, path):
        """Remember where the Daemon listens."""
        self.path = str(path)

    def ask(self, route, body=None):
        """Call a route, with a body as a POST, and return its JSON."""
        link = http.client.HTTPConnection("daemon")
        link.sock = socket.socket(socket.AF_UNIX)
        link.sock.connect(self.path)
        with contextlib.closing(link):
            method, sent = ("GET", None) if body is None else ("POST", json.dumps(body))
            link.request(
                method,
                f"/daemon/v1/{route}",
                sent,
                {"Content-Type": "application/json"},
            )
            answer = link.getresponse()
            said = answer.read()
        if answer.status >= http.client.BAD_REQUEST:
            raise SystemExit(f"{route}: {answer.status} {said.decode()}")
        return json.loads(said)


def daemon(bench):
    """Read one Daemon with 12 Sessions at work, sent over HTTP."""
    gotato = bench.gotato
    for number in range(1, ROUNDS + 1):
        load = quiet()
        folders = [
            bench.folder(f"daemon-{number}-{task}") for task in range(1, TASKS + 1)
        ]
        with gotato.server(bench.log(f"daemon-{number}")) as server:
            time.sleep(SETTLE_S)
            client = DaemonClient(gotato.socket())
            idle = read_trees([server.pid], gotato.home).rss_mb
            began = time.monotonic()
            with Peak([server.pid], gotato.home) as peak:
                for folder in folders:
                    session = client.ask("sessions", {"workspace": str(folder)})["id"]
                    prompt = {"text": TASK, "model": f"{PROVIDER}/{MODEL}"}
                    client.ask(f"sessions/{session}/prompt", prompt)
                    time.sleep(STAGGER_S)
                while client.ask("status")["leases"]["runs"]:
                    time.sleep(0.1)
            took = time.monotonic() - began
        bench.write(
            gotato,
            round=number,
            load=load,
            idle_rss_mb=round(idle, 1),
            wall_s=round(took, 2),
            peak_rss_mb=round(peak.rss_mb, 1),
            processes=peak.processes,
            passed=sum(map(solved, folders)),
        )
        time.sleep(COOLDOWN_S)


def many(bench):
    """Read each harness with many Sessions at work, and with these at rest."""
    folder = bench.folder("many")
    with bench_many.provider() as port:
        bench_many.last(port, bench_many.REPLY_S)
        for number in range(1, ROUNDS + 1):
            for size in bench_many.SIZES:
                for harness in bench.harnesses:
                    load = quiet()
                    reading = bench_many.read_many(harness, folder, port, size)
                    bench.write(harness, round=number, load=load, **reading)


def quick(bench):
    """Read a command whose reply comes at once; the first of each is not counted."""
    folder = bench.folder("start")
    with bench_many.provider() as port:
        for harness in bench.harnesses:
            bench_many.read_start(harness, folder, port)
        for number in range(1, STARTS + 1):
            for harness in bench.harnesses:
                load = quiet()
                reading = bench_many.read_start(harness, folder, port)
                bench.write(harness, run=number, load=load, **reading)


def tui(bench):
    """Read each terminal interface at rest; it must stand on its prompt."""
    for harness in bench.harnesses:
        if harness is bench.gotato:
            continue  # Gotato has no terminal interface
        load = quiet()
        terminal = Terminal(harness, bench.folder(f"tui-{harness.id}").resolve())
        try:
            terminal.run(SETTLE_S)
            bench.log(harness.id).write_bytes(terminal.said)
            tree = Tree([terminal.process.pid], harness.home)
            [reading] = idle_readings([tree], TUI_SAMPLE_S, terminal.run)
            bench.write(harness, load=load, **reading, on_prompt=terminal.takes_text())
        finally:
            terminal.close()


def apps(work, out):
    """Read the desktop apps, which need no provider and no task."""
    readings = out / "apps.jsonl"
    with bench_apps.ready(work) as ready, readings.open("w") as kept:
        for number in range(1, len(ready) + 1):
            load = quiet()
            for reading in bench_apps.one_round(ready, number):
                line = json.dumps(reading | {"round": number, "load": load})
                LOG.info(line)
                kept.write(line + "\n")


MODES = {
    "cli": cli,
    "dozen": dozen,
    "daemon": daemon,
    "many": many,
    "start": quick,
    "tui": tui,
}


def main():
    """Measure in the mode the command line names."""
    asked = argparse.ArgumentParser(
        description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter
    )
    asked.add_argument("mode", choices=(*MODES, "apps"))
    asked.add_argument("out", nargs="?", type=pathlib.Path, default=OUT)
    mode, out = vars(asked.parse_args()).values()
    logging.basicConfig(level=logging.INFO, format="%(message)s")
    out = out.resolve()
    out.mkdir(parents=True, exist_ok=True)
    # A Unix socket has a short path, so the homes lie directly under /tmp.
    with tempfile.TemporaryDirectory(prefix="gotato-bench-", dir="/tmp") as work:
        try:
            if mode == "apps":
                apps(pathlib.Path(work), out)
            else:
                MODES[mode](Bench(pathlib.Path(work), out, mode))
        finally:
            end_all(work)


if __name__ == "__main__":
    main()
