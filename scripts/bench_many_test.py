#!/usr/bin/env python3
"""Check delivery, cleanup and credential isolation for local streaming measurements."""

import asyncio
import contextlib
import http.client
import importlib.util
import json
import os
import socket
import subprocess
import sys
import tempfile
import threading
import time
import unittest
import urllib.request
from pathlib import Path
from unittest import mock

import bench_crowds
import bench_harness
import bench_many
import bench_proc
import bench_provider
from bench_ear import Ear
from bench_harness import wait_for


class Measurements(unittest.TestCase):
    """Reject an incomplete sample instead of publishing a partial total."""

    def test_every_process_must_have_a_footprint(self):
        with mock.patch.object(subprocess, "run") as run:
            run.return_value.stdout = "phys_footprint: 2 MB\nphys_footprint_peak: 3 MB"
            with self.assertRaisesRegex(ValueError, "footprint"):
                bench_proc.footprint_mb([42, 43])
            run.return_value.stdout += "\nphys_footprint: 512 B"
            self.assertEqual(bench_proc.footprint_mb([42, 43]), 2 + 512 / 1024**2)
            self.assertTrue(run.call_args.kwargs["check"])

    def test_server_completion_alone_does_not_count_as_delivery(self):
        harness = mock.Mock(id="gotato")
        crowd = mock.Mock(started=[])
        crowd.ear.ended = {0: 1, 1: 2}  # A prior stream, and only one of this pair.
        with (
            mock.patch.dict(bench_many.CROWDS, gotato=lambda *_: crowd),
            mock.patch.object(
                bench_many, "read_trees", return_value=bench_proc.Trees([42], 1, 0)
            ),
            mock.patch.object(bench_many, "footprint_mb", return_value=1),
            mock.patch.object(
                bench_many, "replies", side_effect=[(0, 1), (2, 1), (2, 1), (0, 3)]
            ),
            mock.patch.object(bench_many, "SETTLE_S", 0),
            mock.patch.object(bench_many, "SAMPLE_S", 0.001),
            mock.patch.object(bench_harness, "READY_WITHIN_S", 0.1),
            self.assertRaisesRegex(TimeoutError, "no answer"),
        ):
            bench_many.read_many(harness, None, 1, 2)
        crowd.close.assert_called_once()


class Immediate(unittest.IsolatedAsyncioTestCase):
    """The launch-to-exit trial never waits for a streaming tick."""

    async def test_start_can_finish_without_the_pacing_loop(self):
        provider = bench_provider.Provider()
        for wire in bench_provider.WIRES.values():
            for asked in ({"tools": [1]}, {}):
                writer = mock.Mock(drain=mock.AsyncMock())
                # With no pacing loop running, a queued reply would never finish.
                await asyncio.wait_for(provider._reply(writer, wire, asked), 1)
                sent = b"".join(call.args[0] for call in writer.write.call_args_list)
                self.assertIn(b"end" if asked else b"title", sent)
        self.assertEqual(provider.done, len(bench_provider.WIRES))
        self.assertEqual(provider.replies, [])


class Ends(unittest.TestCase):
    """When a reply ended, and when it was due."""

    def test_an_end_in_two_parts_is_heard(self):
        near, far = socket.socketpair()
        with near, far:
            ear = Ear()
            ear.follow(far)
            near.sendall(b'{"text":"en')
            time.sleep(0.05)
            near.sendall(b'd17end"}')
            wait_for(lambda: 17 in ear.ended)
            ear.close()
            self.assertEqual(set(ear.ended), {17})

    def test_an_end_in_two_chunks_is_heard_from_the_first_byte_on(self):
        def chunk(said):
            return b"%x\r\n%s\r\n" % (len(said), said)

        head = b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n"
        end = b"end17end"
        cuts = [[end], [end[at : at + 1] for at in range(len(end))]]
        cuts += [[end[:at], end[at:]] for at in range(1, len(end))]
        for parts, early in ((c, n) for c in cuts for n in {1, len(c)}):
            with self.subTest(parts=parts, early=early):
                near, far = socket.socketpair()
                link = http.client.HTTPConnection("harness")
                link.sock = near
                crowd = bench_crowds.Gotato(mock.Mock(), None, 1)
                with far, contextlib.closing(crowd):
                    chunks = [*map(chunk, parts)]
                    far.sendall(head + b"".join(chunks[:early]))
                    crowd._listen(link, "/stream", {})
                    for each in chunks[early:]:
                        far.sendall(each)
                    wait_for(lambda ear=crowd.ear: 17 in ear.ended)
                    self.assertEqual(set(crowd.ear.ended), {17})

    def test_a_stream_that_is_refused_is_closed(self):
        near, far = socket.socketpair()
        link = http.client.HTTPConnection("harness")
        link.sock = near
        with far:
            far.sendall(b"HTTP/1.1 404 Not Found\r\n\r\n")
            with self.assertRaisesRegex(SystemExit, "404"):
                bench_crowds.Gotato(mock.Mock(), None, 1)._listen(link, "/no", {})
        self.assertEqual(near.fileno(), -1)

    def test_replies_wait_for_each_other_and_end_when_they_are_due(self):
        with bench_many.provider() as port:
            bench_many.ask(port, "/together/3")
            url = f"http://127.0.0.1:{port}/v1/messages"
            sent = json.dumps({"tools": [1]}).encode()
            ear = Ear()

            def work():
                with urllib.request.urlopen(url, sent) as answer:
                    ear.note(answer.read())

            sessions = [threading.Thread(target=work) for _ in range(3)]
            for session in sessions[:2]:
                session.start()
            wait_for(lambda: bench_many.replies(port) == (2, 0))
            time.sleep(0.1)
            self.assertEqual(bench_many.replies(port), (2, 0))
            sessions[2].start()
            for session in sessions:
                session.join()
            due = bench_many.ask(port, "/due")["due"]
        self.assertEqual({int(number) for number in due}, set(ear.ended))
        for number, when in due.items():
            self.assertAlmostEqual(ear.ended[int(number)], when, delta=0.2)


STUBBORN = """
signal.signal(signal.SIGTERM, signal.SIG_IGN)
print('{"text":"end5end"}', flush=True)
time.sleep(60)
"""
SERVER = """
for line in sys.stdin:
    asked = json.loads(line)
    for _ in range(50):
        print('{"method":"delta","params":{"delta":"word "}}')
    if "id" in asked:
        print(json.dumps({"id": asked["id"], "result": {"thread": {"id": "t"}}}))
    if asked["method"] == "turn/start":
        print('{"method":"delta","params":{"delta":"end3end"}}')
    sys.stdout.flush()
"""


class Cleanup(unittest.TestCase):
    """A trial leaves no thread, no descriptor and no process, however it ends."""

    def setUp(self):
        kept = tempfile.TemporaryDirectory()
        self.addCleanup(kept.cleanup)
        self.folder = Path(kept.name)
        self.before = self.held()

    def held(self):
        return threading.active_count(), len(os.listdir("/dev/fd"))

    def harness(self, id_, script):
        """Give a harness whose program is a script."""
        program = self.folder / id_
        program.write_text(
            f"#!{sys.executable}\nimport json, signal, sys, time\n{script}"
        )
        program.chmod(0o755)
        harness = mock.Mock(home=self.folder, program=str(program), id=id_)
        harness.env.return_value = {}
        return harness

    def assert_clean(self, crowd):
        self.assertTrue(all(each.returncode is not None for each in crowd.started))
        wait_for(lambda: self.held() == self.before)

    def test_a_process_that_does_not_end_is_killed(self):
        crowd = bench_crowds.Pi(self.harness("pi", STUBBORN), self.folder, 1)
        for _ in range(3):
            crowd.send()
        wait_for(lambda: 5 in crowd.ear.ended)
        with mock.patch.object(bench_crowds, "READY_WITHIN_S", 0.2):
            crowd.close()
        self.assert_clean(crowd)

    def test_codex_has_only_its_answers_decoded(self):
        crowd = bench_crowds.Codex(self.harness("codex", SERVER), self.folder, 1)
        with mock.patch.object(bench_crowds.json, "loads", wraps=json.loads) as loads:
            crowd.open()
            crowd.send()
            wait_for(lambda: 3 in crowd.ear.ended)
        self.assertEqual(loads.call_count, 3)
        crowd.close()
        self.assert_clean(crowd)

    def test_the_reading_of_a_start_ends_with_all_it_opened(self):
        folder, made = self.folder, []

        def crowd(*args):
            made.append(bench_crowds.Codex(*args))
            return made[-1]

        for script, limit, done in (("", 60, 1), (STUBBORN, 0.5, 0)):
            harness = self.harness("codex", script)
            with (
                self.subTest(limit=limit),
                mock.patch.dict(bench_many.CROWDS, codex=crowd),
                mock.patch.object(bench_many, "START_WITHIN_S", limit),
                mock.patch.object(
                    bench_many, "replies", side_effect=[(0, 0), (0, done)]
                ),
            ):
                if done:
                    self.assertGreater(
                        bench_many.read_start(harness, folder, 1)["wall_s"], 0
                    )
                else:
                    with self.assertRaisesRegex(SystemExit, "did not answer"):
                        bench_many.read_start(harness, folder, 1)
                self.assert_clean(made[-1])


class Runs(unittest.TestCase):
    """What a run may write, and what it may know."""

    def test_no_real_key_is_read_for_a_provider_of_our_own(self):
        at = Path(__file__).with_name("bench-compare.py")
        spec = importlib.util.spec_from_file_location("compare", at)
        compare = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(compare)
        real = {bench_harness.KEY: "real"}
        with (
            tempfile.TemporaryDirectory() as folder,
            mock.patch.dict(os.environ, real),
            mock.patch.object(
                bench_harness, "provider_key", return_value="real"
            ) as key,
            mock.patch.object(bench_harness.shutil, "which", return_value="program"),
            mock.patch.object(bench_harness.Harness, "version", return_value="1"),
            mock.patch.object(compare.subprocess, "run"),
        ):
            told = []
            for mode in ("many", "start", "cli"):
                work = Path(folder, mode)
                work.mkdir()
                bench = compare.Bench(work, work, mode)
                told.append(["real" in each.env().values() for each in bench.harnesses])
                self.assertEqual(key.called, mode == "cli")
            self.assertEqual(told, [[False] * 5, [False] * 5, [True] * 5])


if __name__ == "__main__":
    unittest.main()
