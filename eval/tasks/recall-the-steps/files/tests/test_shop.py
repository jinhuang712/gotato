import unittest

from shop.cart import Cart
from shop.catalog import CATALOG
from shop.discount import discount
from shop.invoice import invoice
from shop.money import format_amount, to_minor
from shop.shipping import shipping
from shop.tax import tax


class Money(unittest.TestCase):
    def test_an_amount_becomes_minor_units(self):
        self.assertEqual(to_minor("8.50"), 850)
        self.assertEqual(to_minor("0.005"), 1)

    def test_an_amount_displays(self):
        self.assertEqual(format_amount(1250), "12.50 USD")


class Pricing(unittest.TestCase):
    def test_a_product_has_its_price_in_minor_units(self):
        self.assertEqual(CATALOG["CAP"].price_minor, 1225)

    def test_a_cart_sums_its_lines(self):
        cart = Cart()
        cart.add("MUG", 2)
        cart.add("TEE")
        self.assertEqual(cart.subtotal(), 3200)

    def test_a_code_takes_off_at_most_the_subtotal(self):
        self.assertEqual(discount("WELCOME5", 300), 300)
        self.assertEqual(discount("TENOFF", 3200), 320)

    def test_tax_and_shipping(self):
        self.assertEqual(tax({"TEE": 2}, "CA"), 217)
        self.assertEqual(shipping(400, 1000), 400)
        self.assertEqual(shipping(400, 5000), 0)

    def test_an_invoice_adds_it_up(self):
        cart = Cart()
        cart.add("TEE", 2)
        bill = invoice(cart, "NY", "WELCOME5")
        self.assertEqual(bill["total"], 3000 - 500 + 120 + 400)


if __name__ == "__main__":
    unittest.main()
