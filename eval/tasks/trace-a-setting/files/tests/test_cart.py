from shop.cart import cart


def test_expired():
    assert cart.expired({"created": 0})
