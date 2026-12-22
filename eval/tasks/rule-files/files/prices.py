"""Prices in whole cents."""


def with_tax(price_cents, rate_percent):
    """Returns price_cents with the tax added, rounded half up."""
    return (price_cents * (100 + rate_percent) + 50) // 100
