"""The webhooks of the old API, before shop/payments/webhooks.py. No longer used."""
import urllib.request

ATTEMPTS = 3


def deliver(url, body):
    for _ in range(ATTEMPTS):
        try:
            urllib.request.urlopen(url, body, timeout=5).close()
            return True
        except OSError:
            pass
    return False
