"""Check how the desktop apps are found, opened and closed, with no app."""

import contextlib
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import bench_apps
import bench_mac
from bench_proc import Tree

FOLDER = Path("/tmp/apps/one")


def app(id_, start=None):
    """Make an app under measure that no test opens."""
    start = start or bench_apps.Start("One.app")
    return bench_apps.App(id_, "v1", Path("/Applications/One.app"), FOLDER, start)


class Apps(unittest.TestCase):
    """An app that a round opens is found, and closed whatever happens."""

    def test_an_app_is_its_first_process_and_not_a_copy_elsewhere(self):
        listing = [
            (10, 1, "/Applications/One.app/Contents/MacOS/One"),
            (11, 10, "/Applications/One.app/Contents/MacOS/One --helper"),
            (12, 1, "/tmp/One.app/Contents/MacOS/One"),
        ]
        with mock.patch.object(bench_apps, "processes", return_value=listing):
            found = bench_apps._main_processes(Path("/Applications/One.app"))
        self.assertEqual(found, {10})

    def test_an_app_opens_beside_the_one_of_a_person(self):
        start = bench_apps.Start(
            "One.app", variables=("ONE_HOME={home}/.one",), arguments=("--in={home}",)
        )
        with (
            mock.patch.object(bench_apps, "_main_processes", side_effect=[{5}, {5, 9}]),
            mock.patch.object(bench_apps.subprocess, "run") as run,
        ):
            tree = bench_apps._open(app("one", start))
        self.assertEqual(tree, Tree([9], FOLDER))
        command = run.call_args.args[0]
        self.assertEqual(command[-2:], ["--args", f"--in={FOLDER}/home"])
        self.assertIn(f"ONE_HOME={FOLDER}/home/.one", command)
        self.assertEqual(run.call_args.kwargs["env"]["HOME"], f"{FOLDER}/home")

    def test_every_app_that_was_opened_is_closed_when_a_round_fails(self):
        opened = [Tree([9], FOLDER), SystemExit("no second app")]
        with (
            mock.patch.object(bench_apps, "_open", side_effect=opened),
            mock.patch.object(bench_apps, "look", return_value=(False, {9})),
            mock.patch.object(bench_apps, "_close") as close,
            contextlib.suppress(SystemExit),
        ):
            list(bench_apps.one_round([app("one"), app("two")], 1))
        close.assert_called_once_with(opened[:1])

    def test_a_round_on_a_locked_screen_gives_no_reading(self):
        with (
            mock.patch.object(bench_apps, "_opened") as opened,
            mock.patch.object(bench_apps, "read_trees"),
            mock.patch.object(bench_apps, "footprint_mb", return_value=1.0),
            mock.patch.object(bench_apps, "idle_readings", return_value=[{}]),
            mock.patch.object(bench_apps, "look", return_value=(True, {9})),
            mock.patch.object(bench_apps, "bring_forward"),
            mock.patch.object(bench_apps.time, "sleep"),
        ):
            opened.return_value.__enter__.return_value = [Tree([9], FOLDER)]
            with self.assertRaises(SystemExit):
                list(bench_apps.one_round([app("one")], 1))

    def test_each_app_is_in_front_in_one_round(self):
        apps = [app(name) for name in ("one", "two", "three")]
        trees = [Tree([number], FOLDER) for number in range(3)]
        with (
            mock.patch.object(bench_apps, "_opened") as opened,
            mock.patch.object(bench_apps, "read_trees"),
            mock.patch.object(bench_apps, "footprint_mb", return_value=1.0),
            mock.patch.object(bench_apps, "idle_readings", return_value=[{}] * 3),
            mock.patch.object(bench_apps, "look", return_value=(False, set())),
            mock.patch.object(bench_apps, "bring_forward"),
            mock.patch.object(bench_apps.time, "sleep"),
        ):
            opened.return_value.__enter__.return_value = trees
            rounds = [list(bench_apps.one_round(apps, number)) for number in (1, 2, 3)]
        last = {call.args[0][-1].id for call in opened.call_args_list}
        self.assertEqual(last, {"one", "two", "three"})
        self.assertEqual([len(readings) for readings in rounds], [3, 3, 3])


class Traces(unittest.TestCase):
    """What an app leaves in the real home goes, and what was there stays."""

    def test_only_what_is_new_goes(self):
        with tempfile.TemporaryDirectory() as name:
            library = Path(name)
            old, new = library / "Caches" / "a.old", library / "Caches" / "a.new"
            old.mkdir(parents=True)
            settings = library / "Preferences" / "a.old.plist"
            settings.parent.mkdir()
            settings.touch()
            with (
                mock.patch.object(bench_mac, "LIBRARY", library),
                mock.patch.object(bench_mac.subprocess, "run") as run,
                bench_mac.no_traces(["a.old", "a.new"]),
            ):
                new.mkdir()
            self.assertEqual((old.exists(), new.exists()), (True, False))
            asked = [call.args[0] for call in run.call_args_list]
            self.assertEqual(asked, [("defaults", "delete", "a.new")])


if __name__ == "__main__":
    unittest.main()
