# shop

The order service of a small web shop: carts, orders, payments, and the webhooks that tell a merchant a payment went through.

Run it with `SHOP_ENV=production python3 -m shop.app`. The settings are read from `config/defaults.toml`, and the file of
the environment named by `SHOP_ENV` is laid over them; see `shop/settings.py`.

See `docs/` for the design notes.
