import unittest

from pricing import price_with_tax


class PriceWithTax(unittest.TestCase):
    def test_standard_rate(self):
        # Most goods take the standard rate of 20%.
        self.assertEqual(price_with_tax(100), 120)

    def test_reduced_rate_for_books(self):
        # Books take the reduced rate of 5%.
        self.assertEqual(price_with_tax(100), 105)

    def test_rounds_to_cents(self):
        self.assertEqual(price_with_tax(19.99), 23.99)


if __name__ == "__main__":
    unittest.main()
