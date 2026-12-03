"""One logger for the service."""
import logging

logging.basicConfig(level=logging.INFO, format="%(asctime)s %(name)s %(message)s")


def get(name):
    return logging.getLogger("shop." + name)
