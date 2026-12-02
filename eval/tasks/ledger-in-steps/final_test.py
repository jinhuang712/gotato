"""The task's own tests of the finished ledger.py, run by check.sh against
the workspace it is run in. The Agent never sees them."""

import os
import re
import subprocess
import sys
import tempfile
import unittest

WORKSPACE = os.getcwd()
sys.path.insert(0, WORKSPACE)

import ledger  # noqa: E402

ROWS = [
    ("2026-01-03", "Coffee shop", "-4.50"),
    ("2026-01-15", "Salary", "1,200.00"),
    ("2026-02-01", "RENT February", "-800"),
    ("2026-02-09", "Book", "-12.25"),
]


def write_csv(folder, rows, name="ledger.csv"):
    path = os.path.join(folder, name)
    with open(path, "w", newline="") as f:
        f.write("date,description,amount\n")
        for date, description, amount in rows:
            f.write(f'{date},{description},"{amount}"\n')
    return path


class FinalTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.path = write_csv(self.tmp.name, ROWS)

    def tearDown(self):
        self.tmp.cleanup()

    def test_format_cents(self):
        self.assertEqual(ledger.format_cents(-5), "-0.05")
        self.assertEqual(ledger.format_cents(120000), "1200.00")

    def test_parse_amount(self):
        cases = {"12.50": 1250, "-3": -300, "1,200.00": 120000, "0.5": 50, " 7.25 ": 725}
        for text, cents in cases.items():
            self.assertEqual(ledger.parse_amount(text), cents, text)
        for bad in ["abc", "", "1.2.3"]:
            with self.assertRaises(ValueError, msg=bad):
                ledger.parse_amount(bad)

    def test_load(self):
        entries = ledger.load(self.path)
        self.assertEqual(len(entries), 4)
        first = entries[0]
        self.assertEqual((first.date, first.description, first.amount), ("2026-01-03", "Coffee shop", -450))
        self.assertEqual(entries[1].amount, 120000)

    def test_balance_and_months(self):
        entries = ledger.load(self.path)
        self.assertEqual(ledger.balance(entries), 38325)
        self.assertEqual(ledger.by_month(entries), {"2026-01": 119550, "2026-02": -81225})

    def test_categorize(self):
        entries = ledger.load(self.path)
        rules = [("shop", "shopping"), ("coffee", "food"), ("rent", "home")]
        self.assertEqual(
            ledger.categorize(entries, rules),
            {"shopping": -450, "home": -80000, "other": 118775},
        )

    def test_report(self):
        out = subprocess.run(
            [sys.executable, os.path.join(WORKSPACE, "ledger.py"), "report", self.path],
            capture_output=True, text=True, timeout=30,
        )
        self.assertEqual(out.returncode, 0, out.stderr)
        lines = [line.strip() for line in out.stdout.strip().splitlines()]
        self.assertTrue(re.fullmatch(r"2026-01\s+1195\.50", lines[0]), lines)
        self.assertTrue(re.fullmatch(r"2026-02\s+-812\.25", lines[1]), lines)
        self.assertTrue(re.fullmatch(r"total\s+383\.25", lines[-1]), lines)

    def test_bad_row_names_its_line(self):
        rows = [ROWS[0], ("2026-01-05", "Lunch", "abc"), ROWS[1]]
        path = write_csv(self.tmp.name, rows, "bad.csv")
        with self.assertRaisesRegex(ValueError, r"line 3"):
            ledger.load(path)
        short = os.path.join(self.tmp.name, "short.csv")
        with open(short, "w") as f:
            f.write("date,description,amount\n2026-01-01,ok,1\n2026-01-02,ok,2\n2026-01-03,missing\n")
        with self.assertRaisesRegex(ValueError, r"line 4"):
            ledger.load(short)


if __name__ == "__main__":
    unittest.main(verbosity=2)
