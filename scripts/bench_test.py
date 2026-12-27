"""Check how the benchmark scripts read, count and publish, with no harness."""

import contextlib
import copy
import importlib.util
import io
import json
import re
import tempfile
import unittest
import urllib.request
from pathlib import Path
from unittest import mock

import bench_harness
import bench_many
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


class LocalProvider(unittest.TestCase):
    """The provider that gives every harness the same reply."""

    def ask(self, port, path, body):
        sent = json.dumps(body).encode()
        with urllib.request.urlopen(f"http://127.0.0.1:{port}{path}", sent) as answer:
            data = [line[6:] for line in answer if line.startswith(b"data: {")]
        return [json.loads(line) for line in data]

    def test_every_wire_carries_one_reply_and_work_alone_is_counted(self):
        texts = []
        with bench_many.provider() as port:
            chat = self.ask(port, "/v1/chat/completions", {"tools": [1]})
            texts.append(
                "".join(e["choices"][0]["delta"].get("content", "") for e in chat)
            )
            said = self.ask(port, "/v1/messages", {"tools": [1]})
            texts.append("".join(e.get("delta", {}).get("text", "") for e in said))
            said = self.ask(port, "/v1/responses", {"tools": [1]})
            texts.append("".join(e.get("delta", "") for e in said))
            self.assertEqual(bench_many.replies(port), (0, 3))
            self.assertTrue(self.ask(port, "/v1/chat/completions", {"model": "m"}))
            self.assertEqual(bench_many.replies(port), (0, 3))
        self.assertEqual(texts, ["The end0end", "The end1end", "The end2end"])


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

    def test_gotato_shows_its_own_readings_where_others_do_better(self):
        data = copy.deepcopy(self.data)
        for name, key, own, other in (
            ("start", "wall_s", 0.0335, 0.02),
            ("cli_dozen", "peak_rss_mb", 8000, 4000),
            ("desktop", "footprint_mb", 6000, 3000),
            ("many", "footprint_mb", 5000, 2500),
        ):
            for item in data[name]["items"]:
                shown = item["points"][-1] if name == "many" else item
                shown[key] = own if bench_tables.is_own(item) else other
        page = charts.PAGE.read_text(encoding="utf-8")
        page = bench_page.filled(page, charts.README.read_text(encoding="utf-8"), data)
        made = r"<!-- made: ([\w-]+) -->(.*?)<!-- /made -->"
        parts = dict(re.findall(made, page, re.DOTALL))
        for name, said in {
            "own-time": "33.5 ms",
            "agents-memory": "8000 MB",
            "app-memory": "6000 MB",
            "many-memory": "5000 MB",
        }.items():
            self.assertEqual(parts[name], said)
        for name in ("agents", "desktop", "many", "start"):
            self.assertGreater(
                parts[name].index("<li class="), parts[name].rindex("<li>")
            )
        drawn = [charts.FIGURES[name](data, LIGHT) for name in ("agents", "desktop")]
        for chart in (parts["agents"], parts["desktop"], *drawn):
            self.assertIn("0.5×", chart)
            self.assertNotIn("1.0×", chart)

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
        self.assertEqual(filled.count("4242 MB"), 2)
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
        styles = "\n".join(
            css.read_text(encoding="utf-8") for css in charts.PAGE.parent.glob("*.css")
        )
        names = re.findall(r"@keyframes\s+([\w-]+)", page + styles)
        self.assertEqual(len(names), len(set(names)))


def draft():
    """Give the groups that are published whole as they are before a reading."""

    def group(command, **kept):
        items = [
            {"id": id_, "name": name, "version": "preview", **copy.deepcopy(kept)}
            for id_, name in (("gotato", "Gotato"), ("pi", "Pi CLI"))
        ]
        return {"command": command, "rounds": 3, "items": items}

    cost = {"footprint_mb": 1, "cpu_pct": 1, "rest_mb": 1}
    points = [
        {"sessions": size, **cost, "runs_footprint": [1], "runs_cpu": [1]}
        for size in (1, 12, 50)
    ]
    return {
        "many": group("bench-compare.py many", how="", points=points),
        "start": group("bench-compare.py start", wall_s=1, cpu_s=1, runs_s=[1]),
    }


def measured():
    """Give the rows of a whole measurement of these groups."""
    each = [
        ({"id": id_, "version": "v9"}, number)
        for number in (1, 2, 3)
        for id_ in ("gotato", "pi")
    ]
    worth = {1: 3, 2: 1, 3: 2}
    return {
        "many": [
            {**who, "round": number, "sessions": size, "how": "one service"}
            | {"footprint_mb": size * worth[number], "cpu_pct": number, "rest_mb": 1}
            for who, number in each
            for size in (1, 12, 50)
        ],
        "start": [
            {**who, "run": number, "wall_s": worth[number], "cpu_s": 1}
            for who, number in each
        ],
    }


class Whole(unittest.TestCase):
    """Some groups hold every round that they claim, or are not published."""

    def setUp(self):
        self.data, self.rows = draft(), measured()
        kept = tempfile.TemporaryDirectory()
        self.addCleanup(kept.cleanup)
        self.folder = Path(kept.name)

    def take(self, **rows):
        """Put rows of some groups into the dataset."""
        with tempfile.TemporaryDirectory() as folder:
            for name, own in rows.items():
                Path(folder, f"{name}.jsonl").write_text(lines(*own))
            charts.take(self.data, Path(folder))

    def refused(self, said, **rows):
        """Take rows that are not whole; what is refused has to say why."""
        with self.assertRaisesRegex(SystemExit, said):
            self.take(**rows)

    def run_script(self, *asked):
        """Run the script on the dataset, and return what it printed."""
        paths = {name: self.folder / name for name in ("DATA", "README")}
        paths["DATA"].write_text(json.dumps(self.data))
        paths["README"].write_text("claim section")
        made = [(self.folder / "page", "made")]
        words = {name: mock.Mock(return_value=name) for name in ("section",)}
        with (
            mock.patch.multiple(charts, **paths, ROOT=self.folder),
            mock.patch.object(charts, "outputs", return_value=made),
            mock.patch.multiple(charts.bench_readme, **words),
            mock.patch("sys.argv", ["bench-charts.py", *asked]),
            contextlib.redirect_stdout(io.StringIO()) as printed,
        ):
            charts.main()
        return printed.getvalue()

    def assert_unpublished(self, said):
        for asked in ([], ["--readme"], ["--check"]):
            with (
                self.subTest(asked=asked),
                self.assertRaisesRegex(SystemExit, said),
            ):
                self.run_script(*asked)
        self.assertFalse((self.folder / "page").exists())

    def test_take_reads_each_size_of_a_harness_on_its_own(self):
        self.take(many=self.rows["many"][::-1])
        item = self.data["many"]["items"][0]
        points = item["points"]
        self.assertEqual((item["version"], item["how"]), ("v9", "one service"))
        self.assertEqual([each["footprint_mb"] for each in points], [2, 24, 100])
        self.assertEqual(points[1]["runs_footprint"], [36, 12, 24])
        self.assertEqual([each["sessions"] for each in points], [1, 12, 50])

    def test_take_refuses_a_round_or_a_size_that_is_missing_or_twice(self):
        many, start = self.rows["many"], self.rows["start"]
        self.refused("Gotato has 0 .* round 1, sessions 1, not 1", many=many[1:])
        self.refused("Pi CLI has 0 .* round 3, sessions 50, not 1", many=many[:-1])
        self.refused("Pi CLI has 2 .* round 3, sessions 50", many=[*many, many[-1]])
        odd = [many[-1] | {"sessions": 99}, many[-1] | {"round": 4}]
        self.refused("1 .* round 3, sessions 99, not 0", many=[*many, odd[0]])
        self.refused("1 .* round 4, sessions 50, not 0", many=[*many, odd[1]])
        self.refused("Pi CLI has 0 .* run 3, not 1; run .* start", start=start[:-1])
        self.refused("Pi CLI has 2 .* run 3, not 1", start=[*start, start[-1]])
        self.refused("Pi CLI has 1 .* run 4", start=[*start, start[-1] | {"run": 4}])
        for name, rows in self.rows.items():
            alone = [row for row in rows if row["id"] == "gotato"]
            self.refused("no reading of Pi CLI", **{name: alone})

    def test_the_times_of_a_command_lie_between_the_middle_pair(self):
        self.data["start"]["rounds"] = 4
        read = [(0.03, 0.06), (0.034, 0.04), (0.04, 0.041), (0.033, 0.05)]
        self.rows["start"] = [
            {"id": id_, "version": "v9", "run": run, "wall_s": wall, "cpu_s": cpu}
            for id_ in ("gotato", "pi")
            for run, (wall, cpu) in enumerate(read, 1)
        ]
        self.take(**self.rows)
        item = self.data["start"]["items"][0]
        self.assertEqual((item["wall_s"], item["cpu_s"]), (0.0335, 0.0455))
        self.assertEqual(item["runs_s"], [0.03, 0.034, 0.04, 0.033])
        charts.refuse_gaps(self.data)

    def test_take_refuses_readings_of_two_versions(self):
        for name, rows in self.rows.items():
            with self.subTest(name=name):
                mixed = [*rows[:-1], rows[-1] | {"version": "v8"}]
                self.refused("Pi CLI has readings of versions v8, v9", **{name: mixed})

    def test_a_group_is_taken_while_others_wait_and_all_of_them_are_published(self):
        self.assert_unpublished("many: Gotato .*\n(.*\n)*start: Pi CLI has no measured")
        for name, rows in self.rows.items():
            others = {each: self.data[each] for each in self.data if each != name}
            before = copy.deepcopy(others)
            Path(self.folder, f"{name}.jsonl").write_text(lines(*rows))
            self.run_script("--take", str(self.folder))
            self.data = json.loads((self.folder / "DATA").read_text())
            Path(self.folder, f"{name}.jsonl").unlink()
            for each, group in before.items():
                self.assertEqual(self.data[each], group)
        self.assertEqual(self.run_script("--readme"), "section\n")
        self.run_script()
        self.assertEqual((self.folder / "page").read_text(), "made")
        self.run_script("--check")

    def test_a_refused_take_leaves_the_dataset_as_it_was(self):
        for name, rows in (
            ("many", self.rows["many"]),
            ("start", self.rows["start"][:4]),
        ):
            Path(self.folder, f"{name}.jsonl").write_text(lines(*rows))
        with self.assertRaises(SystemExit):
            self.run_script("--take", str(self.folder))
        self.assertEqual(json.loads((self.folder / "DATA").read_text()), self.data)

    def test_nothing_is_published_of_readings_that_are_not_whole(self):
        self.take(**self.rows)
        whole = self.data

        def spoil(name, **change):
            self.data = copy.deepcopy(whole)
            item = self.data[name]["items"][1]
            item.get("points", [item])[-1].update(change)

        spoil("many", runs_cpu=[2, 2])
        self.assert_unpublished("many: Pi CLI has 2 of 3 rounds in runs_cpu")
        spoil("start", version="preview")
        self.assert_unpublished("start: Pi CLI has no measured version")
        spoil("start", wall_s=9)
        self.assert_unpublished("start: Pi CLI has a wall_s that is not the median")
        spoil("many", sessions=40)
        self.assert_unpublished("many: Pi CLI does not have each size of Gotato")


if __name__ == "__main__":
    unittest.main()
