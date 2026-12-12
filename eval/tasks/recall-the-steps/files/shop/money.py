"""Amounts of money, kept as whole minor units to avoid float error."""

from decimal import ROUND_HALF_UP, Decimal


def to_cents(amount):
    """The amount, a decimal string or number in major units, as whole minor units."""
    return int((Decimal(str(amount)) * 100).quantize(Decimal("1"), rounding=ROUND_HALF_UP))


def format_amount(minor, currency="USD"):
    """minor units as a display string, such as 12.50 USD."""
    return f"{minor // 100}.{minor % 100:02d} {currency}"
