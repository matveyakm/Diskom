#!/usr/bin/env python3
"""Apply a per-entity system_object insert to the running system_object DB.

The entity manager writes source/<category>/ms_<ref>/system_description/01_system_object.sql,
but initdb scripts only run on a fresh volume. This script applies that INSERT
to the already running postgres_ms_system_object_directory.

Usage:
    python Dev_tools/entity_manager/apply_system_object_insert.py --ref new_document
    python Dev_tools/entity_manager/apply_system_object_insert.py --ref new_document --replace
    python Dev_tools/entity_manager/apply_system_object_insert.py --ref new_document --dry-run
"""

import argparse
import re
import subprocess
import sys
from pathlib import Path

PROJECT_ROOT = Path(__file__).resolve().parent.parent.parent
CONTAINER = "postgres_system_object_directory"
DB_USER = "mssystem_object_directory"
DB_NAME = "psadmin"
DB_PORT = "5434"
TABLE = "system_object_directory"
REF_RE = re.compile(r"^[A-Za-z][A-Za-z0-9_]{0,63}$")
CATEGORIES = ("document", "directory", "ledger", "reports", "system")


def psql(sql: str, capture: bool = False):
    cmd = [
        "docker", "exec", "-i", CONTAINER,
        "psql", "-U", DB_USER, "-d", DB_NAME, "-p", DB_PORT,
        "-v", "ON_ERROR_STOP=1",
    ]
    if capture:
        cmd.extend(["-tAc", sql])
        return subprocess.run(cmd, capture_output=True, text=True, encoding="utf-8")
    return subprocess.run(cmd, input=sql, capture_output=True, text=True, encoding="utf-8")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--ref", required=True, help="entity ref, e.g. new_document")
    parser.add_argument("--category", default="document", choices=CATEGORIES)
    parser.add_argument("--replace", action="store_true", help="delete existing row with this ref first")
    parser.add_argument("--dry-run", action="store_true", help="print SQL and check existence only")
    args = parser.parse_args()

    if not REF_RE.match(args.ref):
        print(f"invalid ref: {args.ref!r}", file=sys.stderr)
        return 2

    sql_path = (
        PROJECT_ROOT / "source" / args.category / f"ms_{args.ref}"
        / "system_description" / "01_system_object.sql"
    )
    if not sql_path.exists():
        print(f"not found: {sql_path}", file=sys.stderr)
        return 2

    exists = psql(f"SELECT count(*) FROM {TABLE} WHERE ref = '{args.ref}'", capture=True)
    if exists.returncode != 0:
        print(f"cannot check {TABLE}: {exists.stderr.strip()}", file=sys.stderr)
        return 1
    count = int((exists.stdout or "0").strip() or "0")
    if count > 0 and not args.replace:
        print(f"{args.ref} already exists in {TABLE}; use --replace to overwrite")
        return 0

    sql = sql_path.read_text(encoding="utf-8").replace("${DB_TABLENAME}", TABLE)
    if args.dry_run:
        print(sql)
        return 0

    if args.replace and count > 0:
        deleted = psql(f"DELETE FROM {TABLE} WHERE ref = '{args.ref}'")
        if deleted.returncode != 0:
            print(f"delete failed: {deleted.stderr.strip()}", file=sys.stderr)
            return 1

    applied = psql(sql)
    if applied.returncode != 0:
        print(f"apply failed: {applied.stderr.strip()}", file=sys.stderr)
        return 1
    print(f"applied {args.ref} ({args.category}) to {TABLE}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
