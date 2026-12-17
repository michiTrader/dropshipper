#!/usr/bin/env python3
"""Verify a Motor backup without touching a running Motor or printing data."""
import argparse
import pathlib
import shutil
import sqlite3
import stat
import tempfile
import zipfile

DATABASES = {"dropshipper.db", "whatsapp_web.db"}


def verify(path, max_bytes):
    with zipfile.ZipFile(path) as archive, tempfile.TemporaryDirectory() as tmp:
        names = set()
        total = 0
        for info in archive.infolist():
            name = info.filename
            parts = name.split("/")
            if (
                name in names
                or not all(part and part not in (".", "..") for part in parts)
                or "\\" in name
                or ":" in name
                or info.is_dir()
                or stat.S_ISLNK(info.external_attr >> 16)
                or (name not in DATABASES and not name.startswith("media/"))
            ):
                raise ValueError("unexpected, duplicate or unsafe backup entry")
            names.add(name)
            total += info.file_size
            if total > max_bytes:
                raise ValueError("backup exceeds configured uncompressed size limit")
        if "dropshipper.db" not in names:
            raise ValueError("missing dropshipper.db")
        if archive.testzip() is not None:
            raise ValueError("ZIP CRC check failed")
        for name in sorted(names & DATABASES):
            database = pathlib.Path(tmp) / name
            with archive.open(name) as src, database.open("xb") as dst:
                shutil.copyfileobj(src, dst)
            # Serialized VACUUM snapshots are standalone. Do not create a WAL
            # or SQLite journal while validating them.
            with sqlite3.connect(database.as_uri() + "?mode=ro&immutable=1", uri=True) as conn:
                if conn.execute("PRAGMA quick_check").fetchall() != [("ok",)]:
                    raise ValueError("SQLite quick_check failed")
        return len(names)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("backup", type=pathlib.Path)
    parser.add_argument("--max-gib", type=int, default=10)
    args = parser.parse_args()
    if args.max_gib <= 0:
        parser.error("--max-gib must be positive")
    try:
        count = verify(args.backup, args.max_gib * 1024**3)
    except (OSError, ValueError, sqlite3.Error, zipfile.BadZipFile, RuntimeError):
        parser.exit(1, "Backup verification failed. No production files were changed.\n")
    print(f"OK: {count} entries; ZIP and SQLite snapshots verified. App restore still required.")


if __name__ == "__main__":
    main()
