package store

import (
	"strings"
	"testing"
)

func uploadFilenames(uploads []Upload) []string {
	out := make([]string, 0, len(uploads))
	for _, upload := range uploads {
		out = append(out, upload.Filename)
	}
	return out
}

func TestWatchLaterStoreLifecycleIdempotencyAndVisibility(t *testing.T) {
	initFavoriteFolderTestDB(t)

	insertFavoriteFolderTestUpload(t, "pub1", "Public One", "alice", "ready", true)
	insertFavoriteFolderTestUpload(t, "pub2", "Public Two", "bob", "ready", true)
	insertFavoriteFolderTestUpload(t, "hidden", "Alice Draft", "alice", "ready", false)
	insertFavoriteFolderTestUpload(t, "proc", "Processing", "alice", "processing", false)
	insertFavoriteFolderTestUpload(t, "failed", "Failed Video", "bob", "failed", false)
	if err := SetPublished("hidden", false); err != nil {
		t.Fatal(err)
	}

	// Bad arguments are rejected, while empty lookups simply report "not saved".
	for _, tc := range []struct {
		filename, username string
		saved              bool
	}{
		{"", "alice", true},
		{"pub1", "", true},
		{"", "", false},
	} {
		if err := SetWatchLater(tc.filename, tc.username, tc.saved); err == nil {
			t.Fatalf("SetWatchLater(%q, %q, %v) should fail", tc.filename, tc.username, tc.saved)
		}
	}
	for _, tc := range []struct{ filename, username string }{
		{"", "alice"}, {"pub1", ""}, {"", ""},
	} {
		if saved, err := IsWatchLater(tc.filename, tc.username); err != nil || saved {
			t.Fatalf("IsWatchLater(%q, %q) = %v, %v; want false, nil", tc.filename, tc.username, saved, err)
		}
	}
	if names, err := ListWatchLaterFilenames(""); err != nil || len(names) != 0 {
		t.Fatalf("ListWatchLaterFilenames(empty) = %v, %v; want empty", names, err)
	}
	if items, err := ListWatchLater(""); err != nil || len(items) != 0 {
		t.Fatalf("ListWatchLater(empty) = %+v, %v; want empty", items, err)
	}

	// Alice saves a mix of visible, hidden, non-ready and nonexistent videos.
	// Adding pub1 again must be idempotent and keep its original list position.
	for _, filename := range []string{"pub1", "pub2", "hidden", "proc", "missing", "failed", "pub1"} {
		if err := SetWatchLater(filename, "alice", true); err != nil {
			t.Fatalf("SetWatchLater(%s, alice, true): %v", filename, err)
		}
	}
	var pub1Rows int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM video_watch_later WHERE filename = 'pub1' AND username = 'alice'`).Scan(&pub1Rows); err != nil {
		t.Fatal(err)
	}
	if pub1Rows != 1 {
		t.Fatalf("pub1 rows for alice = %d, want 1", pub1Rows)
	}
	// A repeat save must not refresh created_at (the ON CONFLICT DO NOTHING
	// branch keeps the original row), which is what keeps the sort position.
	if _, err := db.Exec(
		`UPDATE video_watch_later SET created_at = '2020-01-01 00:00' WHERE filename = 'pub1' AND username = 'alice'`); err != nil {
		t.Fatal(err)
	}
	if err := SetWatchLater("pub1", "alice", true); err != nil {
		t.Fatalf("repeat SetWatchLater(pub1, alice): %v", err)
	}
	var createdAt string
	if err := db.QueryRow(
		`SELECT created_at FROM video_watch_later WHERE filename = 'pub1' AND username = 'alice'`).Scan(&createdAt); err != nil {
		t.Fatal(err)
	}
	if createdAt != "2020-01-01 00:00" {
		t.Fatalf("repeat save changed created_at to %q, want original timestamp", createdAt)
	}

	// The raw filename list keeps every row, newest first. pub1 has the oldest
	// timestamp, so it sorts last even though it was re-added at the end.
	filenames, err := ListWatchLaterFilenames("alice")
	if err != nil {
		t.Fatalf("ListWatchLaterFilenames(alice): %v", err)
	}
	wantFilenames := []string{"failed", "missing", "proc", "hidden", "pub2", "pub1"}
	if strings.Join(filenames, ",") != strings.Join(wantFilenames, ",") {
		t.Fatalf("ListWatchLaterFilenames(alice) = %v, want %v", filenames, wantFilenames)
	}
	if saved, err := IsWatchLater("pub1", "alice"); err != nil || !saved {
		t.Fatalf("IsWatchLater(pub1, alice) = %v, %v; want true", saved, err)
	}
	if saved, err := IsWatchLater("pub1", "bob"); err != nil || saved {
		t.Fatalf("IsWatchLater(pub1, bob) = %v, %v; want false", saved, err)
	}
	if saved, err := IsWatchLater("pub1", ""); err != nil || saved {
		t.Fatalf("empty viewer watch later = %v, %v; want false", saved, err)
	}
	if saved, err := IsWatchLater("hidden", "bob"); err != nil || saved {
		t.Fatalf("bob should not have alice's hidden video saved: %v, %v", saved, err)
	}

	// The rendered list only contains ready videos visible to the user: public
	// videos, the owner's own ready unpublished preview, and never processing,
	// failed, missing, or other users' unpublished videos.
	visible, err := ListWatchLater("alice")
	if err != nil {
		t.Fatalf("ListWatchLater(alice): %v", err)
	}
	if got := strings.Join(uploadFilenames(visible), ","); got != "hidden,pub2,pub1" {
		t.Fatalf("ListWatchLater(alice) = %v, want hidden,pub2,pub1", uploadFilenames(visible))
	}
	if visible[0].Title != "Alice Draft" || visible[0].Username != "alice" {
		t.Fatalf("watch later list should include upload metadata: %+v", visible[0])
	}

	// Bob saves some of the same videos; lists and rows stay scoped per user.
	for _, filename := range []string{"pub1", "hidden", "pub2", "failed"} {
		if err := SetWatchLater(filename, "bob", true); err != nil {
			t.Fatalf("SetWatchLater(%s, bob, true): %v", filename, err)
		}
	}
	bobFilenames, err := ListWatchLaterFilenames("bob")
	if err != nil {
		t.Fatalf("ListWatchLaterFilenames(bob): %v", err)
	}
	if got := strings.Join(bobFilenames, ","); got != "failed,pub2,hidden,pub1" {
		t.Fatalf("ListWatchLaterFilenames(bob) = %v, want failed,pub2,hidden,pub1", bobFilenames)
	}
	bobVisible, err := ListWatchLater("bob")
	if err != nil {
		t.Fatalf("ListWatchLater(bob): %v", err)
	}
	// hidden belongs to alice and is unpublished, so Bob never sees it. Bob
	// does see pub1 (public) and his own pub2.
	if got := strings.Join(uploadFilenames(bobVisible), ","); got != "pub2,pub1" {
		t.Fatalf("ListWatchLater(bob) = %v, want pub2,pub1", uploadFilenames(bobVisible))
	}
	if names, _ := ListWatchLater("alice"); len(names) != 3 {
		t.Fatalf("bob's saves must not appear in alice's list: %v", uploadFilenames(names))
	}

	// Unpublishing pub1 removes it from Bob's list while its row remains; the
	// owner Alice keeps her own unpublished previews.
	if err := SetPublished("pub1", false); err != nil {
		t.Fatal(err)
	}
	bobVisible, _ = ListWatchLater("bob")
	if got := strings.Join(uploadFilenames(bobVisible), ","); got != "pub2" {
		t.Fatalf("ListWatchLater(bob) after unpublish = %v, want pub2", uploadFilenames(bobVisible))
	}
	bobFilenames, _ = ListWatchLaterFilenames("bob")
	if !strings.Contains(strings.Join(bobFilenames, ","), "pub1") {
		t.Fatalf("raw bob list should keep the pub1 row until removed: %v", bobFilenames)
	}
	aliceVisible, _ := ListWatchLater("alice")
	if got := strings.Join(uploadFilenames(aliceVisible), ","); got != "hidden,pub2,pub1" {
		t.Fatalf("owner list after unpublish = %v, want hidden,pub2,pub1", uploadFilenames(aliceVisible))
	}
	// Republish pub1 so the rest of the test can check that unrelated rows for
	// Bob survive Alice's removals and video-deletion cleanup.
	if err := SetPublished("pub1", true); err != nil {
		t.Fatal(err)
	}

	// Removing a video is per-user and idempotent.
	if err := SetWatchLater("pub1", "alice", false); err != nil {
		t.Fatalf("unfavorite pub1 for alice: %v", err)
	}
	if err := SetWatchLater("pub1", "alice", false); err != nil {
		t.Fatalf("repeat remove pub1 for alice: %v", err)
	}
	if saved, _ := IsWatchLater("pub1", "alice"); saved {
		t.Fatal("pub1 should be removed for alice")
	}
	if saved, _ := IsWatchLater("pub1", "bob"); !saved {
		t.Fatal("alice removing pub1 must not remove bob's row")
	}
	if names, _ := ListWatchLaterFilenames("alice"); strings.Contains(strings.Join(names, ","), "pub1") {
		t.Fatalf("alice's raw list should not contain pub1: %v", names)
	}
	aliceVisible, _ = ListWatchLater("alice")
	if got := strings.Join(uploadFilenames(aliceVisible), ","); got != "hidden,pub2" {
		t.Fatalf("ListWatchLater(alice) after remove = %v, want hidden,pub2", uploadFilenames(aliceVisible))
	}

	// Remove bob's hidden row (which he can never see) as well, then check
	// missing upload rows are filtered but kept until video cleanup runs.
	if err := SetWatchLater("hidden", "bob", false); err != nil {
		t.Fatalf("remove bob's hidden row: %v", err)
	}
	bobFilenames, _ = ListWatchLaterFilenames("bob")
	if got := strings.Join(bobFilenames, ","); got != "failed,pub2,pub1" {
		t.Fatalf("bob raw list after remove = %v, want failed,pub2,pub1", bobFilenames)
	}

	// Simulate the caller deleting the upload but not yet cleaning up rows.
	DeleteUpload("pub2")
	bobVisible, _ = ListWatchLater("bob")
	if got := strings.Join(uploadFilenames(bobVisible), ","); got != "pub1" {
		t.Fatalf("missing uploads must not render in watch later; bob should only see pub1, got %v", uploadFilenames(bobVisible))
	}
	bobFilenames, _ = ListWatchLaterFilenames("bob")
	if !strings.Contains(strings.Join(bobFilenames, ","), "pub2") {
		t.Fatalf("raw rows remain until DeleteWatchLaterFor: %v", bobFilenames)
	}
	aliceVisible, _ = ListWatchLater("alice")
	if got := strings.Join(uploadFilenames(aliceVisible), ","); got != "hidden" {
		t.Fatalf("alice visible list after pub2 delete = %v, want hidden", uploadFilenames(aliceVisible))
	}

	// Video-deletion cleanup removes rows for every user but leaves other
	// videos' rows intact. It is safe to call for unknown filenames.
	DeleteWatchLaterFor("pub2")
	if names, _ := ListWatchLaterFilenames("bob"); strings.Contains(strings.Join(names, ","), "pub2") {
		t.Fatalf("DeleteWatchLaterFor(pub2) should clear bob's row: %v", names)
	}
	if names, _ := ListWatchLaterFilenames("alice"); strings.Contains(strings.Join(names, ","), "pub2") {
		t.Fatalf("DeleteWatchLaterFor(pub2) should clear alice's row: %v", names)
	}
	DeleteWatchLaterFor("never-existed")

	// Deleting alice's hidden video leaves bob's pub1 row untouched; alice's
	// hidden row is filtered immediately and removed by the cleanup helper.
	DeleteUpload("hidden")
	if visible, _ := ListWatchLater("alice"); len(visible) != 0 {
		t.Fatalf("alice's list should be empty after deleting hidden: %v", uploadFilenames(visible))
	}
	if saved, _ := IsWatchLater("hidden", "alice"); !saved {
		t.Fatal("raw hidden row should remain until cleanup")
	}
	DeleteWatchLaterFor("hidden")
	if saved, _ := IsWatchLater("hidden", "alice"); saved {
		t.Fatal("DeleteWatchLaterFor(hidden) should clear alice's row")
	}
	if saved, err := IsWatchLater("pub1", "bob"); err != nil || !saved {
		t.Fatalf("deleting alice's videos must not clear bob's pub1 row: %v, %v", saved, err)
	}
	bobVisible, _ = ListWatchLater("bob")
	if got := strings.Join(uploadFilenames(bobVisible), ","); got != "pub1" {
		t.Fatalf("bob's visible list should still contain pub1: %v", uploadFilenames(bobVisible))
	}
}
