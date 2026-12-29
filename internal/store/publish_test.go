package store

import (
	"path/filepath"
	"testing"
)

func TestNewUploadsStayPrivateUntilPublished(t *testing.T) {
	if err := Init(filepath.Join(t.TempDir(), "publish.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
			db = nil
		}
	})

	// This is the shape the upload/YouTube handlers insert: processing and
	// Published zero.
	if err := InsertUpload(&Upload{
		Filename: "fresh", Title: "Fresh Upload", Username: "alice",
		Status: "processing", Progress: 0, Stage: "queued",
	}); err != nil {
		t.Fatal(err)
	}
	fresh, err := UploadByFilename("fresh")
	if err != nil || fresh == nil {
		t.Fatalf("load fresh: %v", err)
	}
	if fresh.Published {
		t.Fatal("a newly inserted upload must start unpublished")
	}
	if list, _ := ListUploads(""); len(list) != 0 {
		t.Fatalf("processing upload must not be publicly listed: %+v", list)
	}

	// Processing completion must not publish, even for a job that was already
	// in flight when an older version had pre-set Published=true.
	FinishUpload("fresh", "Finished Upload", 12, "Generated summary", "")
	fresh, _ = UploadByFilename("fresh")
	if fresh == nil || fresh.Status != "ready" || fresh.Progress != 100 || fresh.Stage != "done" {
		t.Fatalf("FinishUpload did not mark the job ready: %+v", fresh)
	}
	if fresh.Published {
		t.Fatal("FinishUpload must leave the upload unpublished for the owner to publish")
	}
	if list, _ := ListUploads(""); len(list) != 0 {
		t.Fatalf("finished private upload must not be publicly listed: %+v", list)
	}
	if err := InsertUpload(&Upload{
		Filename: "inflight", Title: "In-flight Upload", Username: "alice",
		Status: "processing", Progress: 10, Stage: "converting", Published: true,
	}); err != nil {
		t.Fatal(err)
	}
	FinishUpload("inflight", "In-flight Upload", 5, "", "")
	inflight, _ := UploadByFilename("inflight")
	if inflight == nil || inflight.Published {
		t.Fatalf("FinishUpload must also keep an in-flight pre-marked job private: %+v", inflight)
	}

	// Legacy/migrated rows can pass Published=true and remain public without
	// going through the processing pipeline.
	if err := InsertUpload(&Upload{
		Filename: "legacy", Title: "Legacy Published", Username: "bob",
		Status: "ready", Progress: 100, Stage: "done", Published: true,
	}); err != nil {
		t.Fatal(err)
	}
	public, _ := ListUploads("")
	if len(public) != 1 || public[0].Filename != "legacy" {
		t.Fatalf("only the explicitly published legacy row should be public: %+v", public)
	}
	if all, _ := UploadsByUser("alice"); len(all) != 2 {
		t.Fatalf("owner manage list must include both private uploads: %+v", all)
	}

	// The owner's explicit publish action is what makes it public; unpublishing
	// hides it again without touching the legacy row.
	if err := SetPublished("fresh", true); err != nil {
		t.Fatal(err)
	}
	public, _ = ListUploads("Finished")
	if len(public) != 1 || public[0].Filename != "fresh" {
		t.Fatalf("SetPublished(true) should make the finished upload public: %+v", public)
	}
	if err := SetPublished("fresh", false); err != nil {
		t.Fatal(err)
	}
	public, _ = ListUploads("")
	if len(public) != 1 || public[0].Filename != "legacy" {
		t.Fatalf("unpublishing should hide the upload again: %+v", public)
	}
}
