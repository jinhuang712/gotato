"""Carts, kept in the database until they expire."""
import time

from shop import db, limits, settings


def add(cart_id, sku, count):
    items = db.get("carts", cart_id) or {"items": {}, "created": time.time()}
    items["items"][sku] = items["items"].get(sku, 0) + count
    if sum(items["items"].values()) > limits.MAX_CART_ITEMS:
        raise ValueError("cart is full")
    db.put("carts", cart_id, items)
    return items


def expired(cart):
    return time.time() - cart["created"] > settings.CART_EXPIRES_HOURS * 3600
