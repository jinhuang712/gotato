"""Hard limits that no configuration can raise."""

# A merchant's endpoint that fails this often is down; more retries only delay the alert.
MAX_RETRIES = 5

# The largest order the shop takes, in cents.
MAX_ORDER_CENTS = 500_000

# The most items in one cart.
MAX_CART_ITEMS = 200


def clamp_retries(retries):
    """Returns retries, at most MAX_RETRIES and at least 0."""
    return max(0, min(retries, MAX_RETRIES))
