"""Open the terminal interface of a harness, for scripts/bench-compare.py tui."""

import contextlib
import fcntl
import os
import pty
import re
import select
import signal
import struct
import subprocess
import termios
import time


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
