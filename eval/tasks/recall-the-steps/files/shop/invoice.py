"""The invoice of a cart."""

from shop.catalog import CATALOG
from shop.discount import discount
from shop.money import format_amount
from shop.shipping import shipping
from shop.tax import tax


def invoice(cart, region, code=None):
    """The lines and totals of cart, in minor units."""
    lines = [(sku, qty, CATALOG[sku].price_cents * qty) for sku, qty in sorted(cart.lines.items())]
    subtotal = cart.subtotal()
    off = discount(code, subtotal) if code else 0
    total = subtotal - off + tax(cart.lines, region) + shipping(cart.weight(), subtotal)
    return {"lines": lines, "subtotal": subtotal, "discount": off, "total": total, "display": format_amount(total)}
