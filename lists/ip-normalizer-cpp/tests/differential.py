#!/usr/bin/env python3
"""Compare C++ output against the Python 3.0 reference implementation."""

import argparse
import pathlib
import sqlite3
import subprocess
import tempfile

OUTPUTS = (
    "ipv4.txt",
    "ipv4-cidr.txt",
    "ipv4-public.txt",
    "ipv4-public-cidr.txt",
)


def parse_stats(path: pathlib.Path) -> dict[str, str]:
    values = {}
    for line in path.read_text(encoding="utf-8").splitlines():
        if ":" not in line:
            continue
        key, value = line.split(":", 1)
        key = key.strip()
        if key in {"Generated", "Elapsed seconds", "Workers"}:
            continue
        values[key] = value.strip()
    return values


def compare_output(name, py_output, cpp_output):
    expected = (py_output / name).read_text(encoding="utf-8").splitlines()
    actual = (cpp_output / name).read_text(encoding="utf-8").splitlines()

    if expected == actual:
        print(f"MATCH: {name}")
        return True

    expected_set = set(expected)
    actual_set = set(actual)

    missing = sorted(expected_set - actual_set)
    extra = sorted(actual_set - expected_set)

    print(f"\nMISMATCH: {name}")
    print(f"Python lines: {len(expected)}")
    print(f"C++ lines:    {len(actual)}")
    print(f"Missing in C++ ({len(missing)}):")
    for value in missing[:30]:
        print(f"  - {value}")
    print(f"Extra in C++ ({len(extra)}):")
    for value in extra[:30]:
        print(f"  + {value}")

    return False


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--cpp", required=True)
    parser.add_argument("--python-reference", required=True)
    args = parser.parse_args()

    root = pathlib.Path(tempfile.mkdtemp(prefix="ip-normalizer-diff-"))
    source = root / "input"
    cpp_output = root / "cpp-output"
    py_output = root / "python-output"

    source.mkdir()
    cpp_output.mkdir()
    py_output.mkdir()

    (source / "addresses.txt").write_text(
        "\n".join((
            "8.8.8.8", "10.0.0.1", "192.0.0.9/31", "192.0.0.8/30",
            "1.2.3.4/999", "999.1.1.1", "001.002.003.004",
            "2001:db8::1", "a8.8.8.8", "8.8.8.8a",
            "255.255.255.255", "100.64.0.1", "192.0.0.170",
        )) + "\n",
        encoding="utf-8",
    )

    (source / "empty.txt").write_text("", encoding="utf-8")

    (source / "nested.json").write_text(
        r'''{
          "values": ["9.9.9.9", {"leaf": "1.1.1.1"}],
          "overwritten_string": "4.4.4.4",
          "overwritten_string": "not an address",
          "overwritten_object": {"old": "3.3.3.3"},
          "overwritten_object": {"new": "7.7.7.7"},
          "escaped": "\u0038.\u0038.\u0034.\u0034"
        }''',
        encoding="utf-8",
    )

    common = ["--workers", "2", "--chunk-lines", "7", "--batch-size", "13"]

    print(f"Test directory: {root}")

    subprocess.run(
        ["python3", args.python_reference, str(source), "-o", str(py_output), *common],
        check=True,
    )
    subprocess.run(
        [args.cpp, str(source), "-o", str(cpp_output), *common],
        check=True,
    )

    success = True

    for name in OUTPUTS:
        if not compare_output(name, py_output, cpp_output):
            success = False

    py_stats = parse_stats(py_output / "stats.txt")
    cpp_stats = parse_stats(cpp_output / "stats.txt")

    if py_stats != cpp_stats:
        print("\nMISMATCH: stats counters")
        for key in sorted(set(py_stats) | set(cpp_stats)):
            if py_stats.get(key) != cpp_stats.get(key):
                print(f"  {key}: Python={py_stats.get(key)!r}, C++={cpp_stats.get(key)!r}")
        success = False
    else:
        print("MATCH: stats counters")

    db = sqlite3.connect(cpp_output / "normalized.sqlite3")
    try:
        ipv4_count = db.execute("SELECT COUNT(*) FROM ipv4").fetchone()[0]
        cidr_count = db.execute("SELECT COUNT(*) FROM cidr").fetchone()[0]

        if ipv4_count != len((cpp_output / "ipv4.txt").read_text().splitlines()):
            print("MISMATCH: IPv4 SQLite row count")
            success = False

        if cidr_count != len((cpp_output / "ipv4-cidr.txt").read_text().splitlines()):
            print("MISMATCH: CIDR SQLite row count")
            success = False
    finally:
        db.close()

    print(f"\nArtifacts preserved in: {root}")

    if not success:
        return 1

    print("Differential tests passed")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
