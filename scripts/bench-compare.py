#!/usr/bin/env python3
"""Measure Gotato beside other agent harnesses on this machine.

It sets no limit and fails on no number. Every harness starts in an empty
home and works on one model, so none carries a person's own settings.

  cli     one small file-edit task through the headless command of each
          harness: wall time, peak memory, processes and tokens
  dozen   12 of these commands at work at the same time
  daemon  12 Sessions of one Gotato Daemon, sent over HTTP with no command
  tui     each terminal interface at rest on its prompt, with no model call
  apps    each desktop app that is running, as it is, over a sample

The rounds of cli and dozen take turns between the harnesses, so a slow
minute of the provider does not fall on one of them alone. Each reading is
one line of JSON in <out-dir>/<mode>.jsonl, beside the log of its command.

Usage: scripts/bench-compare.py cli|dozen|daemon|tui|apps [out-dir]
"""

import argparse
import contextlib
import fcntl
import http.client
import json
import logging
import os
import pathlib
import plistlib
import pty
import re
import select
import signal
import socket
import struct
import subprocess
import tempfile
import termios
import time

from bench_harness import (
    MODEL,
    PROVIDER,
    TASK,
    Claude,
    Codex,
    Gotato,
    OpenCode,
    Pi,
    code_version,
)
from bench_proc import Peak, end_all, idle_readings, read_trees

LOG = logging.getLogger("bench")
ROOT = pathlib.Path(__file__).resolve().parent.parent
OUT = ROOT / "notes" / "bench"
ROUNDS = int(os.environ.get("GOTATO_BENCH_ROUNDS", "3"))
TASKS = 12  # at the same time
STAGGER_S = 0.25  # between two starts, so 12 at work are not 12 at one instant
COOLDOWN_S = 60  # after each dozen, since the provider limits calls per minute
SETTLE_S = 8  # before a program counts as at rest
TUI_SAMPLE_S = 20
APP_SAMPLE_S = 60
BUSY = 0.5  # the load per CPU above which a reading waits

APPS = {
    "gotato": (r"gotato-desktop$", None),
    "opencode": (r"/OpenCode\.app/Contents/MacOS/OpenCode$", "OpenCode"),
    "pi": (r"/PI-Desktop\.app/Contents/MacOS/PI-Desktop$", "PI-Desktop"),
    "claude": (r"/Claude\.app/Contents/MacOS/Claude$", "Claude"),
    "codex": (r"/ChatGPT\.app/Contents/MacOS/ChatGPT$", "ChatGPT"),
}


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
        self.gotato = Gotato(homes, str(binary))
        self.harnesses = [
            self.gotato,
            *(kind(homes) for kind in (Claude, Codex, OpenCode, Pi)),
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


class Terminal:
    """A program in a terminal of 120 by 40."""

    def __init__(self, harness, folder):
        """Open the harness's terminal interface in a folder."""
        self.near, far = pty.openpty()
        fcntl.ioctl(far, termios.TIOCSWINSZ, struct.pack("HHHH", 40, 120, 0, 0))
        command = harness.tui(str(folder))
        self.process = subprocess.Popen(
            command,
            cwd=folder,
            env=harness.env(),
            stdin=far,
            stdout=far,
            stderr=far,
            start_new_session=True,
        )
        os.close(far)
        self.said = b""

    def run(self, seconds):
        """Let the program go on, and take what it draws."""
        until = time.monotonic() + seconds
        while (left := until - time.monotonic()) > 0:
            if select.select([self.near], [], [], left)[0]:
                self.said += os.read(self.near, 65536)

    def takes_text(self):
        """Type a word, and say whether it shows up: the prompt is open."""
        self.said = b""
        os.write(self.near, b"gotatoprobe")
        self.run(2)
        shown = re.sub(rb"\x1b\[[0-9;?<>=]*[A-Za-z]", b"", self.said)
        return b"gotatoprobe" in shown

    def close(self):
        """End the program and everything it started."""
        with contextlib.suppress(ProcessLookupError):
            os.killpg(self.process.pid, signal.SIGKILL)
        self.process.wait()
        os.close(self.near)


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
            [reading] = idle_readings(
                [terminal.process.pid], TUI_SAMPLE_S, harness.home, terminal.run
            )
            bench.write(harness, load=load, **reading, on_prompt=terminal.takes_text())
        finally:
            terminal.close()


def apps(out):
    """Read the desktop apps that are running, all over the same sample."""
    roots = {pid: name for name in APPS for pid in _app_roots(APPS[name][0])}
    readings = idle_readings(roots, APP_SAMPLE_S)
    with (out / "apps.jsonl").open("w", encoding="utf-8") as kept:
        for name, reading in zip(roots.values(), readings, strict=True):
            line = {"id": name, "version": _app_version(APPS[name][1]), **reading}
            LOG.info(json.dumps(line))
            kept.write(json.dumps(line) + "\n")


def _app_roots(pattern):
    """List the processes of an app that no other process of it started."""
    listing = subprocess.run(
        ["ps", "-axo", "pid=,ppid=,args="], capture_output=True, text=True, check=True
    ).stdout
    lines = [line.split(None, 2) for line in listing.splitlines()]
    found = {pid: up for pid, up, args in lines if re.search(pattern, args)}
    return [int(pid) for pid, up in found.items() if up not in found]


def _app_version(bundle):
    if not bundle:
        return code_version()
    info = pathlib.Path(f"/Applications/{bundle}.app/Contents/Info.plist")
    return "v" + plistlib.loads(info.read_bytes())["CFBundleShortVersionString"]


MODES = {"cli": cli, "dozen": dozen, "daemon": daemon, "tui": tui}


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
    if mode == "apps":
        apps(out)
        return
    # A Unix socket has a short path, so the homes lie directly under /tmp.
    with tempfile.TemporaryDirectory(prefix="gotato-bench-", dir="/tmp") as work:
        try:
            bench = Bench(pathlib.Path(work), out, mode)
            MODES[mode](bench)
        finally:
            end_all(work)


if __name__ == "__main__":
    main()
