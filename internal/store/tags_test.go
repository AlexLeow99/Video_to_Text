package store

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestUpdateTagsPersistsAndSearchFindsTags(t *testing.T) {
	if err := Init(filepath.Join(t.TempDir(), "tags.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
			db = nil
		}
	})
	if err := InsertUpload(&Upload{Filename: "tagged", Title: "Tagged", Username: "alice", Status: "ready", Progress: 100, Stage: "done", Published: true}); err != nil {
		t.Fatal(err)
	}
	UpdateTags("tagged", []string{"#Music Video", "PumpIt", "music video", "", "C++"})
	got, err := UploadByFilename("tagged")
	if err != nil || got == nil {
		t.Fatalf("load tagged upload: %+v err=%v", got, err)
	}
	want := []string{"Music Video", "PumpIt", "C++"}
	if !reflect.DeepEqual(got.Tags, want) {
		t.Fatalf("stored tags = %#v, want %#v", got.Tags, want)
	}
	found, err := ListUploads("C++")
	if err != nil || len(found) != 1 || found[0].Filename != "tagged" {
		t.Fatalf("search by tag failed: %+v err=%v", found, err)
	}
	UpdateTags("tagged", nil)
	got, _ = UploadByFilename("tagged")
	if got == nil || len(got.Tags) != 0 {
		t.Fatalf("clearing tags failed: %+v", got)
	}
}
