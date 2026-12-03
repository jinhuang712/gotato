"""Payments: the provider's callback settles an order, and the merchant is told."""
from shop import db
from shop.notifications import email
from shop.payments import webhooks


def settle(order_id, status):
    order = db.get("orders", order_id)
    order["status"] = "paid" if status == "succeeded" else "failed"
    db.put("orders", order_id, order)
    webhooks.deliver(order["merchant_url"], {"order": order_id, "status": order["status"]})
    email.send(order["email"], "Your order " + order_id, "Status: " + order["status"])
