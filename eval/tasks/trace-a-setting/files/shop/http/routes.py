"""Maps a path to its handler."""
import json

from shop.cart import cart
from shop.orders import orders
from shop.payments import payments


def dispatch(path, raw):
    data = json.loads(raw or b"{}")
    if path == "/cart/add":
        return 200, json.dumps(cart.add(data["cart"], data["sku"], data["count"])).encode()
    if path == "/orders":
        return 201, json.dumps(orders.place(data["cart"])).encode()
    if path == "/payments/callback":
        payments.settle(data["order"], data["status"])
        return 204, b""
    return 404, b"not found"
