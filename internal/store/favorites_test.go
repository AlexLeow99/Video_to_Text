package store

import (
	"path/filepath"
	"testing"
)

func TestFavoritesStoreLifecycleAndVisibility(t *testing.T) {
	if err := Init(filepath.Join(t.TempDir(), "favorites.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
			db = nil
		}
	})
	for _, u := range []*Upload{
		{Filename: "pub1", Title: "Public One", Username: "alice", Status: "ready", Progress: 100, Stage: "done", Published: true},
		{Filename: "pub2", Title: "Public Two", Username: "bob", Status: "ready", Progress: 100, Stage: "done", Published: true},
		{Filename: "hidden", Title: "Alice Draft", Username: "alice", Status: "ready", Progress: 100, Stage: "done"},
		{Filename: "proc", Title: "Processing", Username: "alice", Status: "processing", Progress: 40, Stage: "converting"},
	} {
		if err := InsertUpload(u); err != nil {
			t.Fatalf("insert %s: %v", u.Filename, err)
		}
	}
	if err := SetPublished("hidden", false); err != nil {
		t.Fatal(err)
	}

	// Adding is idempotent and keeps the original order; a repeated add must
	// not bump pub1 to the front.
	for _, action := range []struct {
		file string
		on   bool
	}{
		{"pub1", true},
		{"pub2", true},
		{"hidden", true},
		{"pub1", true},
	} {
		if err := SetFavorite(action.file, "alice", action.on); err != nil {
			t.Fatalf("SetFavorite(%s, %v): %v", action.file, action.on, err)
		}
	}
	filenames, err := ListFavoriteFilenames("alice")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"hidden", "pub2", "pub1"}
	if len(filenames) != len(want) {
		t.Fatalf("ListFavoriteFilenames = %v, want %v", filenames, want)
	}
	for i := range want {
		if filenames[i] != want[i] {
			t.Fatalf("ListFavoriteFilenames = %v, want %v", filenames, want)
		}
	}
	if ok, err := IsFavorite("pub1", "alice"); err != nil || !ok {
		t.Fatalf("IsFavorite(pub1, alice) = %v, %v", ok, err)
	}
	if ok, err := IsFavorite("pub1", "bob"); err != nil || ok {
		t.Fatalf("IsFavorite(pub1, bob) = %v, %v", ok, err)
	}
	if ok, err := IsFavorite("pub1", ""); err != nil || ok {
		t.Fatalf("empty viewer should not be favorited: %v, %v", ok, err)
	}

	// The owner sees their own ready unpublished video; processing and missing
	// videos never render in the list.
	if err := SetFavorite("proc", "alice", true); err != nil {
		t.Fatal(err)
	}
	if err := SetFavorite("missing", "alice", true); err != nil {
		t.Fatal(err)
	}
	visible, err := ListFavorites("alice")
	if err != nil {
		t.Fatal(err)
	}
	if len(visible) != 3 || visible[0].Filename != "hidden" || visible[1].Filename != "pub2" || visible[2].Filename != "pub1" {
		t.Fatalf("ListFavorites(alice) = %+v", visible)
	}
	if visible[0].Title != "Alice Draft" || visible[0].Username != "alice" {
		t.Fatalf("favorite list should include upload metadata: %+v", visible[0])
	}

	// Bob can favorite pub1, but another user's unpublished video is excluded
	// from his list even if a stale row exists; missing videos are excluded too.
	if err := SetFavorite("pub1", "bob", true); err != nil {
		t.Fatal(err)
	}
	if err := SetFavorite("hidden", "bob", true); err != nil {
		t.Fatal(err)
	}
	bobVisible, err := ListFavorites("bob")
	if err != nil {
		t.Fatal(err)
	}
	if len(bobVisible) != 1 || bobVisible[0].Filename != "pub1" {
		t.Fatalf("ListFavorites(bob) = %+v", bobVisible)
	}
	// A favorite added before unpublishing disappears once it is no longer
	// visible, but the owner still keeps it.
	if err := SetPublished("pub1", false); err != nil {
		t.Fatal(err)
	}
	if list, _ := ListFavorites("bob"); len(list) != 0 {
		t.Fatalf("unpublished video must disappear from another user's favorites: %+v", list)
	}
	if list, _ := ListFavorites("alice"); len(list) != 3 || list[0].Filename != "hidden" || list[1].Filename != "pub2" || list[2].Filename != "pub1" {
		t.Fatalf("owner should keep her unpublished video while public favorites remain: %+v", list)
	}

	// Removing is idempotent.
	if err := SetFavorite("pub2", "alice", false); err != nil {
		t.Fatal(err)
	}
	if err := SetFavorite("pub2", "alice", false); err != nil {
		t.Fatal(err)
	}
	if ok, _ := IsFavorite("pub2", "alice"); ok {
		t.Fatal("pub2 should be unfavorited")
	}
	if list, _ := ListFavorites("alice"); len(list) != 2 || list[0].Filename != "hidden" || list[1].Filename != "pub1" {
		t.Fatalf("ListFavorites(alice) after unfavorite = %+v", list)
	}

	// Missing uploads are filtered from the card list even before cleanup.
	DeleteUpload("pub1")
	if list, _ := ListFavorites("alice"); len(list) != 1 || list[0].Filename != "hidden" {
		t.Fatalf("deleted upload must not appear in favorites: %+v", list)
	}
	DeleteFavoritesFor("pub1")
	filenames, _ = ListFavoriteFilenames("alice")
	for _, name := range filenames {
		if name == "pub1" {
			t.Fatalf("DeleteFavoritesFor should remove pub1: %v", filenames)
		}
	}
	DeleteFavoritesFor("never-existed")
	if _, err := ListFavoriteFilenames(""); err != nil {
		t.Fatalf("empty username list: %v", err)
	}
	if list, err := ListFavorites(""); err != nil || len(list) != 0 {
		t.Fatalf("empty username favorites = %+v, %v", list, err)
	}
	if err := SetFavorite("", "alice", true); err == nil {
		t.Fatal("empty filename must be rejected")
	}
	if err := SetFavorite("pub2", "", true); err == nil {
		t.Fatal("empty username must be rejected")
	}
}
