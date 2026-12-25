"""Check how the desktop apps are found and closed, with no app."""

import contextlib
import unittest
from pathlib import Path
from unittest import mock

import bench_apps


class Apps(unittest.TestCase):
    """An app that a round opens is found, and closed whatever happens."""

    def test_an_app_is_its_first_process_and_not_a_copy_elsewhere(self):
        listing = [
            (10, 1, "/Applications/One.app/Contents/MacOS/One"),
            (11, 10, "/Applications/One.app/Contents/MacOS/One --helper"),
            (12, 1, "/tmp/One.app/Contents/MacOS/One"),
        ]
        with mock.patch.object(bench_apps, "processes", return_value=listing):
            found = bench_apps._main_processes("/Applications/One.app")
        self.assertEqual(found, {10})

    def test_every_app_that_was_opened_is_closed_when_a_round_fails(self):
        opened = [mock.Mock(id="gotato"), SystemExit("no second app")]
        with (
            mock.patch.object(bench_apps, "_bundle"),
            mock.patch.object(bench_apps, "_opened", side_effect=opened),
            mock.patch.object(bench_apps, "_close") as close,
            contextlib.suppress(SystemExit),
        ):
            list(bench_apps.one_round("Gotato.app", Path("/tmp/homes")))
        close.assert_called_once_with(opened[0])


if __name__ == "__main__":
    unittest.main()
