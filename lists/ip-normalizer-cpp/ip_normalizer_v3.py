#!/usr/bin/env python3
"""Memory-bounded IPv4/CIDR normalizer with parallel workers."""

import argparse
import ipaddress
import json
import multiprocessing as mp
import os
import queue
import re
import sqlite3
import sys
import tempfile
import threading
import time

from collections import Counter
from datetime import datetime, timezone
from pathlib import Path

VERSION = "3.0"
DEFAULT_BATCH_SIZE = 5000
DEFAULT_CHUNK_LINES = 1000
DEFAULT_CACHE_SIZE_KB = 65536
SUPPORTED_EXTENSIONS = {".txt", ".json"}

IP_PATTERN = re.compile(
    r"(?<![0-9a-fA-F:.])"
    r"(?:\d{1,3}\.){3}\d{1,3}"
    r"(?:/\d{1,2})?"
    r"(?![0-9a-fA-F:.])"
)


# ---------------------------------------------------------------------------
# INPUT
# ---------------------------------------------------------------------------

def extract_strings(data):
    """Recursively yield strings from a decoded JSON value."""
    if isinstance(data, str):
        yield data
    elif isinstance(data, dict):
        for value in data.values():
            yield from extract_strings(value)
    elif isinstance(data, list):
        for value in data:
            yield from extract_strings(value)


def iter_json_file(path):
    """Read JSON. TXT is streamed; JSON is currently decoded as one document."""
    with path.open("r", encoding="utf-8-sig") as stream:
        data = json.load(stream)
    yield from extract_strings(data)


# ---------------------------------------------------------------------------
# DATABASE
# ---------------------------------------------------------------------------

def init_database(db, cache_size_kb):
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
        ) WITHOUT ROWID
    """)
    db.execute("PRAGMA journal_mode = OFF")
    db.execute("PRAGMA synchronous = OFF")
    db.execute("PRAGMA temp_store = FILE")
    db.execute(f"PRAGMA cache_size = -{int(cache_size_kb)}")
    db.execute("PRAGMA locking_mode = EXCLUSIVE")


def insert_batch(db, kind, batch, stats):
    if not batch:
        return

    table = "ipv4" if kind == "ipv4" else "cidr"
    if kind == "ipv4":
        sql = "INSERT OR IGNORE INTO ipv4 (address, is_global) VALUES (?, ?)"
    else:
        sql = (
            "INSERT OR IGNORE INTO cidr (network, prefix, is_global) "
            "VALUES (?, ?, ?)"
        )

    before = db.total_changes
    db.executemany(sql, batch)
    inserted = db.total_changes - before

    stats[f"{kind}_unique"] += inserted
    stats[f"{kind}_duplicates"] += len(batch) - inserted


# ---------------------------------------------------------------------------
# WORKERS
# ---------------------------------------------------------------------------

def process_text(value, stats, ipv4_batch, cidr_batch, result_queue, batch_size):
    for match in IP_PATTERN.finditer(value):
        token = match.group(0)
        stats["candidates"] += 1

        try:
            if "/" in token:
                network = ipaddress.IPv4Network(token, strict=False)
                cidr_batch.append((
                    int(network.network_address),
                    network.prefixlen,
                    int(network.is_global),
                ))
                stats["cidr_found"] += 1

                if len(cidr_batch) >= batch_size:
                    result_queue.put(("batch", "cidr", cidr_batch))
                    cidr_batch = []
            else:
                address = ipaddress.IPv4Address(token)
                ipv4_batch.append((int(address), int(address.is_global)))
                stats["ipv4_found"] += 1

                if len(ipv4_batch) >= batch_size:
                    result_queue.put(("batch", "ipv4", ipv4_batch))
                    ipv4_batch = []

        except ValueError:
            stats["invalid"] += 1

    return ipv4_batch, cidr_batch


def worker_main(task_queue, result_queue, batch_size):
    """Consume bounded tasks and send bounded batches to the single DB writer."""
    while True:
        task = task_queue.get()
        if task is None:
            break

        task_type, source_name, payload, is_last = task
        stats = Counter()
        ipv4_batch = []
        cidr_batch = []

        try:
            if task_type == "txt":
                values = payload
            elif task_type == "json":
                values = iter_json_file(Path(payload))
            elif task_type == "dispatch_error":
                stats["file_errors"] += 1
                result_queue.put(("error", source_name, payload))
                values = ()
            else:
                raise ValueError(f"Unknown task type: {task_type}")

            for value in values:
                ipv4_batch, cidr_batch = process_text(
                    value, stats, ipv4_batch, cidr_batch,
                    result_queue, batch_size
                )

            if ipv4_batch:
                result_queue.put(("batch", "ipv4", ipv4_batch))
            if cidr_batch:
                result_queue.put(("batch", "cidr", cidr_batch))

        except (OSError, UnicodeError, json.JSONDecodeError) as exc:
            stats["file_errors"] += 1
            result_queue.put(("error", source_name, str(exc)))
        except Exception as exc:
            stats["file_errors"] += 1
            result_queue.put(("error", source_name, f"{type(exc).__name__}: {exc}"))

        result_queue.put(("task_stats", dict(stats)))
        result_queue.put(("task_done",))
        if is_last:
            result_queue.put(("file_done", source_name))

    result_queue.put(("worker_done",))


# ---------------------------------------------------------------------------
# DISPATCHER
# ---------------------------------------------------------------------------

def dispatch_files(files, task_queue, workers, chunk_lines):
    """Read TXT files incrementally and split them into bounded line chunks."""
    try:
        for path in files:
            if path.suffix.lower() == ".json":
                task_queue.put(("json", str(path), str(path), True))
                continue

            try:
                with path.open(
                    "r", encoding="utf-8-sig", errors="replace"
                ) as stream:
                    chunk = []
                    for line in stream:
                        chunk.append(line)
                        if len(chunk) >= chunk_lines:
                            task_queue.put(("txt", str(path), chunk, False))
                            chunk = []

                    # Always mark the final chunk, including an empty file.
                    task_queue.put(("txt", str(path), chunk, True))
            except OSError as exc:
                task_queue.put(("dispatch_error", str(path), str(exc), True))
    finally:
        for _ in range(workers):
            task_queue.put(None)


# ---------------------------------------------------------------------------
# OUTPUT
# ---------------------------------------------------------------------------

def write_ipv4(db, path, public_only=False):
    query = "SELECT address FROM ipv4"
    if public_only:
        query += " WHERE is_global = 1"
    query += " ORDER BY address"

    with path.open("w", encoding="ascii") as stream:
        for (number,) in db.execute(query):
            stream.write(f"{ipaddress.IPv4Address(number)}\n")


def write_cidr(db, path, public_only=False):
    query = "SELECT network, prefix FROM cidr"
    if public_only:
        query += " WHERE is_global = 1"
    query += " ORDER BY network, prefix"

    with path.open("w", encoding="ascii") as stream:
        for network, prefix in db.execute(query):
            subnet = ipaddress.IPv4Network((network, prefix))
            stream.write(f"{subnet}\n")


def write_stats(path, stats, files, workers, elapsed):
    lines = [
        f"IP Normalizer {VERSION}",
        f"Generated: {datetime.now(timezone.utc).isoformat()}",
        f"Elapsed seconds: {elapsed:.2f}",
        f"Workers: {workers}",
        "",
        f"Files found: {len(files)}",
        f"Files processed: {stats['files_processed']}",
        f"Chunks processed: {stats['chunks_processed']}",
        f"File errors: {stats['file_errors']}",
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
    path.write_text("\n".join(lines) + "\n", encoding="utf-8")


# ---------------------------------------------------------------------------
# MAIN
# ---------------------------------------------------------------------------

def main():
    parser = argparse.ArgumentParser(description=f"IP Normalizer {VERSION}")
    parser.add_argument("directory", nargs="?", default=".", help="Input directory")
    parser.add_argument("-o", "--output", default="./output", help="Output directory")
    parser.add_argument(
        "-w", "--workers", type=int,
        default=min(4, os.cpu_count() or 1),
        help="Number of worker processes (default: up to 4)"
    )
    parser.add_argument(
        "--batch-size", type=int, default=DEFAULT_BATCH_SIZE,
        help=f"SQLite insert batch size (default: {DEFAULT_BATCH_SIZE})"
    )
    parser.add_argument(
        "--chunk-lines", type=int, default=DEFAULT_CHUNK_LINES,
        help=f"TXT lines per worker task (default: {DEFAULT_CHUNK_LINES})"
    )
    parser.add_argument(
        "--cache-size-mb", type=int, default=DEFAULT_CACHE_SIZE_KB // 1024,
        help="SQLite page cache size in MiB (default: 64)"
    )
    args = parser.parse_args()

    if args.workers < 1:
        parser.error("--workers must be at least 1")
    if args.batch_size < 1 or args.chunk_lines < 1 or args.cache_size_mb < 1:
        parser.error("--batch-size, --chunk-lines and --cache-size-mb must be positive")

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

    workers = min(args.workers, max(1, len(files)))
    stats = Counter()
    names = {
        "ipv4": "ipv4.txt",
        "cidr": "ipv4-cidr.txt",
        "public_ipv4": "ipv4-public.txt",
        "public_cidr": "ipv4-public-cidr.txt",
        "stats": "stats.txt",
    }

    print(f"IP Normalizer {VERSION}")
    print(f"[*] Source: {source}")
    print(f"[*] Output: {output}")
    print(f"[*] Files found: {len(files)}")
    print(f"[*] Workers: {workers}")
    print(f"[*] TXT chunk size: {args.chunk_lines} lines")
    print(f"[*] SQLite batch size: {args.batch_size}")
    print(f"[*] RAM use is bounded by worker/queue batch sizes, except JSON files.")

    started = time.monotonic()

    with tempfile.TemporaryDirectory(prefix=".ip-normalizer-", dir=output) as tmp:
        db_path = Path(tmp) / "database.sqlite3"
        db = sqlite3.connect(db_path)

        try:
            init_database(db, args.cache_size_mb * 1024)

            if files:
                # Small bounded queues prevent workers/dispatcher from accumulating
                # an unbounded amount of input or output in memory.
                ctx = mp.get_context("spawn")
                task_queue = ctx.Queue(maxsize=max(2, workers * 2))
                result_queue = ctx.Queue(maxsize=max(2, workers * 2))

                processes = [
                    ctx.Process(
                        target=worker_main,
                        args=(task_queue, result_queue, args.batch_size),
                        name=f"ip-normalizer-{index + 1}",
                    )
                    for index in range(workers)
                ]

                for process in processes:
                    process.start()

                dispatcher = threading.Thread(
                    target=dispatch_files,
                    args=(files, task_queue, workers, args.chunk_lines),
                    name="ip-normalizer-dispatcher",
                    daemon=True,
                )
                dispatcher.start()

                worker_done = 0
                last_report = time.monotonic()
                batches_since_commit = 0

                while worker_done < workers:
                    try:
                        message = result_queue.get(timeout=1.0)
                    except queue.Empty:
                        dead = [
                            process for process in processes
                            if process.exitcode not in (None, 0)
                        ]
                        if dead:
                            raise RuntimeError(
                                "Worker process exited unexpectedly: "
                                + ", ".join(
                                    f"{p.name} (exit={p.exitcode})" for p in dead
                                )
                            )
                        continue

                    kind = message[0]

                    if kind == "batch":
                        _, batch_kind, batch = message
                        insert_batch(db, batch_kind, batch, stats)
                        batches_since_commit += 1
                        if batches_since_commit >= 20:
                            db.commit()
                            batches_since_commit = 0

                    elif kind == "task_stats":
                        stats.update(message[1])

                    elif kind == "file_done":
                        stats["files_processed"] += 1

                    elif kind == "task_done":
                        stats["chunks_processed"] += 1

                    elif kind == "error":
                        _, filename, error = message
                        print(f"[ERROR] {filename}: {error}", file=sys.stderr)

                    elif kind == "worker_done":
                        worker_done += 1

                    elif kind == "dispatch_error":
                        _, filename, error, _ = message
                        stats["file_errors"] += 1
                        print(f"[ERROR] {filename}: {error}", file=sys.stderr)

                    now = time.monotonic()
                    if now - last_report >= 5:
                        print(
                            f"[*] Files: {stats['files_processed']}/{len(files)} | "
                            f"Chunks: {stats['chunks_processed']:,} | "
                            f"IPv4 unique: {stats['ipv4_unique']:,} | "
                            f"CIDR unique: {stats['cidr_unique']:,}",
                            flush=True,
                        )
                        last_report = now

                dispatcher.join()
                for process in processes:
                    process.join()
                    if process.exitcode != 0:
                        raise RuntimeError(
                            f"{process.name} exited with code {process.exitcode}"
                        )

                task_queue.close()
                result_queue.close()

            db.commit()

            stats["public_ipv4"] = db.execute(
                "SELECT COUNT(*) FROM ipv4 WHERE is_global = 1"
            ).fetchone()[0]
            stats["public_cidr"] = db.execute(
                "SELECT COUNT(*) FROM cidr WHERE is_global = 1"
            ).fetchone()[0]

            elapsed = time.monotonic() - started
            temp_files = {
                key: output / (filename + ".tmp")
                for key, filename in names.items()
            }

            write_ipv4(db, temp_files["ipv4"])
            write_cidr(db, temp_files["cidr"])
            write_ipv4(db, temp_files["public_ipv4"], public_only=True)
            write_cidr(db, temp_files["public_cidr"], public_only=True)
            write_stats(temp_files["stats"], stats, files, workers, elapsed)

            for key, filename in names.items():
                temp_files[key].replace(output / filename)

        finally:
            db.close()

    elapsed = time.monotonic() - started
    print("\n========== RESULT ==========")
    print(f"Files found:       {len(files)}")
    print(f"Files processed:   {stats['files_processed']}")
    print(f"Chunks processed:  {stats['chunks_processed']}")
    print(f"File errors:       {stats['file_errors']}")
    print(f"IPv4 found:        {stats['ipv4_found']}")
    print(f"IPv4 unique:       {stats['ipv4_unique']}")
    print(f"IPv4 duplicates:   {stats['ipv4_duplicates']}")
    print(f"CIDR found:        {stats['cidr_found']}")
    print(f"CIDR unique:       {stats['cidr_unique']}")
    print(f"CIDR duplicates:   {stats['cidr_duplicates']}")
    print(f"Public IPv4:       {stats['public_ipv4']}")
    print(f"Public CIDR:       {stats['public_cidr']}")
    print(f"Invalid:           {stats['invalid']}")
    print(f"Elapsed:           {elapsed:.2f} seconds")
    print(f"Output:            {output}")
    print("============================")


if __name__ == "__main__":
    mp.freeze_support()
    main()
