#!/usr/bin/env python3
"""Backfill direct document links into ms_document_link.

Reads documents/reports through the public API, takes (id_basis, endpoint_basis)
from each row and posts direct edges to /api/document_link/batch.

Idempotent: link service upserts by (child_endpoint, child_id).
Usage:
    python Dev_tools/backfill_document_links.py
Optional env:
    DISCOM_BASE=https://127.0.0.1:8443
    DISCOM_HOST=discom.spbgu.localhost
"""

import json
import os
import ssl
import urllib.error
import urllib.request

BASE = os.environ.get("DISCOM_BASE", "https://127.0.0.1:8443")
HOST = os.environ.get("DISCOM_HOST", "discom.spbgu.localhost")
CTX = ssl._create_unverified_context()


def call(method, path, body=None):
    data = None if body is None else json.dumps(body).encode("utf-8")
    req = urllib.request.Request(BASE + path, method=method, data=data)
    req.add_header("Host", HOST)
    req.add_header("Content-Type", "application/json")
    with urllib.request.urlopen(req, context=CTX, timeout=30) as response:
        raw = response.read()
    return json.loads(raw) if raw else None


def main():
    menu = call("GET", "/api/system_object_directory?limit=100")["data"]
    endpoints = [
        item["ref"]
        for item in menu
        if not item.get("is_group")
        and item.get("id_group") in (2, 3)
        and item.get("status") != 0
        and item.get("ref")
        and item.get("ref") != "#"
    ]

    rows = []
    skipped = []
    for endpoint in endpoints:
        try:
            page = 1
            while page <= 100:
                response = call("GET", f"/api/{endpoint}?limit=100&page={page}")
                data = response.get("data") or []
                for row in data:
                    rows.append((endpoint, row))
                if not (response.get("pagination") or {}).get("has_next"):
                    break
                page += 1
        except (urllib.error.HTTPError, urllib.error.URLError, json.JSONDecodeError) as exc:
            skipped.append((endpoint, str(exc)))
            print(f"skip {endpoint}: {exc}")

    by_key = {f"{endpoint}:{row['id']}": (endpoint, row) for endpoint, row in rows}

    def parent_key(endpoint, row):
        basis_id = int(row.get("id_basis") or 0)
        basis_endpoint = (row.get("endpoint_basis") or "").strip()
        return f"{basis_endpoint}:{basis_id}" if basis_id > 0 and basis_endpoint else None

    depth_cache = {}

    def depth(key, seen=None):
        if key in depth_cache:
            return depth_cache[key]
        seen = seen or set()
        if key in seen:
            return 0
        seen.add(key)
        entry = by_key.get(key)
        parent = parent_key(*entry) if entry else None
        value = depth(parent, seen) + 1 if parent else 0
        depth_cache[key] = value
        return value

    edges = []
    for endpoint, row in rows:
        parent = parent_key(endpoint, row)
        if not parent:
            continue
        parent_endpoint, parent_id = parent.split(":", 1)
        edges.append({
            "parent_endpoint": parent_endpoint,
            "parent_id": int(parent_id),
            "child_endpoint": endpoint,
            "child_id": int(row["id"]),
            "id_user": int(row.get("id_user") or 0),
            "_depth": depth(f"{endpoint}:{row['id']}"),
        })

    edges.sort(key=lambda e: (e["_depth"], e["child_endpoint"], e["child_id"]))
    payload = [{k: v for k, v in edge.items() if k != "_depth"} for edge in edges]

    total_saved = 0
    for i in range(0, len(payload), 500):
        result = call("POST", "/api/document_link/batch", payload[i:i + 500])
        total_saved += int(result.get("saved") or 0)
        for failure in result.get("failed") or []:
            print(f"failed: {failure}")

    print(f"endpoints={len(endpoints)} rows={len(rows)} edges={len(payload)} saved={total_saved}")
    if skipped:
        print("skipped:", ", ".join(name for name, _ in skipped))


if __name__ == "__main__":
    main()
