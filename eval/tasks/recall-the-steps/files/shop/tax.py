"""Sales tax by region."""

from shop.catalog import CATALOG

RATES = {"CA": 725, "NY": 400, "OR": 0}  # in hundredths of a percent


def tax(lines, region):
    """The tax in minor units on lines, a dict of sku to quantity, in region."""
    rate = RATES.get(region, 0)
    taxable = sum(CATALOG[sku].price_cents * qty for sku, qty in lines.items())
    return taxable * rate // 10000
