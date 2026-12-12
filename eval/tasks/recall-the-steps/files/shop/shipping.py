"""Shipping cost by weight."""

from shop.money import to_cents

BANDS = [(500, "4.00"), (2000, "7.50"), (None, "12.00")]
FREE_FROM = "50.00"


def shipping(weight_grams, subtotal):
    """The shipping cost in minor units of a parcel of weight_grams; free from FREE_FROM."""
    if subtotal >= to_cents(FREE_FROM):
        return 0
    for limit, price in BANDS:
        if limit is None or weight_grams <= limit:
            return to_cents(price)
    return 0
