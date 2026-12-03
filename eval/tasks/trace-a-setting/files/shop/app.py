"""Starts the service."""
from shop import settings
from shop.http import server


def main():
    server.serve(settings.HTTP_PORT, timeout=settings.HTTP_TIMEOUT)


if __name__ == "__main__":
    main()
