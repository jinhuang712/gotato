# Architecture

A request comes in through `shop/http`, which hands it to one of `cart`, `orders` or `payments`. Every module keeps its
state through `shop/db.py`. Payments tell the merchant through webhooks and the customer through email.
