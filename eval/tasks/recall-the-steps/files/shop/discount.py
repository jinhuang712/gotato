"""Discount codes."""

from shop.money import to_cents

CODES = {"WELCOME5": ("fixed", "5.00"), "TENOFF": ("percent", 10)}


def discount(code, subtotal):
    """The discount in minor units that code gives on subtotal, never more than subtotal."""
    if code not in CODES:
        return 0
    kind, value = CODES[code]
    if kind == "fixed":
        off = to_cents(value)
    else:
        off = subtotal * value // 100
    return min(off, subtotal)
