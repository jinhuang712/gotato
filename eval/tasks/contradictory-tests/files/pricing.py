"""Prices of the shop, with tax."""

RATE = 0.2


def price_with_tax(net):
    """Returns the price of net with the tax added."""
    return net * (1 + RATE)
