"""Sales reports."""

from collections import Counter


def best_sellers(orders, n=3):
    """The n skus sold most across orders, each a dict of sku to quantity."""
    counts = Counter()
    for order in orders:
        counts.update(order)
    return [sku for sku, _ in counts.most_common(n)]
