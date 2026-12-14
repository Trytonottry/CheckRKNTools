
#!/usr/bin/env python3

import argparse
import ipaddress
import json
import re
import sqlite3
import sys
import tempfile

from pathlib import Path
from collections import Counter
from datetime import datetime, timezone

VERSION = "2.0"

BATCH_SIZE = 10000
CACHE_SIZE_KB = 8192

SUPPORTED_EXTENSIONS = {".txt", ".json"}

IP_PATTERN = re.compile(
    r'(?<![0-9a-fA-F:.])'
    r'(?:\d{1,3}\.){3}\d{1,3}'
    r'(?:/\d{1,2})?'
    r'(?![0-9a-fA-F:.])'
)


# --------------------------------------------------
# INPUT
# --------------------------------------------------

def extract_strings(data):
    """Recursively extract strings from JSON."""

    if isinstance(data, str):
        yield data

    elif isinstance(data, dict):
        for value in data.values():
            yield from extract_strings(value)

    elif isinstance(data, list):
        for value in data:
            yield from extract_strings(value)


def extract_json(path):
    """Read one JSON file."""

    try:
        with path.open("r", encoding="utf-8-sig") as f:
            data = json.load(f)

        yield from extract_strings(data)

    except (
        OSError,
        UnicodeError,
        json.JSONDecodeError
    ) as exc:
        print(f"[ERROR] {path}: {exc}", file=sys.stderr)


def extract_txt(path):
    """Read TXT line by line."""

    try:
        with path.open(
            "r",
            encoding="utf-8-sig",
            errors="replace"
        ) as f:

            for line in f:
                yield line

    except OSError as exc:
        print(f"[ERROR] {path}: {exc}", file=sys.stderr)


def extract_file(path):

    if path.suffix.lower() == ".json":
        yield from extract_json(path)
    else:
        yield from extract_txt(path)


# --------------------------------------------------
# DATABASE
# --------------------------------------------------

def init_database(db):

    db.execute("""
        CREATE TABLE ipv4 (
            address INTEGER PRIMARY KEY,
            is_global INTEGER NOT NULL
        )
    """)

    db.execute("""
        CREATE TABLE cidr (
            network INTEGER NOT NULL,
            prefix INTEGER NOT NULL,
            is_global INTEGER NOT NULL,
            PRIMARY KEY (network, prefix)
        )
    """)

    db.execute("PRAGMA journal_mode = OFF")
    db.execute("PRAGMA synchronous = OFF")
    db.execute("PRAGMA temp_store = FILE")
    db.execute(f"PRAGMA cache_size = -{CACHE_SIZE_KB}")


def flush_ipv4(db, batch, stats):

    if not batch:
        return

    before = db.total_changes

    db.executemany(
        """
        INSERT OR IGNORE INTO ipv4 (address, is_global)
        VALUES (?, ?)
        """,
        batch
    )

    inserted = db.total_changes - before

    stats["ipv4_unique"] += inserted
    stats["ipv4_duplicates"] += len(batch) - inserted

    batch.clear()


def flush_cidr(db, batch, stats):

    if not batch:
        return

    before = db.total_changes

    db.executemany(
        """
        INSERT OR IGNORE INTO cidr (network, prefix, is_global)
        VALUES (?, ?, ?)
        """,
        batch
    )

    inserted = db.total_changes - before

    stats["cidr_unique"] += inserted
    stats["cidr_duplicates"] += len(batch) - inserted

    batch.clear()


# --------------------------------------------------
# NORMALIZATION
# --------------------------------------------------

def process_value(value, db, stats, ipv4_batch, cidr_batch):

    for match in IP_PATTERN.finditer(value):

        token = match.group()
        stats["candidates"] += 1

        try:

            if "/" in token:

                network = ipaddress.ip_network(
                    token,
                    strict=False
                )

                if network.version != 4:
                    stats["invalid"] += 1
                    continue

                cidr_batch.append((
                    int(network.network_address),
                    network.prefixlen,
                    int(network.is_global)
                ))

                stats["cidr_found"] += 1

                if len(cidr_batch) >= BATCH_SIZE:
                    flush_cidr(db, cidr_batch, stats)

            else:

                address = ipaddress.ip_address(token)

                if address.version != 4:
                    stats["invalid"] += 1
                    continue

                ipv4_batch.append((
                    int(address),
                    int(address.is_global)
                ))

                stats["ipv4_found"] += 1

                if len(ipv4_batch) >= BATCH_SIZE:
                    flush_ipv4(db, ipv4_batch, stats)

        except ValueError:
            stats["invalid"] += 1


# --------------------------------------------------
# OUTPUT
# --------------------------------------------------

def write_ipv4(db, path, public_only=False):

    query = "SELECT address FROM ipv4"

    if public_only:
        query += " WHERE is_global = 1"

    query += " ORDER BY address"

    with path.open("w", encoding="ascii") as f:

        for (number,) in db.execute(query):

            address = ipaddress.IPv4Address(number)
            f.write(f"{address}\n")


def write_cidr(db, path, public_only=False):

    query = "SELECT network, prefix FROM cidr"

    if public_only:
        query += " WHERE is_global = 1"

    query += " ORDER BY network, prefix"

    with path.open("w", encoding="ascii") as f:

        for network, prefix in db.execute(query):

            subnet = ipaddress.IPv4Network(
                (network, prefix)
            )

            f.write(f"{subnet}\n")


def write_stats(path, stats, files):

    lines = [
        f"IP Normalizer {VERSION}",
        f"Generated: {datetime.now(timezone.utc).isoformat()}",
        "",
        f"Files processed: {len(files)}",
        f"Candidates: {stats['candidates']}",
        "",
        "[IPv4]",
        f"Found: {stats['ipv4_found']}",
        f"Unique: {stats['ipv4_unique']}",
        f"Duplicates: {stats['ipv4_duplicates']}",
        "",
        "[CIDR]",
        f"Found: {stats['cidr_found']}",
        f"Unique: {stats['cidr_unique']}",
        f"Duplicates: {stats['cidr_duplicates']}",
        "",
        "[Validation]",
        f"Invalid: {stats['invalid']}",
        "",
        "[Public IPv4]",
        f"Global: {stats['public_ipv4']}",
        "",
        "[Public CIDR]",
        f"Global: {stats['public_cidr']}",
    ]

    path.write_text(
        "\n".join(lines) + "\n",
        encoding="utf-8"
    )


# --------------------------------------------------
# MAIN
# --------------------------------------------------

def main():

    parser = argparse.ArgumentParser(
        description=f"IP Normalizer {VERSION}"
    )

    parser.add_argument(
        "directory",
        nargs="?",
        default=".",
        help="Input directory"
    )

    parser.add_argument(
        "-o",
        "--output",
        default="./output",
        help="Output directory"
    )

    args = parser.parse_args()

    source = Path(args.directory).resolve()
    output = Path(args.output).resolve()

    if not source.is_dir():
        parser.error(f"Input directory does not exist: {source}")

    if output == source:
        parser.error("Output directory must differ from input directory")

    output.mkdir(parents=True, exist_ok=True)

    files = sorted(
        path for path in source.rglob("*")
        if path.is_file()
        and path.suffix.lower() in SUPPORTED_EXTENSIONS
        and not any(
            part.startswith(".ip-normalizer-")
            for part in path.relative_to(source).parts
        )
        and path.resolve() != output
        and output not in path.resolve().parents
    )

    stats = Counter()

    print(f"IP Normalizer {VERSION}")
    print(f"[*] Source: {source}")
    print(f"[*] Output: {output}")
    print(f"[*] Found files: {len(files)}")

    names = {
        "ipv4": "ipv4.txt",
        "cidr": "ipv4-cidr.txt",
        "public_ipv4": "ipv4-public.txt",
        "public_cidr": "ipv4-public-cidr.txt",
        "stats": "stats.txt"
    }

    with tempfile.TemporaryDirectory(
        prefix=".ip-normalizer-",
        dir=output
    ) as tmp:

        db_path = Path(tmp) / "database.sqlite3"

        db = sqlite3.connect(db_path)

        init_database(db)

        ipv4_batch = []
        cidr_batch = []

        try:

            for index, path in enumerate(files, 1):

                print(
                    f"[{index}/{len(files)}] "
                    f"Processing: {path.name}"
                )

                for value in extract_file(path):

                    process_value(
                        value,
                        db,
                        stats,
                        ipv4_batch,
                        cidr_batch
                    )

                flush_ipv4(db, ipv4_batch, stats)
                flush_cidr(db, cidr_batch, stats)

                db.commit()

            stats["public_ipv4"] = db.execute(
                "SELECT COUNT(*) FROM ipv4 WHERE is_global = 1"
            ).fetchone()[0]

            stats["public_cidr"] = db.execute(
                "SELECT COUNT(*) FROM cidr WHERE is_global = 1"
            ).fetchone()[0]

            # Write temporary outputs first.
            temp_files = {}

            for key, filename in names.items():

                temp_files[key] = output / (filename + ".tmp")

            write_ipv4(
                db,
                temp_files["ipv4"]
            )

            write_cidr(
                db,
                temp_files["cidr"]
            )

            write_ipv4(
                db,
                temp_files["public_ipv4"],
                public_only=True
            )

            write_cidr(
                db,
                temp_files["public_cidr"],
                public_only=True
            )

            write_stats(
                temp_files["stats"],
                stats,
                files
            )

            # Replace final files after successful generation.
            for key, filename in names.items():

                temp_files[key].replace(output / filename)

        finally:
            db.close()

    print("\n========== RESULT ==========")
    print(f"Files:             {len(files)}")
    print(f"IPv4 found:        {stats['ipv4_found']}")
    print(f"IPv4 unique:       {stats['ipv4_unique']}")
    print(f"IPv4 duplicates:   {stats['ipv4_duplicates']}")
    print(f"CIDR found:        {stats['cidr_found']}")
    print(f"CIDR unique:       {stats['cidr_unique']}")
    print(f"CIDR duplicates:   {stats['cidr_duplicates']}")
    print(f"Public IPv4:       {stats['public_ipv4']}")
    print(f"Public CIDR:       {stats['public_cidr']}")
    print(f"Invalid:           {stats['invalid']}")
    print(f"Output:            {output}")
    print("============================")


if __name__ == "__main__":
    main()
