package store

import (
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestCommentImagesPersistLegacyFallbackAndCleanup(t *testing.T) {
	if err := Init(filepath.Join(t.TempDir(), "comment-images.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
			db = nil
		}
	})
	base := "2026-12-30 03:00"
	parentImages := []CommentImage{
		{Thumb: "uploads/comments/a_thumb.jpg", Preview: "uploads/comments/a_preview.jpg", Original: "uploads/comments/a.jpg", Width: 2000, Height: 1200},
		{Thumb: "uploads/comments/b_thumb.png", Preview: "uploads/comments/b_preview.png", Original: "uploads/comments/b.png", Width: 600, Height: 400, Animated: true},
	}
	parent := &Comment{Filename: "v", Username: "alice", Content: "multi", Images: parentImages, CreatedAt: base}
	if err := InsertComment(parent); err != nil {
		t.Fatal(err)
	}
	if parent.Image != parentImages[0].Original {
		t.Fatalf("legacy image column = %q, want first original", parent.Image)
	}
	reply := &Comment{Filename: "v", Username: "bob", Content: "reply", Images: []CommentImage{
		{Thumb: "uploads/comments/r_thumb.jpg", Preview: "uploads/comments/r_preview.jpg", Original: "uploads/comments/r.jpg"},
	}, CreatedAt: base, ParentID: parent.ID}
	if err := InsertComment(reply); err != nil {
		t.Fatal(err)
	}
	legacy := &Comment{Filename: "v", Username: "carol", Content: "legacy", Image: "uploads/comments/legacy.png", CreatedAt: base}
	if err := InsertComment(legacy); err != nil {
		t.Fatal(err)
	}

	top, err := ListCommentsFor("v", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 2 {
		t.Fatalf("top-level comments = %d, want 2", len(top))
	}
	var loadedParent, loadedLegacy *Comment
	for i := range top {
		if top[i].ID == parent.ID {
			loadedParent = &top[i]
		}
		if top[i].ID == legacy.ID {
			loadedLegacy = &top[i]
		}
	}
	if loadedParent == nil || len(loadedParent.Images) != 2 || !reflect.DeepEqual(loadedParent.Images, parentImages) {
		t.Fatalf("parent images = %+v, want %+v", loadedParent, parentImages)
	}
	if len(loadedParent.Replies) != 1 || len(loadedParent.Replies[0].Images) != 1 {
		t.Fatalf("reply images were not persisted: %+v", loadedParent.Replies)
	}
	if loadedLegacy == nil || len(loadedLegacy.Images) != 1 {
		t.Fatalf("legacy fallback images = %+v, want one", loadedLegacy)
	}
	wantLegacy := CommentImage{Thumb: "uploads/comments/legacy.png", Preview: "uploads/comments/legacy.png", Original: "uploads/comments/legacy.png"}
	if loadedLegacy.Images[0] != wantLegacy {
		t.Fatalf("legacy fallback = %+v, want %+v", loadedLegacy.Images[0], wantLegacy)
	}

	// Startup migration lists only rows that still have no images JSON.
	pending, err := ListLegacyCommentImages()
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0].ID != legacy.ID || pending[0].Image != legacy.Image {
		t.Fatalf("legacy rows = %+v, want comment %d", pending, legacy.ID)
	}
	derived := []CommentImage{{Thumb: "uploads/comments/legacy_thumb.jpg", Preview: "uploads/comments/legacy_preview.jpg", Original: "uploads/comments/legacy.png", Width: 800, Height: 600}}
	if err := UpdateCommentImages(legacy.ID, derived); err != nil {
		t.Fatal(err)
	}
	pending, _ = ListLegacyCommentImages()
	if len(pending) != 0 {
		t.Fatalf("after migration legacy rows = %+v, want none", pending)
	}
	migrated, err := CommentByID("v", legacy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if migrated.Image != legacy.Image || !reflect.DeepEqual(migrated.Images, derived) {
		t.Fatalf("migrated comment = %+v", migrated)
	}

	// Deleting the tree returns every generated file and the unchanged original,
	// with no duplicates for legacy fallbacks.
	paths, deleted, err := DeleteCommentTree("v", parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 2 {
		t.Fatalf("deleted count = %d, want 2", deleted)
	}
	wantPaths := []string{
		"uploads/comments/r_thumb.jpg", "uploads/comments/r_preview.jpg", "uploads/comments/r.jpg",
		"uploads/comments/a_thumb.jpg", "uploads/comments/a_preview.jpg", "uploads/comments/a.jpg",
		"uploads/comments/b_thumb.png", "uploads/comments/b_preview.png", "uploads/comments/b.png",
	}
	sort.Strings(paths)
	sort.Strings(wantPaths)
	if !reflect.DeepEqual(paths, wantPaths) {
		t.Fatalf("deleted paths = %v, want %v", paths, wantPaths)
	}
	left := DeleteCommentsFor("v")
	wantLeft := []string{"uploads/comments/legacy.png", "uploads/comments/legacy_thumb.jpg", "uploads/comments/legacy_preview.jpg"}
	sort.Strings(left)
	sort.Strings(wantLeft)
	if !reflect.DeepEqual(left, wantLeft) {
		t.Fatalf("video cleanup paths = %v, want %v", left, wantLeft)
	}
	if CountComments("v") != 0 {
		t.Fatalf("comments left after video cleanup = %d", CountComments("v"))
	}
	// A legacy-only comment still returns its single path once.
	legacyOnly := &Comment{Filename: "v2", Username: "carol", Content: "legacy", Image: "uploads/comments/only.png", CreatedAt: base}
	if err := InsertComment(legacyOnly); err != nil {
		t.Fatal(err)
	}
	if got := DeleteCommentsFor("v2"); !reflect.DeepEqual(got, []string{"uploads/comments/only.png"}) {
		t.Fatalf("legacy cleanup paths = %v", got)
	}
}
