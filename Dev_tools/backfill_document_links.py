#!/usr/bin/env python3
"""Backfill direct document links into ms_system_document_link.

Reads documents/reports through the public API, takes (id_basis, endpoint_basis)
from each row and posts direct edges to /api/document_link/batch.

Only edges whose parent exists in the fetched snapshot are posted. Endpoints that
failed to load are reported separately: edges into them are not posted because
their parent's existence cannot be verified. The script exits non-zero if the
snapshot is incomplete or any edge fails to save.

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
import sys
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
            while True:
                response = call("GET", f"/api/{endpoint}?limit=100&page={page}")
                data = response.get("data") or []
                for row in data:
                    rows.append((endpoint, row))
                pagination = response.get("pagination") or {}
                if not pagination.get("has_next"):
                    break
                page += 1
                if page > 1000:
                    raise RuntimeError("pagination exceeded 1000 pages")
        except (urllib.error.HTTPError, urllib.error.URLError,
                json.JSONDecodeError, RuntimeError) as exc:
            skipped.append((endpoint, str(exc)))
            print(f"skip {endpoint}: {exc}")

    by_key = {f"{endpoint}:{row['id']}": (endpoint, row) for endpoint, row in rows}
    skipped_endpoints = {name for name, _ in skipped}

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
    orphans = []
    unverifiable = []
    for endpoint, row in rows:
        parent = parent_key(endpoint, row)
        if not parent:
            continue

        parent_endpoint, parent_id = parent.split(":", 1)
        if parent not in by_key:
            item = (endpoint, row.get("id"), parent)
            if parent_endpoint in skipped_endpoints:
                unverifiable.append(item)
            else:
                orphans.append(item)
            continue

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
    failed_edges = []
    for i in range(0, len(payload), 500):
        chunk = payload[i:i + 500]
        try:
            result = call("POST", "/api/document_link/batch", chunk)
        except (urllib.error.HTTPError, urllib.error.URLError, json.JSONDecodeError) as exc:
            failed_edges.append(f"batch {i // 500 + 1}: {exc}")
            print(f"batch {i // 500 + 1} failed: {exc}")
            continue
        total_saved += int(result.get("saved") or 0)
        for failure in result.get("failed") or []:
            failed_edges.append(failure)
            print(f"failed: {failure}")

    print(f"endpoints={len(endpoints)} rows={len(rows)} edges={len(payload)} saved={total_saved}")

    if skipped:
        print("skipped endpoints:", ", ".join(name for name, _ in skipped))

    if orphans:
        print(f"orphans={len(orphans)}: родитель не найден в выгруженных строках")
        for child_endpoint, child_id, parent in orphans[:10]:
            print(f"  {child_endpoint}:{child_id} -> {parent}")

    if unverifiable:
        print(f"unverifiable={len(unverifiable)}: эндпоинт родителя был пропущен при выгрузке")
        for child_endpoint, child_id, parent in unverifiable[:10]:
            print(f"  {child_endpoint}:{child_id} -> {parent}")

    if failed_edges:
        print(f"failed={len(failed_edges)}")

    if skipped or orphans or unverifiable or failed_edges:
        sys.exit(1)


if __name__ == "__main__":
    main()
