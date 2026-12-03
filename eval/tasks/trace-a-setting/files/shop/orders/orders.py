"""Orders: a cart turned into a priced order."""
import uuid

from shop import db, limits
from shop.inventory import inventory


def place(cart_id):
    cart = db.get("carts", cart_id)
    total = sum(inventory.price(sku) * count for sku, count in cart["items"].items())
    if total > limits.MAX_ORDER_CENTS:
        raise ValueError("order too large")
    order = {"id": str(uuid.uuid4()), "items": cart["items"], "total": total, "status": "open"}
    db.put("orders", order["id"], order)
    return order
