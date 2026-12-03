"""Delivers a payment webhook to the merchant's endpoint."""
import json
import time
import urllib.request

from shop import settings


def deliver(url, event):
    """Posts event to url; a failed delivery is tried again after a growing pause."""
    attempts = settings.WEBHOOK_RETRIES + 1
    for attempt in range(attempts):
        try:
            _post(url, event)
            return True
        except OSError:
            if attempt + 1 < attempts:
                time.sleep(settings.WEBHOOK_BACKOFF * (attempt + 1))
    return False


def _post(url, event):
    request = urllib.request.Request(url, json.dumps(event).encode(), {"Content-Type": "application/json"})
    urllib.request.urlopen(request, timeout=settings.WEBHOOK_TIMEOUT).close()
