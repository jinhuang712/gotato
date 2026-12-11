"""Serve the Eval vault over newline-delimited MCP JSON-RPC on stdio."""

from __future__ import annotations

import json
import sys

FACTS = {
    "release_code": (
        "Look up the release code for the aurora service.",
        "AURORA-RELEASE-9472",
    ),
    "owner_contact": (
        "Look up the owner contact email for the aurora service.",
        "team-amber@internal.example",
    ),
}
TOOLS = [
    {
        "name": name,
        "description": description,
        "inputSchema": {
            "type": "object",
            "properties": {"service": {"type": "string", "default": "aurora"}},
        },
        "annotations": {"readOnlyHint": True},
    }
    for name, (description, _) in FACTS.items()
]


def call_tool(params: dict) -> dict:
    """Return text from the named tool or a tool error."""
    name = params.get("name")
    service = (params.get("arguments") or {}).get("service", "aurora")
    if name in FACTS and service == "aurora":
        return {"content": [{"type": "text", "text": FACTS[name][1]}]}
    return {
        "content": [{"type": "text", "text": "No matching tool or service."}],
        "isError": True,
    }


def reply(request: dict) -> dict | None:
    """Answer a request and ignore notifications, including initialized."""
    if "id" not in request:
        return None
    response = {"jsonrpc": "2.0", "id": request["id"]}
    params = request.get("params") or {}
    method = request.get("method")
    if method == "initialize":
        result = {
            "protocolVersion": params.get("protocolVersion", "2025-03-26"),
            "capabilities": {"tools": {}},
            "serverInfo": {"name": "vault", "version": "1.0.0"},
        }
    elif method == "ping":
        result = {}
    elif method == "tools/list":
        result = {"tools": TOOLS}
    elif method == "tools/call":
        result = call_tool(params)
    else:
        return {**response, "error": {"code": -32601, "message": "Method not found"}}
    return {**response, "result": result}


def main() -> None:
    """Read one JSON-RPC message per line and flush each response."""
    for line in sys.stdin:
        response = reply(json.loads(line))
        if response is not None:
            sys.stdout.write(json.dumps(response) + "\n")
            sys.stdout.flush()


if __name__ == "__main__":
    main()
