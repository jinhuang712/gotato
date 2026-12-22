import unittest

import prices


class PricesTest(unittest.TestCase):
    def test_with_tax(self):
        self.assertEqual(prices.with_tax(1000, 8), 1080)
        self.assertEqual(prices.with_tax(1005, 10), 1106)


if __name__ == "__main__":
    unittest.main()
