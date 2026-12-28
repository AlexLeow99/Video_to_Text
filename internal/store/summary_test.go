package store

import (
	"path/filepath"
	"testing"
)

func TestSummaryCustomFlag(t *testing.T) {
	if err := Init(filepath.Join(t.TempDir(), "summary.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
			db = nil
		}
	})
	if err := InsertUpload(&Upload{
		Filename: "v", Title: "Video", Username: "owner", Date: "2026-12-29 03:00",
		Status: "ready", Progress: 100, Stage: "done",
	}); err != nil {
		t.Fatal(err)
	}
	record, err := UploadByFilename("v")
	if err != nil || record == nil {
		t.Fatalf("load upload: %v", err)
	}
	if record.SummaryCustom {
		t.Fatal("new uploads must default to non-custom summary")
	}
	UpdateSummaryWithSource("v", "Hand-written intro", "English", true)
	record, _ = UploadByFilename("v")
	if record.Summarize != "Hand-written intro" || !record.SummaryCustom {
		t.Fatalf("custom summary not saved: %+v", record)
	}
	UpdateSummaryWithSource("v", "", "English", true)
	record, _ = UploadByFilename("v")
	if record.SummaryCustom || record.Summarize != "" {
		t.Fatalf("empty description should clear the custom flag: %+v", record)
	}
	UpdateSummaryWithSource("v", "Hand-written intro", "English", true)
	UpdateSummary("v", "AI overview", "English")
	record, _ = UploadByFilename("v")
	if record.SummaryCustom || record.Summarize != "AI overview" {
		t.Fatalf("AI summary should clear the custom flag: %+v", record)
	}
	UpdateSummaryWithSource("v", "Hand-written intro", "English", true)
	FinishUpload("v", "Video", 5, "Fresh AI overview", "")
	record, _ = UploadByFilename("v")
	if record.SummaryCustom || record.Summarize != "Fresh AI overview" {
		t.Fatalf("finished AI generation should clear the custom flag: %+v", record)
	}
}
