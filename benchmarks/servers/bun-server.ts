// Benchmark server: Bun (Bun.serve + bun:sqlite).
import { Database } from "bun:sqlite";

const PORT = Number(process.env.PORT || 5102);
const db = new Database(process.env.DB_FILE || "benchmarks/run/bench_bun.db");
db.exec(`PRAGMA journal_mode=WAL;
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
  time REAL NOT NULL, created_at TEXT NOT NULL);`);

const count = (db.query("SELECT COUNT(*) AS n FROM uploads").get() as { n: number }).n;
if (count === 0) {
  const insU = db.prepare("INSERT INTO uploads (filename,title,username,date,summarize) VALUES (?,?,?,?,?)");
  const insD = db.prepare("INSERT INTO danmaku (filename,username,content,color,time,created_at) VALUES (?,?,?,?,?,?)");
  db.transaction(() => {
    for (let i = 1; i <= 50; i++) {
      insU.run(i === 1 ? "bench" : `video-${i}`, `Benchmark Video #${i}`, `user${i}`, "2026-01-01 10:00", "Summary text for benchmark video.");
    }
    for (let i = 1; i <= 300; i++) insD.run("bench", "seeder", "seed danmaku", "#ffffff", i % 60, "2026-01-01 10:00");
  })();
}

const listQuery = db.query("SELECT COALESCE(filename,'') AS f, COALESCE(title,'') AS t, COALESCE(username,'') AS u, COALESCE(date,'') AS d FROM uploads ORDER BY id DESC LIMIT 20");
const statusQuery = db.query("SELECT COALESCE(status,'') AS status, COALESCE(progress,0) AS progress, COALESCE(stage,'') AS stage, COALESCE(error,'') AS error FROM uploads WHERE filename='bench'");
const insertDanmaku = db.prepare("INSERT INTO danmaku (filename,username,content,color,time,created_at) VALUES (?,?,?,?,?,?)");

Bun.serve({
  port: PORT,
  hostname: "127.0.0.1",
  fetch(req) {
    const url = new URL(req.url);
    if (req.method === "GET" && url.pathname === "/") {
      const rows = listQuery.all() as { f: string; t: string; u: string; d: string }[];
      let cards = "";
      for (const r of rows) {
        cards += `<a class="video-card" href="/player/${r.f}"><div class="card-title">${r.t}</div><div class="card-meta"><span>${r.u}</span><span>${r.d}</span></div></a>`;
      }
      const html = `<!DOCTYPE html><html><head><meta charset="utf-8"><title>SummaVox Bench</title></head><body><h1>SummaVox Bench</h1><div class="video-grid">${cards}</div></body></html>`;
      return new Response(html, { headers: { "content-type": "text/html; charset=utf-8" } });
    }
    if (req.method === "GET" && url.pathname === "/api/status/bench") {
      return Response.json(statusQuery.get());
    }
    if (req.method === "POST" && url.pathname === "/api/danmaku/bench") {
      return (async () => {
        const b = (await req.json()) as { content?: string; color?: string; time?: number };
        const info = insertDanmaku.run("bench", "benchor", b.content || "", b.color || "#ffffff", b.time || 0, "2026-01-01 10:00");
        return Response.json({ id: Number(info.lastInsertRowid), content: b.content || "" });
      })();
    }
    return new Response("not found", { status: 404 });
  },
});
console.log(`bun bench listening on :${PORT}`);
