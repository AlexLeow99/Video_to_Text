"""SQLite access layer.

Creates the new, properly typed schema and migrates the legacy g4f-era
`database` file (python-repr rows read with ast.literal_eval) on first run.
"""

import ast
import os
import sqlite3
from datetime import datetime

PROJECT_DIR = os.path.dirname(os.path.abspath(__file__))
DB_PATH = os.environ.get("DB_PATH", os.path.join(PROJECT_DIR, "database.db"))
LEGACY_DB_PATH = os.path.join(PROJECT_DIR, "database")

SCHEMA = """
CREATE TABLE IF NOT EXISTS meta (
    key TEXT PRIMARY KEY,
    value TEXT
);

CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT UNIQUE NOT NULL,
    email TEXT,
    password_hash TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS uploads (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    filename TEXT UNIQUE NOT NULL,
    title TEXT NOT NULL,
    username TEXT,
    date TEXT,
    model TEXT,
    language TEXT,
    duration REAL,
    summarize TEXT,
    summary_lang TEXT,
    source TEXT DEFAULT 'upload',
    source_url TEXT,
    status TEXT DEFAULT 'ready',
    progress INTEGER DEFAULT 100,
    stage TEXT DEFAULT 'done',
    error TEXT
);

CREATE TABLE IF NOT EXISTS comments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    filename TEXT NOT NULL,
    username TEXT NOT NULL,
    content TEXT,
    image TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS danmaku (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    filename TEXT NOT NULL,
    username TEXT NOT NULL,
    content TEXT NOT NULL,
    color TEXT NOT NULL DEFAULT '#ffffff',
    time REAL NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_comments_filename ON comments(filename);
CREATE INDEX IF NOT EXISTS idx_danmaku_filename ON danmaku(filename);
"""


def connect():
    conn = sqlite3.connect(DB_PATH)
    conn.row_factory = sqlite3.Row
    conn.execute("PRAGMA journal_mode=WAL")
    return conn


def init_db():
    conn = connect()
    try:
        conn.executescript(SCHEMA)
        _ensure_columns(conn)
        _migrate_legacy(conn)
        conn.commit()
    finally:
        conn.close()


def _ensure_columns(conn):
    """Add columns introduced after the first release (idempotent)."""
    existing = {row["name"] for row in conn.execute("PRAGMA table_info(uploads)")}
    wanted = {
        "status": "TEXT DEFAULT 'ready'",
        "progress": "INTEGER DEFAULT 100",
        "stage": "TEXT DEFAULT 'done'",
        "error": "TEXT",
    }
    for name, ddl in wanted.items():
        if name not in existing:
            conn.execute("ALTER TABLE uploads ADD COLUMN %s %s" % (name, ddl))


def _migrate_legacy(conn):
    """Copy rows from the old eval()-based `database` file, once."""
    if not os.path.isfile(LEGACY_DB_PATH):
        return
    done = conn.execute(
        "SELECT value FROM meta WHERE key = 'legacy_migrated'"
    ).fetchone()
    if done:
        return
    try:
        from werkzeug.security import generate_password_hash

        old = sqlite3.connect(LEGACY_DB_PATH)
        tables = {
            row[0]
            for row in old.execute("SELECT name FROM sqlite_master WHERE type='table'")
        }
        if "uploads" in tables:
            for (info,) in old.execute("SELECT info FROM uploads"):
                try:
                    record = ast.literal_eval(info)
                except (ValueError, SyntaxError):
                    continue
                if not isinstance(record, dict) or not record.get("filename"):
                    continue
                try:
                    conn.execute(
                        "INSERT OR IGNORE INTO uploads "
                        "(filename, title, username, date, model, language, duration, "
                        " summarize, summary_lang, source, source_url) "
                        "VALUES (?,?,?,?,?,?,?,?,?,?,?)",
                        (
                            record.get("filename"),
                            record.get("title") or record.get("filename"),
                            record.get("username"),
                            record.get("date"),
                            record.get("model"),
                            record.get("language"),
                            record.get("duration"),
                            record.get("summarize"),
                            record.get("summaryLang") or record.get("summary_language"),
                            "youtube" if record.get("web") else "upload",
                            record.get("web"),
                        ),
                    )
                except sqlite3.Error:
                    continue
        if "users" in tables:
            for (info,) in old.execute("SELECT info FROM users"):
                try:
                    record = ast.literal_eval(info)
                except (ValueError, SyntaxError):
                    continue
                if not isinstance(record, dict):
                    continue
                username = str(record.get("username") or "").strip()
                password = record.get("password")
                if not username or not isinstance(password, str) or not password:
                    continue
                try:
                    conn.execute(
                        "INSERT OR IGNORE INTO users "
                        "(username, email, password_hash, created_at) VALUES (?,?,?,?)",
                        (
                            username,
                            record.get("email"),
                            generate_password_hash(password),
                            datetime.now().strftime("%Y-%m-%d %H:%M"),
                        ),
                    )
                except sqlite3.Error:
                    continue
        old.close()
    except sqlite3.Error:
        pass
    conn.execute(
        "INSERT OR REPLACE INTO meta (key, value) VALUES ('legacy_migrated', ?)",
        (datetime.now().isoformat(),),
    )


def query(sql, params=()):
    """Run a SELECT and return all rows as dicts."""
    conn = connect()
    try:
        return [dict(row) for row in conn.execute(sql, params).fetchall()]
    finally:
        conn.close()


def query_one(sql, params=()):
    rows = query(sql, params)
    return rows[0] if rows else None


def execute(sql, params=()):
    """Run an INSERT/UPDATE/DELETE and return lastrowid."""
    conn = connect()
    try:
        cursor = conn.execute(sql, params)
        conn.commit()
        return cursor.lastrowid
    finally:
        conn.close()
