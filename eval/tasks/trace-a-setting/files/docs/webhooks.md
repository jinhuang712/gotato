# Webhooks

When a payment settles, the shop posts an event to the merchant's endpoint. A delivery that fails is retried 3 times,
5 seconds apart, and then dropped; the merchant sees the order in the dashboard either way.

The event is JSON: `{"order": "<id>", "status": "paid" | "failed"}`.
