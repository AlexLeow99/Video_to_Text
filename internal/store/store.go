// Package store is the SQLite data layer: schema, migrations and all
// query helpers for uploads, users, comments and danmaku.
package store

import (
	"database/sql"
	"errors"
	"fmt"

	_ "modernc.org/sqlite"

	"summavox/internal/tags"
)

// Upload mirrors one row of the `uploads` table (a processed video).
type Upload struct {
	ID          int64
	Filename    string
	Title       string
	Username    string
	Date        string
	Model       string
	Language    string
	Duration    float64
	Summarize   string
	SummaryLang string
	Source      string
	SourceURL   string
	Status      string
	Progress    int
	Stage       string
	Error       string
	Views       int
	Published   bool
	Tags        []string
}

// User mirrors one row of the `users` table.
type User struct {
	ID          int64
	Username    string
	Email       string
	Password    string
	CreatedAt   string
	DisplayName string
	Bio         string
}

// Comment mirrors one row of the `comments` table.
type Comment struct {
	ID        int64  `json:"id"`
	Filename  string `json:"filename"`
	Username  string `json:"username"`
	Content   string `json:"content"`
	Image     string `json:"image"`
	CreatedAt string `json:"created_at"`
}

// Danmaku mirrors one row of the `danmaku` table.
type Danmaku struct {
	ID        int64   `json:"id"`
	Filename  string  `json:"filename"`
	Username  string  `json:"username"`
	Content   string  `json:"content"`
	Color     string  `json:"color"`
	Mode      string  `json:"mode"` // scroll / top / bottom
	Size      string  `json:"size"` // s / m / l
	Time      float64 `json:"time"`
	CreatedAt string  `json:"created_at"`
	Kind      string  `json:"kind"` // normal / advanced / bas
	Effect    string  `json:"-"`    // canonical JSON for kind=advanced
	Bas       string  `json:"-"`    // raw BAS text script for kind=bas
}

var db *sql.DB

var schemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT)`,
	`CREATE TABLE IF NOT EXISTS users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT UNIQUE NOT NULL,
		email TEXT,
		password_hash TEXT NOT NULL,
		created_at TEXT NOT NULL,
		display_name TEXT NOT NULL DEFAULT '',
		bio TEXT NOT NULL DEFAULT '')`,
	`CREATE TABLE IF NOT EXISTS uploads (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		filename TEXT UNIQUE NOT NULL,
		title TEXT NOT NULL,
		username TEXT, date TEXT, model TEXT, language TEXT,
		duration REAL, summarize TEXT, summary_lang TEXT,
		source TEXT DEFAULT 'upload', source_url TEXT,
		status TEXT DEFAULT 'ready', progress INTEGER DEFAULT 100,
		stage TEXT DEFAULT 'done', error TEXT,
		views INTEGER NOT NULL DEFAULT 0,
		published INTEGER NOT NULL DEFAULT 1)`,
	`CREATE TABLE IF NOT EXISTS comments (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		filename TEXT NOT NULL, username TEXT NOT NULL,
		content TEXT, image TEXT, created_at TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS danmaku (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		filename TEXT NOT NULL, username TEXT NOT NULL,
		content TEXT NOT NULL, color TEXT NOT NULL DEFAULT '#ffffff',
		mode TEXT NOT NULL DEFAULT 'scroll', size TEXT NOT NULL DEFAULT 'm',
		time REAL NOT NULL, created_at TEXT NOT NULL,
		kind TEXT NOT NULL DEFAULT 'normal',
		effect TEXT NOT NULL DEFAULT '',
		bas TEXT NOT NULL DEFAULT '')`,
	`CREATE TABLE IF NOT EXISTS video_reactions (
		filename TEXT NOT NULL,
		username TEXT NOT NULL,
		value INTEGER NOT NULL CHECK(value IN (1, -1)),
		created_at TEXT NOT NULL,
		PRIMARY KEY (filename, username))`,
	`CREATE INDEX IF NOT EXISTS idx_comments_filename ON comments(filename)`,
	`CREATE INDEX IF NOT EXISTS idx_danmaku_filename ON danmaku(filename)`,
	`CREATE INDEX IF NOT EXISTS idx_uploads_username ON uploads(username, id DESC)`,
	`CREATE INDEX IF NOT EXISTS idx_comments_username ON comments(username)`,
	`CREATE INDEX IF NOT EXISTS idx_danmaku_username ON danmaku(username)`,
}

// Init opens the database, applies the schema and migrates old data.
func Init(path string) error {
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	conn.SetMaxOpenConns(1) // single writer connection: no SQLITE_BUSY races
	for _, pragma := range []string{"PRAGMA journal_mode=WAL", "PRAGMA busy_timeout=5000"} {
		if _, err := conn.Exec(pragma); err != nil {
			return fmt.Errorf("%s: %w", pragma, err)
		}
	}
	for _, stmt := range schemaStatements {
		if _, err := conn.Exec(stmt); err != nil {
			return err
		}
	}
	db = conn
	if err := ensureColumns(); err != nil {
		return err
	}
	migrateLegacy()
	return nil
}

// ensureColumns adds columns introduced after the first release (idempotent).
func ensureColumns() error {
	if err := ensureTableColumns("uploads", []columnDef{
		{"status", "TEXT DEFAULT 'ready'"},
		{"progress", "INTEGER DEFAULT 100"},
		{"stage", "TEXT DEFAULT 'done'"},
		{"error", "TEXT"},
		{"views", "INTEGER NOT NULL DEFAULT 0"},
		{"published", "INTEGER NOT NULL DEFAULT 1"},
		{"tags", "TEXT NOT NULL DEFAULT ''"},
	}); err != nil {
		return err
	}
	if err := ensureTableColumns("users", []columnDef{
		{"display_name", "TEXT NOT NULL DEFAULT ''"},
		{"bio", "TEXT NOT NULL DEFAULT ''"},
	}); err != nil {
		return err
	}
	return ensureTableColumns("danmaku", []columnDef{
		{"mode", "TEXT NOT NULL DEFAULT 'scroll'"},
		{"size", "TEXT NOT NULL DEFAULT 'm'"},
		{"kind", "TEXT NOT NULL DEFAULT 'normal'"},
		{"effect", "TEXT NOT NULL DEFAULT ''"},
		{"bas", "TEXT NOT NULL DEFAULT ''"},
	})
}

type columnDef struct{ name, ddl string }

func ensureTableColumns(table string, wanted []columnDef) error {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	existing := map[string]bool{}
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		existing[name] = true
	}
	for _, column := range wanted {
		if !existing[column.name] {
			if _, err := db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column.name + ` ` + column.ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

// ------------------------------------------------------------- uploads

const uploadCols = `COALESCE(filename,''), COALESCE(title,''), COALESCE(username,''),
	COALESCE(date,''), COALESCE(model,''), COALESCE(language,''), COALESCE(duration,0),
	COALESCE(summarize,''), COALESCE(summary_lang,''), COALESCE(source,''),
	COALESCE(source_url,''), COALESCE(status,'ready'), COALESCE(progress,100),
	COALESCE(stage,'done'), COALESCE(error,''), COALESCE(views,0), COALESCE(published,1),
	COALESCE(tags,''), id`

func scanUpload(row interface{ Scan(...any) error }) (*Upload, error) {
	u := &Upload{}
	var rawTags string
	err := row.Scan(&u.Filename, &u.Title, &u.Username, &u.Date, &u.Model,
		&u.Language, &u.Duration, &u.Summarize, &u.SummaryLang, &u.Source,
		&u.SourceURL, &u.Status, &u.Progress, &u.Stage, &u.Error, &u.Views, &u.Published,
		&rawTags, &u.ID)
	if err != nil {
		return nil, err
	}
	u.Tags = tags.ParseStored(rawTags)
	return u, nil
}

func queryUploads(query string, args ...any) ([]Upload, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Upload{}
	for rows.Next() {
		u, err := scanUpload(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, *u)
	}
	return result, rows.Err()
}

// UploadByFilename returns one upload or (nil, nil) when missing.
func UploadByFilename(filename string) (*Upload, error) {
	u, err := scanUpload(db.QueryRow(
		`SELECT `+uploadCols+` FROM uploads WHERE filename = ?`, filename))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

// FilenameExists reports whether an upload with this filename is registered.
func FilenameExists(filename string) bool {
	var id int64
	return db.QueryRow(`SELECT id FROM uploads WHERE filename = ?`, filename).Scan(&id) == nil
}

// ListUploads returns all uploads, optionally filtered by a search term.
func ListUploads(search string) ([]Upload, error) {
	if search == "" {
		return queryUploads(`SELECT ` + uploadCols + ` FROM uploads
			WHERE COALESCE(status,'ready')='ready' AND COALESCE(published,1)=1 ORDER BY id DESC`)
	}
	like := "%" + search + "%"
	return queryUploads(
		`SELECT `+uploadCols+` FROM uploads
		 WHERE COALESCE(status,'ready')='ready' AND COALESCE(published,1)=1
		   AND (title LIKE ? OR summarize LIKE ? OR tags LIKE ?) ORDER BY id DESC`,
		like, like, like)
}

// RelatedUploads lists recent uploads excluding the given filename.
func RelatedUploads(exclude string, limit int) ([]Upload, error) {
	return queryUploads(
		`SELECT `+uploadCols+` FROM uploads
		 WHERE filename != ? AND COALESCE(status,'ready')='ready' AND COALESCE(published,1)=1
		 ORDER BY id DESC LIMIT ?`,
		exclude, limit)
}

// UploadsByUser lists a user's own uploads, newest first.
func UploadsByUser(username string) ([]Upload, error) {
	return queryUploads(
		`SELECT `+uploadCols+` FROM uploads WHERE username = ? ORDER BY id DESC`, username)
}

// InsertUpload stores a new upload row and fills its ID.
func InsertUpload(u *Upload) error {
	result, err := db.Exec(
		`INSERT INTO uploads (filename, title, username, date, model, language,
			duration, summarize, summary_lang, source, source_url, status, progress, stage, error)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		u.Filename, u.Title, u.Username, u.Date, u.Model, u.Language, u.Duration,
		u.Summarize, u.SummaryLang, u.Source, u.SourceURL, u.Status, u.Progress, u.Stage, u.Error)
	if err != nil {
		return err
	}
	u.ID, _ = result.LastInsertId()
	return nil
}

// SetJob updates progress and stage of a running background job.
func SetJob(filename string, progress int, stage string) {
	if progress < 0 {
		progress = 0
	}
	if progress > 100 {
		progress = 100
	}
	_, _ = db.Exec(`UPDATE uploads SET progress = ?, stage = ? WHERE filename = ?`,
		progress, stage, filename)
}

// FinishUpload marks a job ready and stores its final metadata.
func FinishUpload(filename, title string, duration float64, summary, aiError string) {
	if len(aiError) > 500 {
		aiError = aiError[:500]
	}
	_, _ = db.Exec(
		`UPDATE uploads SET title = ?, duration = ?, summarize = ?, status = 'ready',
			progress = 100, stage = 'done', error = ? WHERE filename = ?`,
		title, duration, summary, aiError, filename)
}

// FailUpload marks a job as failed with the given error message.
func FailUpload(filename, message string) {
	if len(message) > 500 {
		message = message[:500]
	}
	_, _ = db.Exec(
		`UPDATE uploads SET status = 'failed', stage = 'failed', error = ? WHERE filename = ?`,
		message, filename)
}

// UpdateTitle changes the display title of an upload.
func UpdateTitle(filename, title string) {
	_, _ = db.Exec(`UPDATE uploads SET title = ? WHERE filename = ?`, title, filename)
}

// UpdateSummary stores a regenerated summary and its language.
func UpdateSummary(filename, summary, lang string) {
	_, _ = db.Exec(`UPDATE uploads SET summarize = ?, summary_lang = ? WHERE filename = ?`,
		summary, lang, filename)
}

// UpdateSummaryText stores an edited summary only.
func UpdateSummaryText(filename, summary string) {
	_, _ = db.Exec(`UPDATE uploads SET summarize = ? WHERE filename = ?`, summary, filename)
}

// UpdateTags replaces a video's tag list (normalized and stored as JSON).
func UpdateTags(filename string, list []string) {
	_, _ = db.Exec(`UPDATE uploads SET tags = ? WHERE filename = ?`,
		tags.Encode(list), filename)
}

// DeleteUpload removes the upload row (file cleanup is done by the caller).
func DeleteUpload(filename string) {
	_, _ = db.Exec(`DELETE FROM uploads WHERE filename = ?`, filename)
}

// CountUploadsByUser counts a user's uploads.
func CountUploadsByUser(username string) int {
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM uploads WHERE username = ?`, username).Scan(&n)
	return n
}

// ------------------------------------------------------------- users

// UsernameExists reports whether the username is taken.
func UsernameExists(username string) bool {
	var id int64
	return db.QueryRow(`SELECT id FROM users WHERE username = ?`, username).Scan(&id) == nil
}

// UserByUsername returns a user or (nil, nil).
func UserByUsername(username string) (*User, error) {
	u := &User{}
	err := db.QueryRow(
		`SELECT id, COALESCE(username,''), COALESCE(email,''), COALESCE(password_hash,''), COALESCE(created_at,''),
		        COALESCE(display_name,''), COALESCE(bio,'')
		 FROM users WHERE username = ?`, username).
		Scan(&u.ID, &u.Username, &u.Email, &u.Password, &u.CreatedAt, &u.DisplayName, &u.Bio)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return u, nil
}

// CreateUser inserts a new user row.
func CreateUser(username, email, passwordHash, createdAt string) error {
	_, err := db.Exec(
		`INSERT INTO users (username, email, password_hash, created_at) VALUES (?,?,?,?)`,
		username, email, passwordHash, createdAt)
	return err
}

// ------------------------------------------------------------- comments

// ListComments returns a video's comments, newest first.
func ListComments(filename string) ([]Comment, error) {
	rows, err := db.Query(
		`SELECT id, filename, COALESCE(username,''), COALESCE(content,''), COALESCE(image,''), COALESCE(created_at,'')
		 FROM comments WHERE filename = ? ORDER BY id DESC`, filename)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Comment{}
	for rows.Next() {
		var c Comment
		if err := rows.Scan(&c.ID, &c.Filename, &c.Username, &c.Content, &c.Image, &c.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, rows.Err()
}

// InsertComment stores a comment and fills its ID.
func InsertComment(c *Comment) error {
	result, err := db.Exec(
		`INSERT INTO comments (filename, username, content, image, created_at) VALUES (?,?,?,?,?)`,
		c.Filename, c.Username, c.Content, c.Image, c.CreatedAt)
	if err != nil {
		return err
	}
	c.ID, _ = result.LastInsertId()
	return nil
}

// CommentByID fetches a comment scoped to its video or (nil, nil).
func CommentByID(filename string, id int64) (*Comment, error) {
	c := &Comment{}
	err := db.QueryRow(
		`SELECT id, filename, COALESCE(username,''), COALESCE(content,''), COALESCE(image,''), COALESCE(created_at,'')
		 FROM comments WHERE id = ? AND filename = ?`, id, filename).
		Scan(&c.ID, &c.Filename, &c.Username, &c.Content, &c.Image, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}

// DeleteComment removes one comment row.
func DeleteComment(id int64) {
	_, _ = db.Exec(`DELETE FROM comments WHERE id = ?`, id)
}

// DeleteCommentsFor removes all comments of a video and returns removed image paths.
func DeleteCommentsFor(filename string) []string {
	rows, err := db.Query(
		`SELECT COALESCE(image,'') FROM comments WHERE filename = ? AND COALESCE(image,'') != ''`, filename)
	var paths []string
	if err == nil {
		for rows.Next() {
			var p string
			if rows.Scan(&p) == nil {
				paths = append(paths, p)
			}
		}
		rows.Close()
	}
	_, _ = db.Exec(`DELETE FROM comments WHERE filename = ?`, filename)
	return paths
}

// CountCommentsByUser counts comments authored by a user.
func CountCommentsByUser(username string) int {
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM comments WHERE username = ?`, username).Scan(&n)
	return n
}

// ------------------------------------------------------------- danmaku

// ListDanmaku returns a video's danmaku ordered by timestamp.
func ListDanmaku(filename string) ([]Danmaku, error) {
	rows, err := db.Query(
		`SELECT id, COALESCE(username,''), COALESCE(content,''), COALESCE(color,'#ffffff'),
		 COALESCE(mode,'scroll'), COALESCE(size,'m'), COALESCE(time,0), COALESCE(created_at,''),
		 COALESCE(kind,'normal'), COALESCE(effect,''), COALESCE(bas,'')
		 FROM danmaku WHERE filename = ? ORDER BY time ASC, id ASC`, filename)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Danmaku{}
	for rows.Next() {
		var d Danmaku
		if err := rows.Scan(&d.ID, &d.Username, &d.Content, &d.Color,
			&d.Mode, &d.Size, &d.Time, &d.CreatedAt, &d.Kind, &d.Effect, &d.Bas); err != nil {
			return nil, err
		}
		result = append(result, d)
	}
	return result, rows.Err()
}

// InsertDanmaku stores one danmaku bullet and fills its ID.
func InsertDanmaku(d *Danmaku) error {
	if d.Kind == "" {
		d.Kind = "normal"
	}
	result, err := db.Exec(
		`INSERT INTO danmaku (filename, username, content, color, mode, size, time, created_at, kind, effect, bas)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		d.Filename, d.Username, d.Content, d.Color, d.Mode, d.Size, d.Time, d.CreatedAt, d.Kind, d.Effect, d.Bas)
	if err != nil {
		return err
	}
	d.ID, _ = result.LastInsertId()
	return nil
}

// DeleteDanmakuFor removes all danmaku of a video.
func DeleteDanmakuFor(filename string) {
	_, _ = db.Exec(`DELETE FROM danmaku WHERE filename = ?`, filename)
}

// ------------------------------------------------------------- meta

func getMeta(key string) string {
	var value sql.NullString
	_ = db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&value)
	return value.String
}

func setMeta(key, value string) {
	_, _ = db.Exec(`INSERT OR REPLACE INTO meta (key, value) VALUES (?,?)`, key, value)
}
