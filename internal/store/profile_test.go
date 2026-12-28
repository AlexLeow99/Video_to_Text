package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// TestInitAddsProfileColumnsWithoutTouchingExistingRows simulates upgrading a
// database created before display_name, bio and the profile indexes existed.
func TestInitAddsProfileColumnsWithoutTouchingExistingRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT UNIQUE NOT NULL,
			email TEXT,
			password_hash TEXT NOT NULL,
			created_at TEXT NOT NULL)`,
		`CREATE TABLE uploads (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			filename TEXT UNIQUE NOT NULL, title TEXT NOT NULL,
			username TEXT, date TEXT, model TEXT, language TEXT,
			duration REAL, summarize TEXT, summary_lang TEXT,
			source TEXT DEFAULT 'upload', source_url TEXT,
			status TEXT DEFAULT 'ready', progress INTEGER DEFAULT 100,
			stage TEXT DEFAULT 'done', error TEXT)`,
		`CREATE TABLE comments (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			filename TEXT NOT NULL, username TEXT NOT NULL, content TEXT,
			image TEXT, created_at TEXT NOT NULL)`,
		`CREATE TABLE danmaku (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			filename TEXT NOT NULL, username TEXT NOT NULL, content TEXT NOT NULL,
			color TEXT NOT NULL DEFAULT '#ffffff', mode TEXT NOT NULL DEFAULT 'scroll',
			size TEXT NOT NULL DEFAULT 'm', time REAL NOT NULL, created_at TEXT NOT NULL)`,
		`INSERT INTO users (username, email, password_hash, created_at)
		 VALUES ('legacy', 'legacy@example.com', 'old-hash', '2026-01-01 10:00')`,
		`INSERT INTO uploads (filename, title, username, date, duration, status, progress, stage)
		 VALUES ('older-ready', 'Older ready video', 'legacy', '2026-01-01 11:00', 125, 'ready', 100, 'done')`,
		`INSERT INTO uploads (filename, title, username, date, duration, status, progress, stage, error)
		 VALUES ('newer-failed', 'Newer failed video', 'legacy', '2026-01-02 11:00', 30, 'failed', 20, 'failed', 'synthetic')`,
		`INSERT INTO comments (filename, username, content, image, created_at)
		 VALUES ('older-ready', 'legacy', 'valid one', '', '2026-01-01 11:05')`,
		`INSERT INTO comments (filename, username, content, image, created_at)
		 VALUES ('older-ready', 'legacy', 'valid two', '', '2026-01-01 11:06')`,
		`INSERT INTO comments (filename, username, content, image, created_at)
		 VALUES ('video-that-does-not-exist', 'legacy', 'orphan', '', '2026-01-01 11:07')`,
		`INSERT INTO danmaku (filename, username, content, time, created_at)
		 VALUES ('older-ready', 'legacy', 'valid one', 1, '2026-01-01 11:08')`,
		`INSERT INTO danmaku (filename, username, content, time, created_at)
		 VALUES ('older-ready', 'legacy', 'valid two', 2, '2026-01-01 11:09')`,
		`INSERT INTO danmaku (filename, username, content, time, created_at)
		 VALUES ('older-ready', 'legacy', 'valid three', 3, '2026-01-01 11:10')`,
		`INSERT INTO danmaku (filename, username, content, time, created_at)
		 VALUES ('video-that-does-not-exist', 'legacy', 'orphan', 1, '2026-01-01 11:11')`,
	} {
		if _, err := old.Exec(stmt); err != nil {
			_ = old.Close()
			t.Fatalf("prepare legacy fixture: %v", err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Init(path); err != nil {
		t.Fatalf("Init on legacy database: %v", err)
	}
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
			db = nil
		}
	})

	user, err := UserByUsername("legacy")
	if err != nil || user == nil {
		t.Fatalf("legacy user lost: user=%v err=%v", user, err)
	}
	if user.Email != "legacy@example.com" || user.CreatedAt != "2026-01-01 10:00" ||
		user.DisplayName != "" || user.Bio != "" || user.Password != "old-hash" {
		t.Fatalf("unexpected migrated user: %+v", user)
	}
	for _, index := range []string{"idx_uploads_username", "idx_comments_username", "idx_danmaku_username"} {
		var name string
		if err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type='index' AND name=?`, index).Scan(&name); err != nil {
			t.Errorf("profile index %s missing after migration: %v", index, err)
		}
	}

	stats, err := ProfileStatsFor("legacy")
	if err != nil {
		t.Fatalf("ProfileStatsFor: %v", err)
	}
	want := ProfileStats{Videos: 2, Ready: 1, Processing: 0, Failed: 1, Comments: 2, Danmaku: 3, DurationSeconds: 155}
	if stats != want {
		t.Fatalf("stats = %+v, want %+v (orphan comments/danmaku must be excluded)", stats, want)
	}
	publicStats, err := PublicProfileStatsFor("legacy")
	if err != nil {
		t.Fatalf("PublicProfileStatsFor: %v", err)
	}
	wantPublic := PublicStats{Videos: 1, Comments: 2, Danmaku: 3, DurationSeconds: 125}
	if publicStats != wantPublic {
		t.Fatalf("public stats = %+v, want %+v (only ready videos and activity on them)", publicStats, wantPublic)
	}
	publicUploads, err := PublicUploadsByUser("legacy")
	if err != nil || len(publicUploads) != 1 || publicUploads[0].Filename != "older-ready" {
		t.Fatalf("PublicUploadsByUser should list only ready videos: uploads=%+v err=%v", publicUploads, err)
	}
	recent, err := RecentUploadsByUser("legacy", 1)
	if err != nil || len(recent) != 1 || recent[0].Filename != "newer-failed" {
		t.Fatalf("RecentUploadsByUser limit/order failed: recent=%+v err=%v", recent, err)
	}
	if err := UpdateUserProfile("legacy", "new@example.com", "Legacy Name", "hello"); err != nil {
		t.Fatalf("UpdateUserProfile: %v", err)
	}
	user, _ = UserByUsername("legacy")
	if user.Email != "new@example.com" || user.DisplayName != "Legacy Name" || user.Bio != "hello" {
		t.Fatalf("profile update was not persisted: %+v", user)
	}
	if err := UpdatePasswordHash("legacy", HashPassword("NewPass123!")); err != nil {
		t.Fatalf("UpdatePasswordHash: %v", err)
	}
	user, _ = UserByUsername("legacy")
	if !CheckPassword(user.Password, "NewPass123!") || CheckPassword(user.Password, "OldPass123!") {
		t.Fatal("password hash was not replaced correctly")
	}
	if err := UpdateUserProfile("nobody", "nobody@example.com", "", ""); !IsNoRows(err) {
		t.Fatalf("updating an absent user: got %v, want sql.ErrNoRows", err)
	}
}
