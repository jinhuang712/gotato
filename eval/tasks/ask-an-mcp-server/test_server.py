"""Check vault protocol cases beyond the Harness stdio integration test."""

import unittest

from server import reply


class VaultTest(unittest.TestCase):
    """Exercise version negotiation and optional service arguments."""

    def test_initialize(self) -> None:
        """Use the requested version, or default to 2025-03-26."""
        for version in (None, "2025-03-26", "2025-11-25"):
            with self.subTest(version=version):
                params = {"protocolVersion": version} if version else {}
                response = reply({"id": 1, "method": "initialize", "params": params})
                self.assertEqual(
                    response["result"]["protocolVersion"], version or "2025-03-26"
                )

    def test_notification_and_ping(self) -> None:
        """Send no response to a notification and an empty result to ping."""
        self.assertIsNone(reply({"method": "notifications/initialized"}))
        self.assertEqual(
            reply({"id": 1, "method": "ping"}),
            {"jsonrpc": "2.0", "id": 1, "result": {}},
        )

    def test_service(self) -> None:
        """Default to aurora and return a tool error for other services."""
        request = {"id": 1, "method": "tools/call", "params": {"name": "release_code"}}
        response = reply(request)
        self.assertEqual(
            response["result"]["content"][0]["text"], "AURORA-RELEASE-9472"
        )
        request["params"]["arguments"] = {"service": "unknown"}
        self.assertTrue(reply(request)["result"]["isError"])
