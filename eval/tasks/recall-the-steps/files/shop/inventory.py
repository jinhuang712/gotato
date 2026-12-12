"""Stock levels."""

STOCK = {"MUG": 40, "TEE": 12, "CAP": 0}


def in_stock(sku, quantity=1):
    """Whether quantity of sku is in stock."""
    return STOCK.get(sku, 0) >= quantity


def reserve(sku, quantity):
    """Takes quantity of sku out of stock."""
    if not in_stock(sku, quantity):
        raise ValueError(f"not enough {sku} in stock")
    STOCK[sku] -= quantity
