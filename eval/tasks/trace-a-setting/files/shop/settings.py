"""The settings of the service: config/defaults.toml, with the file of the environment SHOP_ENV names laid over it."""
import os
import tomllib

from shop import limits

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def _load(name):
    path = os.path.join(ROOT, "config", name + ".toml")
    if not os.path.exists(path):
        return {}
    with open(path, "rb") as f:
        return tomllib.load(f)


def _merge(base, over):
    merged = {key: dict(value) if isinstance(value, dict) else value for key, value in base.items()}
    for key, value in over.items():
        if isinstance(value, dict):
            merged.setdefault(key, {}).update(value)
        else:
            merged[key] = value
    return merged


ENV = os.environ.get("SHOP_ENV", "development")
CONFIG = _merge(_load("defaults"), _load(ENV))

HTTP_PORT = CONFIG["http"]["port"]
HTTP_TIMEOUT = CONFIG["http"]["timeout_seconds"]
DB_URL = CONFIG["db"]["url"]
DB_RETRIES = CONFIG["db"]["retries"]
EMAIL_SENDER = CONFIG["email"]["sender"]
EMAIL_RETRIES = CONFIG["email"]["retries"]
WEBHOOK_TIMEOUT = CONFIG["webhooks"]["timeout_seconds"]
WEBHOOK_RETRIES = limits.clamp_retries(CONFIG["webhooks"]["retries"])
WEBHOOK_BACKOFF = CONFIG["webhooks"]["backoff_seconds"]
CART_EXPIRES_HOURS = CONFIG["cart"]["expires_hours"]
