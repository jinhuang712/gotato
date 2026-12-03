from shop import limits


def test_clamp():
    assert limits.clamp_retries(9) == limits.MAX_RETRIES
    assert limits.clamp_retries(-1) == 0
