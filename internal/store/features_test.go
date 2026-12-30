package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestFeatureFlagsPersistAndUpdate(t *testing.T) {
	if err := Init(filepath.Join(t.TempDir(), "features.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })

	// New uploads with zero-value flags store all features off: the columns
	// default to 1 for legacy rows, so InsertUpload must write them explicitly.
	if err := InsertUpload(&Upload{
		Filename: "off", Title: "Off", Username: "owner",
		Status: "ready", Progress: 100, Stage: "done", Published: true,
	}); err != nil {
		t.Fatal(err)
	}
	record, err := UploadByFilename("off")
	if err != nil || record == nil {
		t.Fatalf("load zero-value upload: %v", err)
	}
	if record.FeatureSubtitles || record.FeatureAISummary || record.FeatureAITags || record.FeatureAIAsk {
		t.Fatalf("zero-value upload flags = %+v, want all off", record)
	}

	// Chosen flags round-trip through InsertUpload and scanUpload.
	if err := InsertUpload(&Upload{
		Filename: "on", Title: "On", Username: "owner",
		Status: "ready", Progress: 100, Stage: "done", Published: true,
		FeatureSubtitles: true, FeatureAISummary: true, FeatureAITags: false, FeatureAIAsk: true,
	}); err != nil {
		t.Fatal(err)
	}
	record, err = UploadByFilename("on")
	if err != nil || record == nil {
		t.Fatalf("load flagged upload: %v", err)
	}
	if !record.FeatureSubtitles || !record.FeatureAISummary || record.FeatureAITags || !record.FeatureAIAsk {
		t.Fatalf("inserted flags = %+v, want subtitles/summary/ask on and tags off", record)
	}

	// UpdateFeatureFlags rewrites each column.
	UpdateFeatureFlags("on", false, false, true, false)
	record, _ = UploadByFilename("on")
	if record.FeatureSubtitles || record.FeatureAISummary || !record.FeatureAITags || record.FeatureAIAsk {
		t.Fatalf("updated flags = %+v, want only tags on", record)
	}
	UpdateFeatureFlags("on", true, true, false, true)
	record, _ = UploadByFilename("on")
	if !record.FeatureSubtitles || !record.FeatureAISummary || record.FeatureAITags || !record.FeatureAIAsk {
		t.Fatalf("updated flags = %+v, want subtitles/summary/ask on and tags off", record)
	}

	// List queries share uploadCols, so they must see the same flags.
	uploads, err := UploadsByUser("owner")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, upload := range uploads {
		if upload.Filename != "on" {
			continue
		}
		found = true
		if !upload.FeatureSubtitles || !upload.FeatureAISummary || upload.FeatureAITags || !upload.FeatureAIAsk {
			t.Fatalf("listed flags = %+v, want subtitles/summary/ask on and tags off", upload)
		}
	}
	if !found {
		t.Fatal("flagged upload missing from UploadsByUser")
	}
}

func TestInitDefaultsFeatureFlagsForLegacyRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-features.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE uploads (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		filename TEXT UNIQUE NOT NULL, title TEXT NOT NULL,
		username TEXT, date TEXT, model TEXT, language TEXT,
		duration REAL, summarize TEXT, summary_lang TEXT,
		source TEXT DEFAULT 'upload', source_url TEXT,
		status TEXT DEFAULT 'ready', progress INTEGER DEFAULT 100,
		stage TEXT DEFAULT 'done', error TEXT)`); err != nil {
		_ = old.Close()
		t.Fatal(err)
	}
	if _, err := old.Exec(`INSERT INTO uploads (filename, title, username, status)
		VALUES ('legacy-video', 'Legacy Video', 'owner', 'ready')`); err != nil {
		_ = old.Close()
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	if err := Init(path); err != nil {
		t.Fatalf("Init on legacy database: %v", err)
	}
	t.Cleanup(func() { _ = Close() })

	// Existing videos keep their previous behavior: all four features on.
	record, err := UploadByFilename("legacy-video")
	if err != nil || record == nil {
		t.Fatalf("load legacy upload: %v", err)
	}
	if !record.FeatureSubtitles || !record.FeatureAISummary || !record.FeatureAITags || !record.FeatureAIAsk {
		t.Fatalf("legacy row flags = %+v, want all on", record)
	}

	// The migrated columns accept explicit updates.
	UpdateFeatureFlags("legacy-video", true, false, false, false)
	record, _ = UploadByFilename("legacy-video")
	if !record.FeatureSubtitles || record.FeatureAISummary || record.FeatureAITags || record.FeatureAIAsk {
		t.Fatalf("legacy row after update = %+v, want only subtitles on", record)
	}

	// A raw insert that omits the columns still gets the backward-compatible
	// defaults of 1 after the migration.
	if _, err := db.Exec(`INSERT INTO uploads (filename, title, username, status)
		VALUES ('raw-legacy', 'Raw Legacy', 'owner', 'ready')`); err != nil {
		t.Fatal(err)
	}
	record, _ = UploadByFilename("raw-legacy")
	if !record.FeatureSubtitles || !record.FeatureAISummary || !record.FeatureAITags || !record.FeatureAIAsk {
		t.Fatalf("raw legacy insert flags = %+v, want all on", record)
	}
}

func TestClearUploadErrorOnlyClearsReadyRows(t *testing.T) {
	if err := Init(filepath.Join(t.TempDir(), "features-error.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Close() })

	if err := InsertUpload(&Upload{
		Filename: "ready-video", Title: "Ready", Username: "owner",
		Status: "processing", Progress: 10, Stage: "queued",
		FeatureSubtitles: true,
	}); err != nil {
		t.Fatal(err)
	}
	FinishUpload("ready-video", "Ready", 12, "", "automatic AI failed")
	record, _ := UploadByFilename("ready-video")
	if record.Error != "automatic AI failed" || record.Status != "ready" {
		t.Fatalf("finished row = %+v, want ready with stored error", record)
	}
	ClearUploadError("ready-video")
	record, _ = UploadByFilename("ready-video")
	if record.Error != "" {
		t.Fatalf("ready row error = %q, want cleared", record.Error)
	}

	if err := InsertUpload(&Upload{Filename: "failed-video", Title: "Failed", Username: "owner", Status: "processing"}); err != nil {
		t.Fatal(err)
	}
	FailUpload("failed-video", "conversion failed")
	ClearUploadError("failed-video")
	record, _ = UploadByFilename("failed-video")
	if record.Error != "conversion failed" || record.Status != "failed" {
		t.Fatalf("failed row = %+v, ClearUploadError must not hide a failed job's error", record)
	}
}
