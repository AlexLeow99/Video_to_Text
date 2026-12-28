"""Benchmark server: Python + Flask (sqlite3 stdlib, per-request connections)."""
import os
import sqlite3

from flask import Flask, jsonify, render_template_string, request

PORT = int(os.environ.get("PORT", "5104"))
DB_FILE = os.environ.get("DB_FILE", "benchmarks/run/bench_py.db")

SCHEMA = """
CREATE TABLE IF NOT EXISTS uploads (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  filename TEXT UNIQUE NOT NULL, title TEXT NOT NULL,
  username TEXT, date TEXT, model TEXT, language TEXT,
  duration REAL, summarize TEXT, summary_lang TEXT,
  source TEXT DEFAULT 'upload', source_url TEXT,
  status TEXT DEFAULT 'ready', progress INTEGER DEFAULT 100,
  stage TEXT DEFAULT 'done', error TEXT);
CREATE TABLE IF NOT EXISTS danmaku (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  filename TEXT NOT NULL, username TEXT NOT NULL,
  content TEXT NOT NULL, color TEXT NOT NULL DEFAULT '#ffffff',
  time REAL NOT NULL, created_at TEXT NOT NULL);"""

PAGE = (
    '<!DOCTYPE html><html><head><meta charset="utf-8"><title>SummaVox Bench</title></head><body>'
    '<h1>SummaVox Bench</h1><div class="video-grid">'
    '{% for r in rows %}<a class="video-card" href="/player/{{ r[0] }}"><div class="card-title">'
    '{{ r[1] }}</div><div class="card-meta"><span>{{ r[2] }}</span><span>{{ r[3] }}</span></div></a>{% endfor %}'
    '</div></body></html>'
)


def connect():
    conn = sqlite3.connect(DB_FILE, timeout=10)
    return conn


def init_db():
    conn = connect()
    conn.execute("PRAGMA journal_mode=WAL")
    conn.executescript(SCHEMA)
    count = conn.execute("SELECT COUNT(*) FROM uploads").fetchone()[0]
    if count == 0:
        for i in range(1, 51):
            conn.execute(
                "INSERT INTO uploads (filename,title,username,date,summarize) VALUES (?,?,?,?,?)",
                ("bench" if i == 1 else f"video-{i}", f"Benchmark Video #{i}", f"user{i}",
                 "2026-01-01 10:00", "Summary text for benchmark video."))
        for i in range(1, 301):
            conn.execute(
                "INSERT INTO danmaku (filename,username,content,color,time,created_at) VALUES (?,?,?,?,?,?)",
                ("bench", "seeder", "seed danmaku", "#ffffff", i % 60, "2026-01-01 10:00"))
    conn.commit()
    conn.close()


init_db()
app = Flask(__name__)


@app.get("/")
def index():
    conn = connect()
    rows = conn.execute(
        "SELECT COALESCE(filename,''),COALESCE(title,''),COALESCE(username,''),COALESCE(date,'') "
        "FROM uploads ORDER BY id DESC LIMIT 20").fetchall()
    conn.close()
    return render_template_string(PAGE, rows=rows)


@app.get("/api/status/bench")
def status():
    conn = connect()
    row = conn.execute(
        "SELECT COALESCE(status,''),COALESCE(progress,0),COALESCE(stage,''),COALESCE(error,'') "
        "FROM uploads WHERE filename='bench'").fetchone()
    conn.close()
    return jsonify(status=row[0], progress=row[1], stage=row[2], error=row[3])


@app.post("/api/danmaku/bench")
def danmaku():
    body = request.get_json(silent=True) or {}
    conn = connect()
    cur = conn.execute(
        "INSERT INTO danmaku (filename,username,content,color,time,created_at) VALUES (?,?,?,?,?,?)",
        ("bench", "benchor", body.get("content", ""), body.get("color", "#ffffff"),
         body.get("time", 0), "2026-01-01 10:00"))
    conn.commit()
    new_id = cur.lastrowid
    conn.close()
    return jsonify(id=new_id, content=body.get("content", ""))


if __name__ == "__main__":
    app.run(host="127.0.0.1", port=PORT, threaded=True)
