"""Product search."""

from shop.catalog import CATALOG


def search(text):
    """The skus whose name or sku holds text, in any case."""
    text = text.lower()
    return sorted(sku for sku, p in CATALOG.items() if text in p.name.lower() or text in sku.lower())
