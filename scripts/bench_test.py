"""Check how the benchmark scripts read, count and publish, with no harness."""

import copy
import importlib.util
import json
import re
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import bench_harness
import bench_page
import bench_proc
import bench_tables
from bench_cells import cells
from figure_ink import LIGHT

FOLDER = Path(__file__).parent


def script(name):
    """Load a script whose name is no Python name."""
    spec = importlib.util.spec_from_file_location("script", FOLDER / f"{name}.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


charts, compare = script("bench-charts"), script("bench-compare")


def lines(*events):
    """Write events as a harness prints them, one line of JSON each."""
    return "\n".join(json.dumps(event) for event in events)


class Tokens(unittest.TestCase):
    """Every harness names its tokens in its own way; the prompt counts whole."""

    def read(self, kind, log):
        return tuple(kind.tokens(mock.Mock(), log))

    def test_input_that_holds_the_cached_part(self):
        usage = {"input_tokens": 9, "cache_read_tokens": 4, "output_tokens": 2}
        log = json.dumps({"runs": [{"usage": usage}, {"usage": usage}]})
        self.assertEqual(self.read(bench_harness.Gotato, log), (18, 8, 4))
        usage = {"input_tokens": 9, "cached_input_tokens": 4, "output_tokens": 2}
        log = lines(
            {"type": "turn.started"}, {"type": "turn.completed", "usage": usage}
        )
        self.assertEqual(self.read(bench_harness.Codex, log), (9, 4, 2))

    def test_input_that_leaves_the_cached_part_out(self):
        usage = {
            "input_tokens": 3,
            "cache_read_input_tokens": 4,
            "cache_creation_input_tokens": 1,
            "output_tokens": 2,
        }
        log = json.dumps({"usage": usage})
        self.assertEqual(self.read(bench_harness.Claude, log), (8, 4, 2))
        tokens = {"input": 3, "output": 2, "cache": {"read": 4, "write": 1}}
        log = lines({"type": "step_finish", "part": {"tokens": tokens}})
        self.assertEqual(self.read(bench_harness.OpenCode, log), (8, 4, 2))
        usage = {"input": 3, "cacheRead": 4, "cacheWrite": 1, "output": 2}
        said = [{"role": "user"}, {"role": "assistant", "usage": usage}]
        log = lines(*({"type": "message_end", "message": one} for one in said))
        self.assertEqual(self.read(bench_harness.Pi, log), (8, 4, 2))


class Reading(unittest.TestCase):
    """What a reading counts."""

    def test_a_service_that_left_its_command_counts(self):
        listing = [
            (10, 1, 1024, 1.0, "codex exec"),
            (11, 10, 1024, 1.0, "helper"),
            (12, 1, 2048, 1.0, "/tmp/home/codex/service"),
            (13, 1, 4096, 1.0, "another program"),
        ]
        with mock.patch.object(bench_proc, "_listing", return_value=listing):
            all_of_it = bench_proc.read_trees([10], "/tmp/home/codex")
            its_tree = bench_proc.read_trees([10])
        self.assertEqual((all_of_it.pids, all_of_it.rss_mb), ([10, 11, 12], 4))
        self.assertEqual((its_tree.pids, its_tree.rss_mb), ([10, 11], 2))

    def test_the_web_views_of_an_app_count_with_it(self):
        service = "/System/Library/com.apple.WebKit.WebContent.xpc/WebContent"
        listing = [
            (10, 1, 1024, 1.0, "/Applications/One.app/Contents/MacOS/One"),
            (11, 1, 2048, 1.0, service),
            (12, 1, 4096, 1.0, service),
        ]
        with (
            mock.patch.object(bench_proc, "_listing", return_value=listing),
            mock.patch.object(bench_proc, "_app_of", side_effect={11: 10, 12: 99}.get),
        ):
            self.assertEqual(bench_proc.read_trees([10]).pids, [10, 11])

    def test_a_task_is_solved_and_refused(self):
        with tempfile.TemporaryDirectory() as name:
            folder = Path(name)
            self.assertFalse(compare.solved(folder))
            (folder / "sorted.md").write_text("- alpha\n- beta\n- gamma\n")
            self.assertFalse(compare.solved(folder))
            (folder / "sorted.md").write_text("- gamma\n- beta\n- alpha\n")
            self.assertTrue(compare.solved(folder))
            log = folder / "one.log"
            log.write_text('{"durationMs": 429}')
            log.with_suffix(".err").write_text("")
            self.assertFalse(compare.refused(log))
            log.write_text("last status: 429 Too Many Requests")
            self.assertTrue(compare.refused(log))


class Publishing(unittest.TestCase):
    """What the dataset, the page and the README take from a reading."""

    def setUp(self):
        self.data = json.loads(charts.DATA.read_text(encoding="utf-8"))

    def test_take_keeps_the_median_and_every_round(self):
        data = copy.deepcopy(self.data)
        items = data["cli_dozen"]["items"]
        rows = [
            {"id": item["id"], "version": "v9", "peak_rss_mb": rss, "wall_s": 1.0}
            | {"processes": 2, "passed": 12, "refused": rss // 300, "idle_rss_mb": 5}
            for rss in (300, 100, 200)
            for item in items
        ]
        with tempfile.TemporaryDirectory() as folder:
            Path(folder, "dozen.jsonl").write_text(lines(*rows))
            charts.take(data, Path(folder))
        own = items[0]
        self.assertEqual((own["version"], own["peak_rss_mb"]), ("v9", 200))
        self.assertEqual(own["runs_rss"], [300, 100, 200])
        self.assertEqual(own["runs_refused"], [1, 0, 0])
        self.assertEqual(data["cli_dozen"]["passed"], 12 * len(rows))
        self.assertEqual(data["tui"], self.data["tui"])

    def test_an_amount_is_drawn_to_the_nearest_half_cell(self):
        drawn = {mb: cells(mb, 16) for mb in (1, 31, 74, 265)}
        counts = {mb: each.path.count("z") for mb, each in drawn.items()}
        self.assertEqual(counts, {1: 1, 31: 3, 74: 8, 265: 27})
        halves = {mb: each.path.count("v0h") for mb, each in drawn.items()}
        self.assertEqual(halves, {1: 1, 31: 0, 74: 1, 265: 1})
        self.assertEqual([each.columns for each in drawn.values()], [1, 1, 2, 6])

    def test_a_table_marks_the_lowest_reading_and_gotato(self):
        data = copy.deepcopy(self.data)
        data["cli_single"]["items"][-1]["wall_s"] = 0.5
        table = bench_tables.one_task(data)
        self.assertEqual([row.own for row in table.rows].count(True), 1)
        best = [
            row.cells for row in table.rows if row.best[table.heads.index("Wall time")]
        ]
        self.assertEqual(
            [cells_[0] for cells_ in best], [data["cli_single"]["items"][-1]["name"]]
        )

    def test_the_page_takes_the_code_of_the_readme(self):
        page = charts.PAGE.read_text(encoding="utf-8")
        readme = charts.README.read_text(encoding="utf-8")
        changed = readme.replace("log.Fatal(err)", 'log.Fatal("<&>", err)')
        filled = bench_page.filled(page, changed, self.data)
        self.assertIn('log.Fatal("&lt;&amp;&gt;", err)', filled)
        self.assertEqual(bench_page.filled(filled, readme, self.data), page)
        with self.assertRaises(SystemExit):
            bench_page.filled(page, readme.replace("```sh", "~~~sh", 1), self.data)

    def test_a_number_stands_in_both_languages(self):
        page = charts.PAGE.read_text(encoding="utf-8")
        readme = charts.README.read_text(encoding="utf-8")
        data = copy.deepcopy(self.data)
        data["runtime"]["daemon"]["twelve_sessions"]["peak_rss_mb"] = 4242
        filled = bench_page.filled(page, readme, data)
        self.assertEqual(filled.count("4242 MB"), 4)
        for odd in ("agents-memory -->", "agents -->"):
            with self.assertRaises(SystemExit):
                bench_page.filled(page.replace(odd, f"no-{odd}"), readme, self.data)

    def test_a_figure_moves_only_for_a_reader_who_lets_it(self):
        for name, draw in charts.DRAWN.items():
            still = draw(LIGHT, still=True)
            self.assertNotIn("animation", still, name)
            moving = draw(LIGHT)
            self.assertEqual(name in charts.STILL, "@keyframes" in moving, name)
            if name in charts.STILL:
                calm = moving.index("@media (prefers-reduced-motion:no-preference)")
                self.assertLess(calm, moving.index("@keyframes"), name)

    def test_no_two_figures_of_the_page_share_a_movement(self):
        page = charts.PAGE.read_text(encoding="utf-8")
        styles = (charts.ROOT / "site" / "styles.css").read_text(encoding="utf-8")
        names = re.findall(r"@keyframes (\w+)", page + styles)
        self.assertEqual(len(names), len(set(names)))


if __name__ == "__main__":
    unittest.main()
