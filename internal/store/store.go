// Package store is the SQLite data layer: schema, migrations and all
// query helpers for uploads, users, comments and danmaku.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	_ "modernc.org/sqlite"

	"summavox/internal/tags"
)

// Upload mirrors one row of the `uploads` table (a processed video).
type Upload struct {
	ID            int64
	Filename      string
	Title         string
	Username      string
	DisplayName   string
	Date          string
	Model         string
	Language      string
	Duration      float64
	Summarize     string
	SummaryLang   string
	SummaryCustom bool
	Source        string
	SourceURL     string
	Status        string
	Progress      int
	Stage         string
	Error         string
	Views         int
	Published     bool
	Tags          []string
	// Feature flags let the owner choose which optional features a video
	// exposes. Existing rows default to all features enabled.
	FeatureSubtitles bool
	FeatureAISummary bool
	FeatureAITags    bool
	FeatureAIAsk     bool
	// Favorited is viewer-specific and filled by the web layer for the
	// signed-in viewer; it is not a column in the uploads table.
	Favorited bool
	// FavoriteCount is the total number of users who favorited the video
	// (across all folders), filled by the web layer.
	FavoriteCount int
	// FavoriteFolderID is the folder containing the viewer's favorite.
	FavoriteFolderID int64
	// FavoriteFolderIDs lists every folder that contains the viewer's favorite,
	// in folder display order (the primary folder first). It is filled by the
	// web layer and is not a column in the uploads table.
	FavoriteFolderIDs []int64
	// WatchLater is viewer-specific and filled by the web layer.
	WatchLater bool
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

// CommentImage describes one attached image. Thumb and Preview are generated
// server-side re-encodes used by the inline list and the lightbox; Original is
// the untouched uploaded file and is only fetched when the viewer asks for it.
type CommentImage struct {
	Thumb    string `json:"thumb"`
	Preview  string `json:"preview"`
	Original string `json:"original"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	Animated bool   `json:"animated,omitempty"`
}

// Comment mirrors one row of the `comments` table.
type Comment struct {
	ID           int64          `json:"id"`
	Filename     string         `json:"filename"`
	Username     string         `json:"username"`
	DisplayName  string         `json:"display_name,omitempty"`
	Content      string         `json:"content"`
	Image        string         `json:"image"`
	Images       []CommentImage `json:"images,omitempty"`
	CreatedAt    string         `json:"created_at"`
	ParentID     int64          `json:"parent_id"`
	ReplyTo      string         `json:"reply_to"`
	ReplyToName  string         `json:"reply_to_name,omitempty"`
	Pinned       bool           `json:"pinned"`
	Likes        int            `json:"likes"`
	Dislikes     int            `json:"dislikes"`
	UserReaction int            `json:"user_reaction"`
	CanPin       bool           `json:"can_pin"`
	CanDelete    bool           `json:"can_delete"`
	Replies      []Comment      `json:"replies"`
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
		summary_custom INTEGER NOT NULL DEFAULT 0,
		source TEXT DEFAULT 'upload', source_url TEXT,
		status TEXT DEFAULT 'ready', progress INTEGER DEFAULT 100,
		stage TEXT DEFAULT 'done', error TEXT,
		views INTEGER NOT NULL DEFAULT 0,
		published INTEGER NOT NULL DEFAULT 1,
		feature_subtitles INTEGER NOT NULL DEFAULT 1,
		feature_ai_summary INTEGER NOT NULL DEFAULT 1,
		feature_ai_tags INTEGER NOT NULL DEFAULT 1,
		feature_ai_ask INTEGER NOT NULL DEFAULT 1)`,
	`CREATE TABLE IF NOT EXISTS comments (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		filename TEXT NOT NULL, username TEXT NOT NULL,
		content TEXT, image TEXT, images TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL,
		parent_id INTEGER NOT NULL DEFAULT 0,
		reply_to TEXT NOT NULL DEFAULT '',
		pinned INTEGER NOT NULL DEFAULT 0)`,
	`CREATE TABLE IF NOT EXISTS comment_reactions (
		comment_id INTEGER NOT NULL,
		username TEXT NOT NULL,
		value INTEGER NOT NULL CHECK(value IN (1, -1)),
		created_at TEXT NOT NULL,
		PRIMARY KEY (comment_id, username))`,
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
	`CREATE TABLE IF NOT EXISTS video_favorites (
		filename TEXT NOT NULL,
		username TEXT NOT NULL,
		created_at TEXT NOT NULL,
		PRIMARY KEY (filename, username))`,
	`CREATE TABLE IF NOT EXISTS favorite_folders (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT NOT NULL,
		name TEXT NOT NULL,
		is_default INTEGER NOT NULL DEFAULT 0,
		sort_order INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS video_favorite_folders (
		filename TEXT NOT NULL,
		username TEXT NOT NULL,
		folder_id INTEGER NOT NULL,
		created_at TEXT NOT NULL,
		PRIMARY KEY (filename, username, folder_id))`,
	`CREATE TABLE IF NOT EXISTS video_watch_later (
		filename TEXT NOT NULL,
		username TEXT NOT NULL,
		created_at TEXT NOT NULL,
		PRIMARY KEY (filename, username))`,
	`CREATE INDEX IF NOT EXISTS idx_comments_filename ON comments(filename)`,
	`CREATE INDEX IF NOT EXISTS idx_danmaku_filename ON danmaku(filename)`,
	`CREATE INDEX IF NOT EXISTS idx_uploads_username ON uploads(username, id DESC)`,
	`CREATE INDEX IF NOT EXISTS idx_comments_username ON comments(username)`,
	`CREATE INDEX IF NOT EXISTS idx_comment_reactions_comment ON comment_reactions(comment_id)`,
	`CREATE INDEX IF NOT EXISTS idx_danmaku_username ON danmaku(username)`,
	`CREATE INDEX IF NOT EXISTS idx_video_favorites_username ON video_favorites(username, created_at DESC)`,
	`CREATE INDEX IF NOT EXISTS idx_video_favorite_folders_username ON video_favorite_folders(username, folder_id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS idx_favorite_folders_name ON favorite_folders(username, name COLLATE NOCASE)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS idx_favorite_folders_default ON favorite_folders(username) WHERE is_default = 1`,
	`CREATE INDEX IF NOT EXISTS idx_video_watch_later_username ON video_watch_later(username, created_at DESC)`,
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
	// Backfill the multi-folder membership table for databases created before
	// it existed. Lazy entry points repeat this work, so rows inserted behind
	// the store's back are repaired as well.
	if err := ensureAllFavoriteFolderMemberships(); err != nil {
		return err
	}
	return nil
}

// Close closes the shared database connection. The running server keeps it
// for its whole lifetime; tests use this to release the temporary DB file.
func Close() error {
	if db == nil {
		return nil
	}
	err := db.Close()
	db = nil
	return err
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
		{"summary_custom", "INTEGER NOT NULL DEFAULT 0"},
		{"tags", "TEXT NOT NULL DEFAULT ''"},
		{"feature_subtitles", "INTEGER NOT NULL DEFAULT 1"},
		{"feature_ai_summary", "INTEGER NOT NULL DEFAULT 1"},
		{"feature_ai_tags", "INTEGER NOT NULL DEFAULT 1"},
		{"feature_ai_ask", "INTEGER NOT NULL DEFAULT 1"},
	}); err != nil {
		return err
	}
	if err := ensureTableColumns("users", []columnDef{
		{"display_name", "TEXT NOT NULL DEFAULT ''"},
		{"bio", "TEXT NOT NULL DEFAULT ''"},
	}); err != nil {
		return err
	}
	if err := ensureTableColumns("comments", []columnDef{
		{"parent_id", "INTEGER NOT NULL DEFAULT 0"},
		{"reply_to", "TEXT NOT NULL DEFAULT ''"},
		{"pinned", "INTEGER NOT NULL DEFAULT 0"},
		{"images", "TEXT NOT NULL DEFAULT ''"},
	}); err != nil {
		return err
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_comments_parent ON comments(filename, parent_id)`); err != nil {
		return err
	}
	if err := ensureTableColumns("video_favorites", []columnDef{
		{"folder_id", "INTEGER NOT NULL DEFAULT 0"},
	}); err != nil {
		return err
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_video_favorites_folder ON video_favorites(username, folder_id, created_at DESC)`); err != nil {
		return err
	}
	if err := ensureTableColumns("danmaku", []columnDef{
		{"mode", "TEXT NOT NULL DEFAULT 'scroll'"},
		{"size", "TEXT NOT NULL DEFAULT 'm'"},
		{"kind", "TEXT NOT NULL DEFAULT 'normal'"},
		{"effect", "TEXT NOT NULL DEFAULT ''"},
		{"bas", "TEXT NOT NULL DEFAULT ''"},
	}); err != nil {
		return err
	}
	return ensureFavoriteFolderSortOrder()
}

type columnDef struct{ name, ddl string }

// columnExists reports whether table already has the named column.
func columnExists(table, column string) (bool, error) {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

// ensureFavoriteFolderSortOrder adds favorite_folders.sort_order to databases
// created before folder ordering existed and backfills the previous display
// order exactly once. The column is part of the current CREATE TABLE, so fresh
// databases (and databases already migrated) skip the backfill and never have
// their user-chosen order reset on startup.
func ensureFavoriteFolderSortOrder() error {
	existed, err := columnExists("favorite_folders", "sort_order")
	if err != nil {
		return err
	}
	if err := ensureTableColumns("favorite_folders", []columnDef{
		{"sort_order", "INTEGER NOT NULL DEFAULT 0"},
	}); err != nil {
		return err
	}
	if existed {
		return nil
	}
	// Rank each user's custom folders 1..n in their previous display order
	// (old rows were listed by id ASC). The default folder stays at 0 and is
	// pinned first by is_default DESC regardless.
	if _, err := db.Exec(`UPDATE favorite_folders
		SET sort_order = (
			SELECT COUNT(*) FROM favorite_folders AS earlier
			WHERE earlier.username = favorite_folders.username
			  AND earlier.is_default = 0
			  AND earlier.id <= favorite_folders.id
		)
		WHERE is_default = 0`); err != nil {
		return fmt.Errorf("backfill favorite folder order: %w", err)
	}
	return nil
}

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
	COALESCE(summary_custom,0), COALESCE(tags,''),
	COALESCE(feature_subtitles,1), COALESCE(feature_ai_summary,1),
	COALESCE(feature_ai_tags,1), COALESCE(feature_ai_ask,1), id`

func scanUpload(row interface{ Scan(...any) error }) (*Upload, error) {
	u := &Upload{}
	var rawTags string
	var summaryCustom, featureSubtitles, featureAISummary, featureAITags, featureAIAsk int
	err := row.Scan(&u.Filename, &u.Title, &u.Username, &u.Date, &u.Model,
		&u.Language, &u.Duration, &u.Summarize, &u.SummaryLang, &u.Source,
		&u.SourceURL, &u.Status, &u.Progress, &u.Stage, &u.Error, &u.Views, &u.Published,
		&summaryCustom, &rawTags, &featureSubtitles, &featureAISummary, &featureAITags, &featureAIAsk, &u.ID)
	if err != nil {
		return nil, err
	}
	u.SummaryCustom = summaryCustom != 0
	u.Tags = tags.ParseStored(rawTags)
	u.FeatureSubtitles = featureSubtitles != 0
	u.FeatureAISummary = featureAISummary != 0
	u.FeatureAITags = featureAITags != 0
	u.FeatureAIAsk = featureAIAsk != 0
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
	if err := rows.Err(); err != nil {
		return nil, err
	}
	fillUploadDisplayNames(result)
	return result, nil
}

// UploadByFilename returns one upload or (nil, nil) when missing.
func UploadByFilename(filename string) (*Upload, error) {
	u, err := scanUpload(db.QueryRow(
		`SELECT `+uploadCols+` FROM uploads WHERE filename = ?`, filename))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u.DisplayName = DisplayNameForUsername(u.Username)
	return u, nil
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

// InsertUpload stores a new upload row and fills its ID. Published is written
// explicitly: new uploads leave it false until the owner publishes, while
// legacy migration can pass true to preserve old visibility.
func InsertUpload(u *Upload) error {
	published := 0
	if u.Published {
		published = 1
	}
	result, err := db.Exec(
		`INSERT INTO uploads (filename, title, username, date, model, language,
			duration, summarize, summary_lang, source, source_url, status, progress, stage, error, published,
			feature_subtitles, feature_ai_summary, feature_ai_tags, feature_ai_ask)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		u.Filename, u.Title, u.Username, u.Date, u.Model, u.Language, u.Duration,
		u.Summarize, u.SummaryLang, u.Source, u.SourceURL, u.Status, u.Progress, u.Stage, u.Error, published,
		featureFlag(u.FeatureSubtitles), featureFlag(u.FeatureAISummary),
		featureFlag(u.FeatureAITags), featureFlag(u.FeatureAIAsk))
	if err != nil {
		return err
	}
	u.ID, _ = result.LastInsertId()
	u.DisplayName = DisplayNameForUsername(u.Username)
	return nil
}

func featureFlag(enabled bool) int {
	if enabled {
		return 1
	}
	return 0
}

// UpdateFeatureFlags stores which optional features a video exposes. Callers
// are responsible for keeping the AI features consistent with subtitles.
func UpdateFeatureFlags(filename string, subtitles, aiSummary, aiTags, aiAsk bool) {
	_, _ = db.Exec(
		`UPDATE uploads SET feature_subtitles = ?, feature_ai_summary = ?, feature_ai_tags = ?, feature_ai_ask = ?
		 WHERE filename = ?`,
		featureFlag(subtitles), featureFlag(aiSummary), featureFlag(aiTags), featureFlag(aiAsk), filename)
}

// ClearUploadError removes a stored processing warning, but only for a ready
// upload: a running or failed job's error must stay visible.
func ClearUploadError(filename string) {
	_, _ = db.Exec(`UPDATE uploads SET error = '' WHERE filename = ? AND COALESCE(status,'ready') = 'ready'`, filename)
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

// FinishUpload marks a job ready and stores its final metadata. A processed
// upload always finishes unpublished; the owner publishes it explicitly. This
// also keeps jobs that were already running during an upgrade private.
func FinishUpload(filename, title string, duration float64, summary, aiError string) {
	if len(aiError) > 500 {
		aiError = aiError[:500]
	}
	_, _ = db.Exec(
		`UPDATE uploads SET title = ?, duration = ?, summarize = ?, summary_custom = 0, status = 'ready',
			progress = 100, stage = 'done', error = ?, published = 0 WHERE filename = ?`,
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

// UpdateSummary stores a regenerated (AI) summary and its language. The
// description is marked as generated rather than user-authored.
func UpdateSummary(filename, summary, lang string) {
	_, _ = db.Exec(`UPDATE uploads SET summarize = ?, summary_lang = ?, summary_custom = 0 WHERE filename = ?`,
		summary, lang, filename)
}

// UpdateSummaryWithSource stores an edited description and whether the text
// was written/edited by its owner. Custom descriptions stay visible even when
// the video has no usable subtitle transcript; AI summaries keep the older
// transcript-gated behavior.
func UpdateSummaryWithSource(filename, summary, lang string, custom bool) {
	if strings.TrimSpace(summary) == "" {
		custom = false
	}
	flag := 0
	if custom {
		flag = 1
	}
	_, _ = db.Exec(`UPDATE uploads SET summarize = ?, summary_lang = ?, summary_custom = ? WHERE filename = ?`,
		summary, lang, flag, filename)
}

// UpdateSummaryText stores an edited summary only.
func UpdateSummaryText(filename, summary string) {
	_, _ = db.Exec(`UPDATE uploads SET summarize = ?, summary_custom = CASE WHEN TRIM(?) != '' THEN 1 ELSE 0 END WHERE filename = ?`,
		summary, summary, filename)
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

const commentCols = `id, COALESCE(filename,''), COALESCE(username,''), COALESCE(content,''),
	COALESCE(image,''), COALESCE(images,''), COALESCE(created_at,''), COALESCE(parent_id,0),
	COALESCE(reply_to,''), COALESCE(pinned,0)`

// normalizeCommentImages fills missing derivative paths with the original for
// legacy rows and drops empty placeholders. It keeps the display order.
func normalizeCommentImages(images []CommentImage) []CommentImage {
	out := make([]CommentImage, 0, len(images))
	for _, img := range images {
		img.Original = strings.TrimSpace(img.Original)
		img.Thumb = strings.TrimSpace(img.Thumb)
		img.Preview = strings.TrimSpace(img.Preview)
		if img.Original == "" {
			img.Original = img.Preview
		}
		if img.Original == "" {
			img.Original = img.Thumb
		}
		if img.Original == "" {
			continue
		}
		if img.Preview == "" {
			img.Preview = img.Original
		}
		if img.Thumb == "" {
			img.Thumb = img.Preview
		}
		out = append(out, img)
	}
	return out
}

// decodeCommentImages reads the JSON array and falls back to the legacy single
// image column for rows written before multi-image support existed.
func decodeCommentImages(legacy, raw string) []CommentImage {
	var images []CommentImage
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &images); err != nil {
			images = nil
		}
	}
	images = normalizeCommentImages(images)
	legacy = strings.TrimSpace(legacy)
	if len(images) == 0 && legacy != "" {
		images = []CommentImage{{
			Thumb: legacy, Preview: legacy, Original: legacy,
		}}
	}
	return images
}

func encodeCommentImages(images []CommentImage) (string, error) {
	images = normalizeCommentImages(images)
	if len(images) == 0 {
		return "", nil
	}
	encoded, err := json.Marshal(images)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// commentImagePaths lists every file that belongs to a comment's images. The
// three variants share no names, while legacy fallbacks point at the same file
// three times, so callers get a deduplicated list.
func commentImagePaths(legacy, raw string) []string {
	paths := []string{}
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		paths = append(paths, p)
	}
	add(legacy)
	for _, img := range decodeCommentImages("", raw) {
		add(img.Thumb)
		add(img.Preview)
		add(img.Original)
	}
	return paths
}

func scanComment(row interface{ Scan(...any) error }) (*Comment, error) {
	c := &Comment{Replies: []Comment{}}
	var pinned int
	var imagesJSON string
	err := row.Scan(&c.ID, &c.Filename, &c.Username, &c.Content, &c.Image,
		&imagesJSON, &c.CreatedAt, &c.ParentID, &c.ReplyTo, &pinned)
	if err != nil {
		return nil, err
	}
	c.Pinned = pinned != 0
	c.Images = decodeCommentImages(c.Image, imagesJSON)
	return c, nil
}

// ListComments returns top-level comments with nested replies for a viewer.
// The legacy one-argument form is kept for callers that do not need reactions.
func ListComments(filename string) ([]Comment, error) {
	return ListCommentsFor(filename, "")
}

// ListCommentsFor returns top-level comments (pinned first, newest next) with
// one level of replies, reaction counts and the viewer's own reaction.
func ListCommentsFor(filename, viewer string) ([]Comment, error) {
	rows, err := db.Query(
		`SELECT `+commentCols+` FROM comments WHERE filename = ?
		 ORDER BY COALESCE(pinned,0) DESC, id DESC`, filename)
	if err != nil {
		return nil, err
	}
	all := []Comment{}
	for rows.Next() {
		c, err := scanComment(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		all = append(all, *c)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return all, nil
	}
	byID := make(map[int64]int, len(all))
	for i := range all {
		byID[all[i].ID] = i
	}
	// Reaction totals and the viewer's current vote for every comment.
	reactionRows, err := db.Query(
		`SELECT cr.comment_id,
		        COALESCE(SUM(CASE WHEN cr.value = 1 THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN cr.value = -1 THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN cr.username = ? AND cr.value = 1 THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN cr.username = ? AND cr.value = -1 THEN 1 ELSE 0 END), 0)
		   FROM comment_reactions cr
		   JOIN comments c ON c.id = cr.comment_id
		  WHERE c.filename = ?
		  GROUP BY cr.comment_id`, viewer, viewer, filename)
	if err == nil {
		for reactionRows.Next() {
			var commentID int64
			var likes, dislikes, userLike, userDislike int
			if reactionRows.Scan(&commentID, &likes, &dislikes, &userLike, &userDislike) != nil {
				continue
			}
			if i, ok := byID[commentID]; ok {
				all[i].Likes = likes
				all[i].Dislikes = dislikes
				if userLike > 0 {
					all[i].UserReaction = 1
				} else if userDislike > 0 {
					all[i].UserReaction = -1
				}
			}
		}
		reactionRows.Close()
	}
	top := []Comment{}
	replies := map[int64][]Comment{}
	for i := range all {
		c := &all[i]
		if c.ParentID > 0 {
			if pi, ok := byID[c.ParentID]; ok && all[pi].ParentID == 0 {
				replies[c.ParentID] = append(replies[c.ParentID], *c)
				continue
			}
			c.ParentID = 0
		}
		top = append(top, *c)
	}
	for i := range top {
		list := replies[top[i].ID]
		if len(list) == 0 {
			top[i].Replies = []Comment{}
			continue
		}
		sort.SliceStable(list, func(a, b int) bool { return list[a].ID < list[b].ID })
		top[i].Replies = list
	}
	fillCommentDisplayNames(top)
	return top, nil
}

// CountComments counts every comment row (top-level comments and replies).
func CountComments(filename string) int {
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM comments WHERE filename = ?`, filename).Scan(&n)
	return n
}

// InsertComment stores a comment and fills its ID.
func InsertComment(c *Comment) error {
	images := normalizeCommentImages(c.Images)
	if c.Image == "" && len(images) > 0 {
		c.Image = images[0].Original
	}
	imagesJSON, err := encodeCommentImages(images)
	if err != nil {
		return err
	}
	result, err := db.Exec(
		`INSERT INTO comments (filename, username, content, image, images, created_at, parent_id, reply_to)
		 VALUES (?,?,?,?,?,?,?,?)`,
		c.Filename, c.Username, c.Content, c.Image, imagesJSON, c.CreatedAt, c.ParentID, c.ReplyTo)
	if err != nil {
		return err
	}
	c.ID, _ = result.LastInsertId()
	c.Images = images
	c.DisplayName = DisplayNameForUsername(c.Username)
	c.ReplyToName = DisplayNameForUsername(c.ReplyTo)
	return nil
}

// ListLegacyCommentImages returns comments that still only have the old single
// image column. Startup migration uses it to derive compressed variants and
// fill the new images column without touching the original files.
func ListLegacyCommentImages() ([]Comment, error) {
	rows, err := db.Query(
		`SELECT id, COALESCE(filename,''), COALESCE(image,'') FROM comments
		  WHERE COALESCE(image,'') != '' AND COALESCE(images,'') = ''
		  ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var rowsOut []Comment
	for rows.Next() {
		var c Comment
		if err := rows.Scan(&c.ID, &c.Filename, &c.Image); err != nil {
			return nil, err
		}
		rowsOut = append(rowsOut, c)
	}
	return rowsOut, rows.Err()
}

// UpdateCommentImages stores the derived variants for an existing comment.
// The legacy image column keeps pointing at the unchanged original.
func UpdateCommentImages(id int64, images []CommentImage) error {
	encoded, err := encodeCommentImages(images)
	if err != nil {
		return err
	}
	_, err = db.Exec(`UPDATE comments SET images = ? WHERE id = ?`, encoded, id)
	return err
}

// CommentByID fetches a comment scoped to its video or (nil, nil).
func CommentByID(filename string, id int64) (*Comment, error) {
	c, err := scanComment(db.QueryRow(
		`SELECT `+commentCols+` FROM comments WHERE id = ? AND filename = ?`, id, filename))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err == nil && c != nil {
		c.DisplayName = DisplayNameForUsername(c.Username)
	}
	return c, err
}

// SetCommentReaction stores or clears one user's like (1) / dislike (-1) on a
// comment. value 0 removes the reaction.
func SetCommentReaction(commentID int64, username string, value int) error {
	if value != 1 && value != -1 && value != 0 {
		return fmt.Errorf("invalid reaction value %d", value)
	}
	if value == 0 {
		_, err := db.Exec(`DELETE FROM comment_reactions WHERE comment_id = ? AND username = ?`,
			commentID, username)
		return err
	}
	_, err := db.Exec(
		`INSERT INTO comment_reactions (comment_id, username, value, created_at) VALUES (?,?,?,?)
		 ON CONFLICT(comment_id, username) DO UPDATE SET value = excluded.value, created_at = excluded.created_at`,
		commentID, username, value, Now())
	return err
}

// CommentReactionSummaryFor returns a comment's totals and the viewer's vote.
func CommentReactionSummaryFor(commentID int64, viewer string) (likes, dislikes, userReaction int, err error) {
	var userLike, userDislike int
	err = db.QueryRow(
		`SELECT COALESCE(SUM(CASE WHEN value = 1 THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN value = -1 THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN username = ? AND value = 1 THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN username = ? AND value = -1 THEN 1 ELSE 0 END), 0)
		   FROM comment_reactions WHERE comment_id = ?`, viewer, viewer, commentID).
		Scan(&likes, &dislikes, &userLike, &userDislike)
	if err != nil {
		return 0, 0, 0, err
	}
	if userLike > 0 {
		userReaction = 1
	} else if userDislike > 0 {
		userReaction = -1
	}
	return likes, dislikes, userReaction, nil
}

// SetCommentPinned pins or unpins a top-level comment. Only one comment per
// video can be pinned at a time.
func SetCommentPinned(filename string, id int64, pinned bool) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if pinned {
		if _, err := tx.Exec(`UPDATE comments SET pinned = 0 WHERE filename = ? AND pinned = 1`, filename); err != nil {
			return err
		}
	} else {
		if _, err := tx.Exec(`UPDATE comments SET pinned = 0 WHERE filename = ? AND id = ?`, filename, id); err != nil {
			return err
		}
	}
	if pinned {
		if _, err := tx.Exec(`UPDATE comments SET pinned = 1 WHERE filename = ? AND id = ? AND parent_id = 0`, filename, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteCommentTree removes a comment and its direct replies (including all
// reactions) and returns the image paths that the caller should unlink.
func DeleteCommentTree(filename string, id int64) ([]string, int, error) {
	rows, err := db.Query(`SELECT id, COALESCE(image,''), COALESCE(images,'') FROM comments WHERE filename = ? AND parent_id = ?`, filename, id)
	if err != nil {
		return nil, 0, err
	}
	ids := []int64{id}
	images := []string{}
	seenImages := map[string]bool{}
	appendImages := func(legacy, raw string) {
		for _, p := range commentImagePaths(legacy, raw) {
			if !seenImages[p] {
				seenImages[p] = true
				images = append(images, p)
			}
		}
	}
	for rows.Next() {
		var childID int64
		var image, imagesJSON string
		if err := rows.Scan(&childID, &image, &imagesJSON); err != nil {
			rows.Close()
			return nil, 0, err
		}
		ids = append(ids, childID)
		appendImages(image, imagesJSON)
	}
	rows.Close()
	var ownImage, ownImages string
	if err := db.QueryRow(`SELECT COALESCE(image,''), COALESCE(images,'') FROM comments WHERE filename = ? AND id = ?`, filename, id).Scan(&ownImage, &ownImages); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, 0, nil
		}
		return nil, 0, err
	}
	appendImages(ownImage, ownImages)
	tx, err := db.Begin()
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, commentID := range ids {
		if _, err := tx.Exec(`DELETE FROM comment_reactions WHERE comment_id = ?`, commentID); err != nil {
			return nil, 0, err
		}
	}
	if _, err := tx.Exec(`DELETE FROM comments WHERE filename = ? AND parent_id = ?`, filename, id); err != nil {
		return nil, 0, err
	}
	if _, err := tx.Exec(`DELETE FROM comments WHERE filename = ? AND id = ?`, filename, id); err != nil {
		return nil, 0, err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}
	return images, len(ids), nil
}

// DeleteComment removes one comment and any direct replies.
func DeleteComment(id int64) {
	_, _ = db.Exec(`DELETE FROM comment_reactions WHERE comment_id IN (SELECT id FROM comments WHERE id = ? OR parent_id = ?)`, id, id)
	_, _ = db.Exec(`DELETE FROM comments WHERE parent_id = ?`, id)
	_, _ = db.Exec(`DELETE FROM comments WHERE id = ?`, id)
}

// DeleteCommentsFor removes all comments of a video and returns removed image paths.
func DeleteCommentsFor(filename string) []string {
	rows, err := db.Query(
		`SELECT COALESCE(image,''), COALESCE(images,'') FROM comments
		  WHERE filename = ? AND (COALESCE(image,'') != '' OR COALESCE(images,'') != '')`, filename)
	var paths []string
	seen := map[string]bool{}
	if err == nil {
		for rows.Next() {
			var legacy, raw string
			if rows.Scan(&legacy, &raw) == nil {
				for _, p := range commentImagePaths(legacy, raw) {
					if !seen[p] {
						seen[p] = true
						paths = append(paths, p)
					}
				}
			}
		}
		rows.Close()
	}
	_, _ = db.Exec(`DELETE FROM comment_reactions WHERE comment_id IN (SELECT id FROM comments WHERE filename = ?)`, filename)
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

// DanmakuByID returns one danmaku scoped to its video. A row belonging to a
// different video is treated as not found so ids cannot be crossed between
// uploads.
func DanmakuByID(filename string, id int64) (*Danmaku, error) {
	var d Danmaku
	err := db.QueryRow(
		`SELECT id, COALESCE(username,''), COALESCE(content,''), COALESCE(color,'#ffffff'),
		 COALESCE(mode,'scroll'), COALESCE(size,'m'), COALESCE(time,0), COALESCE(created_at,''),
		 COALESCE(kind,'normal'), COALESCE(effect,''), COALESCE(bas,'')
		 FROM danmaku WHERE filename = ? AND id = ?`, filename, id).Scan(
		&d.ID, &d.Username, &d.Content, &d.Color, &d.Mode, &d.Size, &d.Time,
		&d.CreatedAt, &d.Kind, &d.Effect, &d.Bas)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d.Filename = filename
	return &d, nil
}

// DeleteDanmaku removes one danmaku scoped to its video and reports whether a
// row was actually removed.
func DeleteDanmaku(filename string, id int64) (bool, error) {
	result, err := db.Exec(`DELETE FROM danmaku WHERE filename = ? AND id = ?`, filename, id)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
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
