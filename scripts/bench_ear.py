"""Read all that a harness says, as its clients do, for scripts/bench_crowds.py.

One thread reads every stream. It notes when it first saw the end of each reply,
which scripts/bench_provider.py numbers, and keeps nothing else.
"""

import os
import re
import selectors
import threading
import time

END = re.compile(rb"end(\d+)end")
CHUNK = re.compile(rb"\r\n[0-9A-Fa-f]+\r\n")  # what HTTP puts between two chunks
SPLIT = 128  # bytes to keep, since the end of a reply may come in many chunks
PIECE = 1 << 18
STOP_WITHIN_S = 5


class Ear:
    """The one reader of all that the Sessions of a harness say."""

    def __init__(self):
        """Prepare to read, which begins with the first stream."""
        self.ended = {}
        self.streams = selectors.DefaultSelector()
        self.closed = threading.Event()
        self.reader = None

    def follow(self, stream, said=b""):
        """Read a pipe or a socket until it closes, after what it said before."""
        tail = bytearray()
        self._hear(tail, said)
        self.streams.register(stream, selectors.EVENT_READ, tail)
        if not self.reader:
            self.reader = threading.Thread(target=self._read, daemon=True)
            self.reader.start()

    def note(self, said):
        """Look for the ends of replies in what somebody else has read."""
        for number in END.findall(said):
            self.ended.setdefault(int(number), time.monotonic())

    def close(self):
        """Stop to read, and close every stream."""
        self.closed.set()
        if self.reader:
            self.reader.join(STOP_WITHIN_S)
        for key in list((self.streams.get_map() or {}).values()):
            key.fileobj.close()
        self.streams.close()

    def _hear(self, tail, said):
        """Look for ends in the bytes of a stream, across its chunks and its reads."""
        tail += said
        self.note(CHUNK.sub(b"", tail))
        del tail[:-SPLIT]

    def _read(self):
        while not self.closed.is_set():
            for key, _ in self.streams.select(0.1):
                try:
                    said = os.read(key.fd, PIECE)
                except BlockingIOError:
                    continue
                except OSError:
                    said = b""
                if said:
                    self._hear(key.data, said)
                else:
                    self.streams.unregister(key.fileobj)
                    key.fileobj.close()
