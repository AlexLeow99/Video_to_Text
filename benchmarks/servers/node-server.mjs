// Benchmark server: Node.js (node:http + built-in node:sqlite, zero deps).
import http from "node:http";
import { DatabaseSync } from "node:sqlite";

const PORT = Number(process.env.PORT || 5103);
const db = new DatabaseSync(process.env.DB_FILE || "benchmarks/run/bench_node.db");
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

const count = db.prepare("SELECT COUNT(*) AS n FROM uploads").get().n;
if (Number(count) === 0) {
  const insU = db.prepare("INSERT INTO uploads (filename,title,username,date,summarize) VALUES (?,?,?,?,?)");
  const insD = db.prepare("INSERT INTO danmaku (filename,username,content,color,time,created_at) VALUES (?,?,?,?,?,?)");
  db.exec("BEGIN");
  for (let i = 1; i <= 50; i++) {
    insU.run(i === 1 ? "bench" : `video-${i}`, `Benchmark Video #${i}`, `user${i}`, "2026-01-01 10:00", "Summary text for benchmark video.");
  }
  for (let i = 1; i <= 300; i++) insD.run("bench", "seeder", "seed danmaku", "#ffffff", i % 60, "2026-01-01 10:00");
  db.exec("COMMIT");
}

const listStmt = db.prepare("SELECT COALESCE(filename,'') AS f, COALESCE(title,'') AS t, COALESCE(username,'') AS u, COALESCE(date,'') AS d FROM uploads ORDER BY id DESC LIMIT 20");
const statusStmt = db.prepare("SELECT COALESCE(status,'') AS status, COALESCE(progress,0) AS progress, COALESCE(stage,'') AS stage, COALESCE(error,'') AS error FROM uploads WHERE filename='bench'");
const insertStmt = db.prepare("INSERT INTO danmaku (filename,username,content,color,time,created_at) VALUES (?,?,?,?,?,?)");

const server = http.createServer(async (req, res) => {
  if (req.method === "GET" && req.url === "/") {
    const rows = listStmt.all();
    let cards = "";
    for (const r of rows) {
      cards += `<a class="video-card" href="/player/${r.f}"><div class="card-title">${r.t}</div><div class="card-meta"><span>${r.u}</span><span>${r.d}</span></div></a>`;
    }
    const html = `<!DOCTYPE html><html><head><meta charset="utf-8"><title>SummaVox Bench</title></head><body><h1>SummaVox Bench</h1><div class="video-grid">${cards}</div></body></html>`;
    res.writeHead(200, { "content-type": "text/html; charset=utf-8" });
    res.end(html);
    return;
  }
  if (req.method === "GET" && req.url === "/api/status/bench") {
    res.writeHead(200, { "content-type": "application/json" });
    res.end(JSON.stringify(statusStmt.get()));
    return;
  }
  if (req.method === "POST" && req.url === "/api/danmaku/bench") {
    let body = "";
    for await (const chunk of req) body += chunk;
    const b = JSON.parse(body || "{}");
    const info = insertStmt.run("bench", "benchor", b.content || "", b.color || "#ffffff", b.time || 0, "2026-01-01 10:00");
    res.writeHead(200, { "content-type": "application/json" });
    res.end(JSON.stringify({ id: Number(info.lastInsertRowid), content: b.content || "" }));
    return;
  }
  res.writeHead(404);
  res.end("not found");
});

server.listen(PORT, "127.0.0.1", () => console.log(`node bench listening on :${PORT}`));
