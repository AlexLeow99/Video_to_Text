// Benchmark server: Go (stdlib net/http + modernc sqlite).
// Endpoints: GET / (render 20 rows), GET /api/status/bench, POST /api/danmaku/bench.
package main

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"log"
	"net/http"

	_ "modernc.org/sqlite"
)

type Upload struct{ Filename, Title, Username, Date string }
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

var page = template.Must(template.New("index").Parse(`<!DOCTYPE html><html><head><meta charset="utf-8"><title>SummaVox Bench</title></head><body><h1>SummaVox Bench</h1><div class="video-grid">{{range .}}<a class="video-card" href="/player/{{.Filename}}"><div class="card-title">{{.Title}}</div><div class="card-meta"><span>{{.Username}}</span><span>{{.Date}}</span></div></a>{{end}}</div></body></html>`))

func initDB(path string) *sql.DB {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		log.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL`); err != nil {
		log.Fatal(err)
	}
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
	return db
}

func main() {
	port := flag.Int("port", 5101, "listen port")
	dbFile := flag.String("db", "benchmarks/run/bench_go.db", "sqlite file")
	flag.Parse()
	db := initDB(*dbFile)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		rows, _ := db.Query(`SELECT COALESCE(filename,''),COALESCE(title,''),COALESCE(username,''),COALESCE(date,'') FROM uploads ORDER BY id DESC LIMIT 20`)
		defer rows.Close()
		var list []Upload
		for rows.Next() {
			var u Upload
			_ = rows.Scan(&u.Filename, &u.Title, &u.Username, &u.Date)
			list = append(list, u)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = page.Execute(w, list)
	})
	mux.HandleFunc("GET /api/status/bench", func(w http.ResponseWriter, r *http.Request) {
		var s Status
		_ = db.QueryRow(`SELECT COALESCE(status,''),COALESCE(progress,0),COALESCE(stage,''),COALESCE(error,'') FROM uploads WHERE filename='bench'`).
			Scan(&s.Status, &s.Progress, &s.Stage, &s.Error)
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
		res, _ := db.Exec(`INSERT INTO danmaku (filename,username,content,color,time,created_at) VALUES (?,?,?,?,?,?)`,
			"bench", "benchor", body.Content, body.Color, body.Time, "2026-01-01 10:00")
		id, _ := res.LastInsertId()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "content": body.Content})
	})
	log.Printf("go bench listening on :%d", *port)
	log.Fatal(http.ListenAndServe(fmt.Sprintf("127.0.0.1:%d", *port), mux))
}
