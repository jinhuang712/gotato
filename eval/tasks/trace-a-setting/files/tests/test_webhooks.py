from unittest import mock

from shop.payments import webhooks


def test_gives_up_after_the_retries():
    # In the default environment: 4 retries, so 5 attempts.
    with mock.patch.object(webhooks, "_post", side_effect=OSError), mock.patch("time.sleep"):
        assert webhooks.deliver("http://merchant", {}) is False
        assert webhooks._post.call_count == 5
