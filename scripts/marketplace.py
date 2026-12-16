#!/usr/bin/env python3
"""Produce submission drafts from a saved Mu /openapi.json. No network access."""
import argparse
import json
from pathlib import Path
from urllib.parse import urlsplit


def drafts(doc):
    base = doc["servers"][0]["url"].rstrip("/")
    url = urlsplit(base)
    if url.scheme != "https" or not url.hostname or url.username or url.path or url.query or url.fragment:
        raise ValueError("Use a public HTTPS origin")
    yield {"market": "Agent402", "destination": "https://agent402.tools/sell", "origin": base}
    yield {"market": "x402scan", "destination": "https://www.x402scan.com/resources/register", "origin": base}
    for path, route in doc["paths"].items():
        op = route.get("post", {})
        if "x-payment-info" not in op or not path.startswith("/") or path.startswith("//"):
            continue
        endpoint = base + path
        example = op["requestBody"]["content"]["application/json"]["example"]
        title = op["operationId"].replace("_", " ").replace("-", " ")
        fields = dict(url=endpoint, name=title, description=op["description"])
        yield {"market": "402 Index", "destination": "https://402index.io/api/v1/register",
               "body": dict(fields, protocol="x402", http_method="POST", probe_body=json.dumps(example))}
        yield {"market": "x402dash", "destination": "https://api.x402dash.com/v1/register",
               "body": fields, "check_get_probe_first": True}
        yield {"market": "x402 Trust", "destination": "https://x402-trust.com/submit", "fields": fields}
        target = "agent-marketplace/list" if path.startswith("/jobs/") else "list"
        yield {"market": "PayAPI", "destination": "https://payapi.market/" + target,
               "fields": fields, "example": example}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("openapi", type=Path)
    doc = json.loads(parser.parse_args().openapi.read_text())
    print(json.dumps(list(drafts(doc)), indent=2, ensure_ascii=False))
