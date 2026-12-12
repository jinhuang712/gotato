"""The products the shop sells."""

from dataclasses import dataclass

from shop.money import to_cents


@dataclass(frozen=True)
class Product:
    """A product, priced in minor units."""

    sku: str
    name: str
    price_cents: int
    weight_grams: int = 0


def product(sku, name, price, weight_grams=0):
    """A Product priced at price, in major units."""
    return Product(sku, name, to_cents(price), weight_grams)


CATALOG = {
    "MUG": product("MUG", "Coffee mug", "8.50", 350),
    "TEE": product("TEE", "T-shirt", "15.00", 200),
    "CAP": product("CAP", "Cap", "12.25", 120),
}
