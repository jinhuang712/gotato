"""A key-value store over the database, tried again when it is busy."""
import json
import sqlite3

from shop import settings


def _connect():
    return sqlite3.connect(settings.DB_URL.removeprefix("sqlite:///"))


def get(table, key):
    for _ in range(settings.DB_RETRIES):
        try:
            with _connect() as conn:
                row = conn.execute("SELECT value FROM kv WHERE tbl = ? AND key = ?", (table, key)).fetchone()
                return json.loads(row[0]) if row else None
        except sqlite3.OperationalError:
            continue
    raise RuntimeError("database busy")


def put(table, key, value):
    with _connect() as conn:
        conn.execute("INSERT OR REPLACE INTO kv VALUES (?, ?, ?)", (table, key, json.dumps(value)))
