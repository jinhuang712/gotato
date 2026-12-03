# Settings

Every setting lives in `config/defaults.toml`. An environment changes some of them in its own file, `config/<env>.toml`,
chosen by `SHOP_ENV`. Code reads them through `shop/settings.py` only.
