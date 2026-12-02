import unittest

import ledger


class FormatCentsTest(unittest.TestCase):
    def test_positive(self):
        self.assertEqual(ledger.format_cents(1250), "12.50")

    def test_negative(self):
        self.assertEqual(ledger.format_cents(-300), "-3.00")

    def test_below_one_dollar(self):
        self.assertEqual(ledger.format_cents(5), "0.05")
        self.assertEqual(ledger.format_cents(-5), "-0.05")


if __name__ == "__main__":
    unittest.main()
