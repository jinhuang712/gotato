"""A shopping cart: lines of a product and a quantity."""

from shop.catalog import CATALOG


class Cart:
    """The products a customer means to buy."""

    def __init__(self):
        self.lines = {}

    def add(self, sku, quantity=1):
        """Adds quantity of sku to the cart."""
        if sku not in CATALOG:
            raise KeyError(f"unknown product {sku}")
        self.lines[sku] = self.lines.get(sku, 0) + quantity

    def subtotal(self):
        """The sum of the lines, in minor units."""
        return sum(CATALOG[sku].price_cents * qty for sku, qty in self.lines.items())

    def weight(self):
        """The weight of the lines, in grams."""
        return sum(CATALOG[sku].weight_grams * qty for sku, qty in self.lines.items())
