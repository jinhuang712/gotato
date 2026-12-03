"""Prices and stock."""
PRICES = {"mug": 1200, "plate": 1800, "bowl": 1500, "spoon": 300}


def price(sku):
    return PRICES[sku]
