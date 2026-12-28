// Benchmark server: Go, tuned variant - WAL + connection pool + prepared
// statements + manual string building (fair comparison with JS servers).
package main

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

type Status struct {
	Status   string `json:"status"`
	Progress int    `json:"progress"`
	Stage    string `json:"stage"`
	Error    string `json:"error"`
}

const schema = `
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
  time REAL NOT NULL, created_at TEXT NOT NULL);`

func main() {
	port := flag.Int("port", 5111, "listen port")
	dbFile := flag.String("db", "benchmarks/run/bench_go_tuned.db", "sqlite file")
	flag.Parse()

	dsn := "file:" + *dbFile + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		log.Fatal(err)
	}
	db.SetMaxOpenConns(16)
	if _, err := db.Exec(schema); err != nil {
		log.Fatal(err)
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM uploads`).Scan(&n)
	if n == 0 {
		for i := 1; i <= 50; i++ {
			fn := fmt.Sprintf("video-%d", i)
			if i == 1 {
				fn = "bench"
			}
			_, _ = db.Exec(`INSERT INTO uploads (filename,title,username,date,summarize) VALUES (?,?,?,?,?)`,
				fn, fmt.Sprintf("Benchmark Video #%d", i), fmt.Sprintf("user%d", i), "2026-01-01 10:00",
				"Summary text for benchmark video.")
		}
		for i := 1; i <= 300; i++ {
			_, _ = db.Exec(`INSERT INTO danmaku (filename,username,content,color,time,created_at) VALUES (?,?,?,?,?,?)`,
				"bench", "seeder", "seed danmaku", "#ffffff", float64(i%60), "2026-01-01 10:00")
		}
	}

	listStmt, _ := db.Prepare(`SELECT COALESCE(filename,''),COALESCE(title,''),COALESCE(username,''),COALESCE(date,'') FROM uploads ORDER BY id DESC LIMIT 20`)
	statusStmt, _ := db.Prepare(`SELECT COALESCE(status,''),COALESCE(progress,0),COALESCE(stage,''),COALESCE(error,'') FROM uploads WHERE filename='bench'`)
	insertStmt, _ := db.Prepare(`INSERT INTO danmaku (filename,username,content,color,time,created_at) VALUES (?,?,?,?,?,?)`)

	const pageHead = `<!DOCTYPE html><html><head><meta charset="utf-8"><title>SummaVox Bench</title></head><body><h1>SummaVox Bench</h1><div class="video-grid">`
	const pageTail = `</div></body></html>`
	bufPool := sync.Pool{New: func() any { return &strings.Builder{} }}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		rows, err := listStmt.Query()
		if err != nil {
			http.Error(w, "db error", 500)
			return
		}
		builder := bufPool.Get().(*strings.Builder)
		builder.Reset()
		builder.WriteString(pageHead)
		for rows.Next() {
			var f, t, u, d string
			_ = rows.Scan(&f, &t, &u, &d)
			builder.WriteString(`<a class="video-card" href="/player/`)
			builder.WriteString(f)
			builder.WriteString(`"><div class="card-title">`)
			builder.WriteString(t)
			builder.WriteString(`</div><div class="card-meta"><span>`)
			builder.WriteString(u)
			builder.WriteString(`</span><span>`)
			builder.WriteString(d)
			builder.WriteString(`</span></div></a>`)
		}
		rows.Close()
		builder.WriteString(pageTail)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(builder.String()))
		bufPool.Put(builder)
	})
	mux.HandleFunc("GET /api/status/bench", func(w http.ResponseWriter, r *http.Request) {
		var s Status
		_ = statusStmt.QueryRow().Scan(&s.Status, &s.Progress, &s.Stage, &s.Error)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(s)
	})
	mux.HandleFunc("POST /api/danmaku/bench", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Content string  `json:"content"`
			Color   string  `json:"color"`
			Time    float64 `json:"time"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		res, _ := insertStmt.Exec("bench", "benchor", body.Content, body.Color, body.Time, "2026-01-01 10:00")
		id, _ := res.LastInsertId()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "content": body.Content})
	})
	log.Printf("go-tuned bench listening on :%d", *port)
	log.Fatal(http.ListenAndServe(fmt.Sprintf("127.0.0.1:%d", *port), mux))
}
