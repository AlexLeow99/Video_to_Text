package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// initFavoriteFolderTestDB opens a fresh database for one test and closes it
// afterwards, matching the cleanup style used by the other store tests.
func initFavoriteFolderTestDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "favorite-folders.db")
	if err := Init(path); err != nil {
		t.Fatalf("Init: %v", err)
	}
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
			db = nil
		}
	})
	return path
}

func insertFavoriteFolderTestUpload(t *testing.T, filename, title, owner, status string, published bool) {
	t.Helper()
	u := &Upload{
		Filename: filename, Title: title, Username: owner,
		Status: status, Progress: 100, Stage: "done", Published: published,
	}
	if status != "ready" && status != "" {
		u.Progress, u.Stage = 35, "converting"
	}
	if err := InsertUpload(u); err != nil {
		t.Fatalf("insert upload %s: %v", filename, err)
	}
}

func folderNames(folders []FavoriteFolder) []string {
	out := make([]string, 0, len(folders))
	for _, folder := range folders {
		out = append(out, folder.Name)
	}
	return out
}

func findFolderByName(t *testing.T, folders []FavoriteFolder, name string) FavoriteFolder {
	t.Helper()
	for _, folder := range folders {
		if folder.Name == name {
			return folder
		}
	}
	t.Fatalf("folder %q not found in %v", name, folderNames(folders))
	return FavoriteFolder{}
}

func TestDefaultFavoriteFolderIsIdempotentUniqueAndPromoted(t *testing.T) {
	initFavoriteFolderTestDB(t)

	if _, err := EnsureDefaultFolder(""); err == nil {
		t.Fatal("empty username must be rejected")
	}
	if _, err := EnsureDefaultFolder(" \t\n "); err == nil {
		t.Fatal("whitespace-only username must be rejected")
	}
	if folders, err := ListFavoriteFolders(""); err != nil || len(folders) != 0 {
		t.Fatalf("ListFavoriteFolders(empty) = %+v, %v; want empty", folders, err)
	}

	first, err := EnsureDefaultFolder("alice")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(alice): %v", err)
	}
	if first.ID <= 0 || first.Username != "alice" || first.Name != DefaultFavoriteFolderName {
		t.Fatalf("unexpected default folder: %+v", first)
	}
	if !first.IsDefault || first.DisplayName != DefaultFavoriteFolderName || first.CreatedAt == "" {
		t.Fatalf("default folder flags/timestamps missing: %+v", first)
	}
	second, err := EnsureDefaultFolder("alice")
	if err != nil {
		t.Fatalf("second EnsureDefaultFolder(alice): %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("EnsureDefaultFolder is not idempotent: first=%d second=%d", first.ID, second.ID)
	}
	folders, err := ListFavoriteFolders("alice")
	if err != nil {
		t.Fatalf("ListFavoriteFolders(alice): %v", err)
	}
	if len(folders) != 1 || folders[0].ID != first.ID || !folders[0].IsDefault {
		t.Fatalf("alice should have exactly one default folder, got %+v", folders)
	}
	// A stored username with surrounding whitespace resolves to the same user.
	if trimmed, err := ListFavoriteFolders("  alice  "); err != nil || len(trimmed) != 1 || trimmed[0].ID != first.ID {
		t.Fatalf("trimmed username lookup = %+v, %v", trimmed, err)
	}

	var defaultRows, totalRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM favorite_folders WHERE username = 'alice' AND is_default = 1`).Scan(&defaultRows); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM favorite_folders WHERE username = 'alice'`).Scan(&totalRows); err != nil {
		t.Fatal(err)
	}
	if defaultRows != 1 || totalRows != 1 {
		t.Fatalf("default folder rows = %d (total %d), want exactly one", defaultRows, totalRows)
	}
	// The schema itself enforces one default folder per user, so even a direct
	// insert cannot create a second default.
	if _, err := db.Exec(
		`INSERT INTO favorite_folders (username, name, is_default, created_at) VALUES (?,?,1,?)`,
		"alice", "Another default", "2024-01-01 00:00"); err == nil {
		t.Fatal("database must reject a second default folder for the same user")
	}

	// Concurrent lazy creation must still leave a single default folder. The
	// store uses a single SQLite connection, so callers queue behind each other.
	const workers = 8
	ids := make(chan int64, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			folder, err := EnsureDefaultFolder("concurrent")
			if err != nil {
				errs <- err
				return
			}
			ids <- folder.ID
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent EnsureDefaultFolder: %v", err)
	}
	var concurrentID int64
	got := 0
	for id := range ids {
		got++
		if concurrentID == 0 {
			concurrentID = id
		} else if id != concurrentID {
			t.Fatalf("concurrent EnsureDefaultFolder returned different ids: %d and %d", concurrentID, id)
		}
	}
	if got != workers || concurrentID <= 0 {
		t.Fatalf("concurrent EnsureDefaultFolder returned %d ids (first id %d)", got, concurrentID)
	}
	concurrentFolders, err := ListFavoriteFolders("concurrent")
	if err != nil {
		t.Fatalf("ListFavoriteFolders(concurrent): %v", err)
	}
	if len(concurrentFolders) != 1 || concurrentFolders[0].ID != concurrentID || !concurrentFolders[0].IsDefault {
		t.Fatalf("concurrent user should have one default folder, got %+v", concurrentFolders)
	}
	var concurrentDefaults int
	if err := db.QueryRow(`SELECT COUNT(*) FROM favorite_folders WHERE username = 'concurrent' AND is_default = 1`).Scan(&concurrentDefaults); err != nil {
		t.Fatal(err)
	}
	if concurrentDefaults != 1 {
		t.Fatalf("concurrent default folder rows = %d, want 1", concurrentDefaults)
	}

	// An older/imported row that already uses the reserved default name is
	// promoted in place instead of creating a second default folder. Legacy
	// favorites (folder_id 0) are then assigned to the promoted folder.
	result, err := db.Exec(
		`INSERT INTO favorite_folders (username, name, is_default, created_at) VALUES (?,?,0,?)`,
		"legacy", DefaultFavoriteFolderName, "2024-01-01 00:00")
	if err != nil {
		t.Fatalf("insert pre-existing reserved folder: %v", err)
	}
	preexistingID, _ := result.LastInsertId()
	if _, err := db.Exec(
		`INSERT INTO video_favorites (filename, username, created_at, folder_id) VALUES (?,?,?,?)`,
		"promoted-video", "legacy", "2024-01-01 00:00", preexistingID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`INSERT INTO video_favorites (filename, username, created_at, folder_id) VALUES (?,?,?,?)`,
		"legacy-video", "legacy", "2024-01-01 00:00", 0); err != nil {
		t.Fatal(err)
	}
	promoted, err := EnsureDefaultFolder("legacy")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(legacy): %v", err)
	}
	if promoted.ID != preexistingID || !promoted.IsDefault {
		t.Fatalf("expected existing reserved-name folder %d to be promoted, got %+v", preexistingID, promoted)
	}
	legacyFolders, err := ListFavoriteFolders("legacy")
	if err != nil {
		t.Fatalf("ListFavoriteFolders(legacy): %v", err)
	}
	if len(legacyFolders) != 1 || legacyFolders[0].ID != preexistingID || !legacyFolders[0].IsDefault {
		t.Fatalf("promoted user should have exactly one default folder, got %+v", legacyFolders)
	}
	assignments, err := ListFavoriteAssignments("legacy")
	if err != nil {
		t.Fatalf("ListFavoriteAssignments(legacy): %v", err)
	}
	if assignments["promoted-video"] != preexistingID || assignments["legacy-video"] != preexistingID {
		t.Fatalf("legacy assignments = %v, want both in promoted folder %d", assignments, preexistingID)
	}
	if again, err := EnsureDefaultFolder("legacy"); err != nil || again.ID != preexistingID {
		t.Fatalf("promoted default folder must stay stable: %+v, %v", again, err)
	}
	if legacyFolders, _ := ListFavoriteFolders("legacy"); len(legacyFolders) != 1 {
		t.Fatalf("promoting must not create a duplicate default folder: %+v", legacyFolders)
	}

	// A user who already has a custom folder (from an older release or import)
	// still gets a default folder lazily, and it is listed first even though its
	// id is higher than the pre-existing custom folder's id.
	if _, err := db.Exec(
		`INSERT INTO favorite_folders (username, name, is_default, created_at) VALUES (?,?,0,?)`,
		"oldcustom", "Old Custom", "2024-01-01 00:00"); err != nil {
		t.Fatalf("insert pre-existing custom folder: %v", err)
	}
	oldCustomFolders, err := ListFavoriteFolders("oldcustom")
	if err != nil {
		t.Fatalf("ListFavoriteFolders(oldcustom): %v", err)
	}
	if len(oldCustomFolders) != 2 || !oldCustomFolders[0].IsDefault || oldCustomFolders[0].Name != DefaultFavoriteFolderName {
		t.Fatalf("lazily created default must be listed first before a pre-existing custom folder: %+v", oldCustomFolders)
	}
	if oldCustomFolders[1].Name != "Old Custom" || oldCustomFolders[1].IsDefault {
		t.Fatalf("pre-existing custom folder should be preserved: %+v", oldCustomFolders)
	}
}

func TestFavoriteFoldersMigrateLegacySchemaRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-favorites.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	// The pre-folder schema: video_favorites has no folder_id column yet.
	if _, err := raw.Exec(`CREATE TABLE video_favorites (
		filename TEXT NOT NULL,
		username TEXT NOT NULL,
		created_at TEXT NOT NULL,
		PRIMARY KEY (filename, username))`); err != nil {
		t.Fatalf("create legacy favorites table: %v", err)
	}
	if _, err := raw.Exec(`INSERT INTO video_favorites (filename, username, created_at) VALUES (?,?,?)`,
		"old-video", "alice", "2024-01-01 00:00"); err != nil {
		t.Fatalf("insert legacy favorite: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}

	if err := Init(path); err != nil {
		t.Fatalf("Init over legacy db: %v", err)
	}
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
			db = nil
		}
	})

	// Init now backfills the default folder and the multi-folder membership
	// table for legacy favorites (not just the folder_id column), so the row is
	// already assigned to the default folder before any lazy entry point runs.
	var folderID int64
	if err := db.QueryRow(
		`SELECT folder_id FROM video_favorites WHERE filename = 'old-video' AND username = 'alice'`).Scan(&folderID); err != nil {
		t.Fatalf("read migrated column: %v", err)
	}
	var initDefaultID int64
	if err := db.QueryRow(
		`SELECT id FROM favorite_folders WHERE username = 'alice' AND is_default = 1`).Scan(&initDefaultID); err != nil {
		t.Fatalf("Init should create the default folder for users with favorites: %v", err)
	}
	if folderID != initDefaultID {
		t.Fatalf("Init backfill assigned folder_id %d, want default %d", folderID, initDefaultID)
	}
	var mapped int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM video_favorite_folders
		 WHERE filename = 'old-video' AND username = 'alice' AND folder_id = ?`, initDefaultID).Scan(&mapped); err != nil {
		t.Fatalf("read backfilled membership: %v", err)
	}
	if mapped != 1 {
		t.Fatalf("Init should backfill one membership in default %d, got %d", initDefaultID, mapped)
	}
	folders, err := ListFavoriteFolders("alice")
	if err != nil {
		t.Fatalf("ListFavoriteFolders(alice): %v", err)
	}
	if len(folders) != 1 || !folders[0].IsDefault {
		t.Fatalf("upgraded user should get one default folder, got %+v", folders)
	}
	if err := db.QueryRow(
		`SELECT folder_id FROM video_favorites WHERE filename = 'old-video' AND username = 'alice'`).Scan(&folderID); err != nil {
		t.Fatalf("read migrated folder id: %v", err)
	}
	if folderID != folders[0].ID {
		t.Fatalf("legacy favorite migrated to folder %d, want default %d", folderID, folders[0].ID)
	}
	assignments, err := ListFavoriteAssignments("alice")
	if err != nil {
		t.Fatalf("ListFavoriteAssignments(alice): %v", err)
	}
	if assignments["old-video"] != folders[0].ID {
		t.Fatalf("legacy assignment = %v, want default %d", assignments, folders[0].ID)
	}
	if ok, err := IsFavorite("old-video", "alice"); err != nil || !ok {
		t.Fatalf("legacy favorite should survive upgrade: %v, %v", ok, err)
	}
}

func TestFavoriteFolderCRUDLimitsAndNameValidation(t *testing.T) {
	initFavoriteFolderTestDB(t)

	if _, err := CreateFavoriteFolder("", "Study"); err == nil {
		t.Fatal("creating a folder for an empty username must be rejected")
	}
	if _, err := CreateFavoriteFolder("   ", "Study"); err == nil {
		t.Fatal("creating a folder for a whitespace username must be rejected")
	}

	defaultFolder, err := EnsureDefaultFolder("alice")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(alice): %v", err)
	}
	study, err := CreateFavoriteFolder("alice", "  Study  ")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Study): %v", err)
	}
	if study.ID <= defaultFolder.ID || study.Name != "Study" || study.DisplayName != "Study" || study.IsDefault || study.Username != "alice" || study.CreatedAt == "" {
		t.Fatalf("unexpected created folder: %+v", study)
	}
	music, err := CreateFavoriteFolder("alice", "Music")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Music): %v", err)
	}
	folders, err := ListFavoriteFolders("alice")
	if err != nil {
		t.Fatalf("ListFavoriteFolders(alice): %v", err)
	}
	if len(folders) != 3 {
		t.Fatalf("alice folders = %v, want 3", folderNames(folders))
	}
	if !folders[0].IsDefault || folders[0].ID != defaultFolder.ID {
		t.Fatalf("default folder must be listed first, got %+v", folders)
	}
	if findFolderByName(t, folders, "Study").ID != study.ID || findFolderByName(t, folders, "Music").ID != music.ID {
		t.Fatalf("created folders missing from list: %+v", folders)
	}
	// The schema's case-insensitive unique index backs up the application check.
	if _, err := db.Exec(
		`INSERT INTO favorite_folders (username, name, is_default, created_at) VALUES (?,?,0,?)`,
		"alice", "study", "2024-01-01 00:00"); err == nil {
		t.Fatal("database must reject duplicate folder names ignoring case")
	}

	// Duplicate names are rejected case-insensitively, after trimming, and the
	// reserved default name counts as taken.
	for _, name := range []string{"默认收藏夹", "study", "STUDY", "  Study  ", "mUsIc"} {
		if _, err := CreateFavoriteFolder("alice", name); !errors.Is(err, ErrFavoriteFolderExists) {
			t.Fatalf("CreateFavoriteFolder(alice, %q) = %v, want ErrFavoriteFolderExists", name, err)
		}
	}
	if folders, _ := ListFavoriteFolders("alice"); len(folders) != 3 {
		t.Fatalf("duplicate attempts must not create folders: %v", folderNames(folders))
	}

	// Rename trims and can keep the current name, but not another folder's name.
	if err := RenameFavoriteFolder("alice", study.ID, "  Study Notes "); err != nil {
		t.Fatalf("rename Study -> Study Notes: %v", err)
	}
	if err := RenameFavoriteFolder("alice", study.ID, "Study Notes"); err != nil {
		t.Fatalf("rename to the same name should be a no-op: %v", err)
	}
	if err := RenameFavoriteFolder("alice", music.ID, "study notes"); !errors.Is(err, ErrFavoriteFolderExists) {
		t.Fatalf("case-insensitive rename collision = %v, want ErrFavoriteFolderExists", err)
	}
	if err := RenameFavoriteFolder("alice", music.ID, "默认收藏夹"); !errors.Is(err, ErrFavoriteFolderExists) {
		t.Fatalf("rename to the reserved default name = %v, want ErrFavoriteFolderExists", err)
	}
	folders, _ = ListFavoriteFolders("alice")
	if got := findFolderByName(t, folders, "Study Notes"); got.ID != study.ID {
		t.Fatalf("renamed folder lookup = %+v", got)
	}
	if got := findFolderByName(t, folders, "Music"); got.ID != music.ID {
		t.Fatalf("failed renames must not alter the folder: %+v", got)
	}

	// The default folder is locked.
	if err := RenameFavoriteFolder("alice", defaultFolder.ID, "Renamed default"); !errors.Is(err, ErrFavoriteFolderDefault) {
		t.Fatalf("rename default = %v, want ErrFavoriteFolderDefault", err)
	}
	if err := DeleteFavoriteFolder("alice", defaultFolder.ID); !errors.Is(err, ErrFavoriteFolderDefault) {
		t.Fatalf("delete default = %v, want ErrFavoriteFolderDefault", err)
	}
	folders, _ = ListFavoriteFolders("alice")
	if len(folders) != 3 || folders[0].ID != defaultFolder.ID || !folders[0].IsDefault || folders[0].Name != DefaultFavoriteFolderName {
		t.Fatalf("default folder must survive rejected mutations: %+v", folders)
	}

	// Non-positive and unknown ids are "not found" for rename/delete.
	for _, id := range []int64{0, -1, 987654} {
		if err := RenameFavoriteFolder("alice", id, "Whatever"); !errors.Is(err, ErrFavoriteFolderNotFound) {
			t.Fatalf("rename folder id %d = %v, want ErrFavoriteFolderNotFound", id, err)
		}
		if err := DeleteFavoriteFolder("alice", id); !errors.Is(err, ErrFavoriteFolderNotFound) {
			t.Fatalf("delete folder id %d = %v, want ErrFavoriteFolderNotFound", id, err)
		}
	}

	// Folders are private to their owner, even when another user guesses the id.
	bobFolder, err := CreateFavoriteFolder("bob", "Bob Stuff")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(bob): %v", err)
	}
	if err := RenameFavoriteFolder("bob", study.ID, "Hijacked"); !errors.Is(err, ErrFavoriteFolderNotFound) {
		t.Fatalf("bob renaming alice's folder = %v, want ErrFavoriteFolderNotFound", err)
	}
	if err := DeleteFavoriteFolder("bob", study.ID); !errors.Is(err, ErrFavoriteFolderNotFound) {
		t.Fatalf("bob deleting alice's folder = %v, want ErrFavoriteFolderNotFound", err)
	}
	if err := RenameFavoriteFolder("alice", bobFolder.ID, "Hijacked"); !errors.Is(err, ErrFavoriteFolderNotFound) {
		t.Fatalf("alice renaming bob's folder = %v, want ErrFavoriteFolderNotFound", err)
	}
	if err := DeleteFavoriteFolder("alice", bobFolder.ID); !errors.Is(err, ErrFavoriteFolderNotFound) {
		t.Fatalf("alice deleting bob's folder = %v, want ErrFavoriteFolderNotFound", err)
	}
	if folders, _ := ListFavoriteFolders("alice"); len(folders) != 3 || findFolderByName(t, folders, "Study Notes").ID != study.ID {
		t.Fatalf("foreign mutations must not change alice's folders: %+v", folders)
	}
	if folders, _ := ListFavoriteFolders("bob"); len(folders) != 2 || findFolderByName(t, folders, "Bob Stuff").ID != bobFolder.ID {
		t.Fatalf("foreign mutations must not change bob's folders: %+v", folders)
	}
	// Names are unique per user, not globally, so Bob may reuse Alice's name.
	if _, err := CreateFavoriteFolder("bob", "Study Notes"); err != nil {
		t.Fatalf("another user should be able to reuse a folder name: %v", err)
	}

	// Boundary names are measured in runes after trimming surrounding space.
	validNames := []string{
		strings.Repeat("a", MaxFavoriteFolderNameRunes),
		strings.Repeat("藏", MaxFavoriteFolderNameRunes),
		"  " + strings.Repeat("b", MaxFavoriteFolderNameRunes) + "\t",
	}
	for _, name := range validNames {
		created, err := CreateFavoriteFolder("boundary", name)
		if err != nil {
			t.Fatalf("CreateFavoriteFolder(boundary, %q): %v", name, err)
		}
		if want := strings.TrimSpace(name); created.Name != want {
			t.Fatalf("stored name = %q, want trimmed %q", created.Name, want)
		}
	}
	if folders, _ := ListFavoriteFolders("boundary"); len(folders) != 4 || findFolderByName(t, folders, strings.Repeat("藏", MaxFavoriteFolderNameRunes)).ID == 0 {
		t.Fatalf("boundary user folders = %v, want default plus three max-length names", folderNames(folders))
	}
	invalidNames := []string{
		"",
		"   ",
		"\t\n",
		"bad\x00name",
		"line\nbreak",
		"tab\tinside",
		"bell\x07name",
		"del\x7fname",
		"ctrl\u0001name",
		strings.Repeat("x", MaxFavoriteFolderNameRunes+1),
		strings.Repeat("藏", MaxFavoriteFolderNameRunes+1),
	}
	for _, name := range invalidNames {
		if _, err := CreateFavoriteFolder("validator", name); !errors.Is(err, ErrFavoriteFolderName) {
			t.Fatalf("CreateFavoriteFolder(validator, %q) = %v, want ErrFavoriteFolderName", name, err)
		}
		if err := RenameFavoriteFolder("alice", music.ID, name); !errors.Is(err, ErrFavoriteFolderName) {
			t.Fatalf("RenameFavoriteFolder(alice, music, %q) = %v, want ErrFavoriteFolderName", name, err)
		}
	}
	if folders, _ := ListFavoriteFolders("validator"); len(folders) != 1 {
		t.Fatalf("invalid creates must not leave folders behind: %+v", folders)
	}
	if folders, _ := ListFavoriteFolders("alice"); findFolderByName(t, folders, "Music").ID != music.ID {
		t.Fatalf("invalid renames must not alter the folder: %+v", folders)
	}

	// The 20-folder cap counts the default folder: 19 custom folders fit, the
	// 20th custom folder is rejected. The limit is per user and frees up after
	// deleting a folder.
	limitDefault, err := EnsureDefaultFolder("limituser")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(limituser): %v", err)
	}
	created := make([]FavoriteFolder, 0, MaxFavoriteFolders-1)
	for i := 1; i < MaxFavoriteFolders; i++ {
		folder, err := CreateFavoriteFolder("limituser", fmt.Sprintf("limit-%02d", i))
		if err != nil {
			t.Fatalf("custom folder %d/%d: %v", i, MaxFavoriteFolders-1, err)
		}
		created = append(created, folder)
	}
	if _, err := CreateFavoriteFolder("limituser", "limit-overflow"); !errors.Is(err, ErrFavoriteFolderLimit) {
		t.Fatalf("folder over the limit = %v, want ErrFavoriteFolderLimit", err)
	}
	if folders, _ := ListFavoriteFolders("limituser"); len(folders) != MaxFavoriteFolders || folders[0].ID != limitDefault.ID {
		t.Fatalf("limit user folders = %d, want %d including default", len(folders), MaxFavoriteFolders)
	}
	if _, err := CreateFavoriteFolder("otheruser", "Not limited"); err != nil {
		t.Fatalf("another user must not inherit the limit: %v", err)
	}
	if err := DeleteFavoriteFolder("limituser", created[0].ID); err != nil {
		t.Fatalf("delete folder before re-creating: %v", err)
	}
	if _, err := CreateFavoriteFolder("limituser", "limit-after-delete"); err != nil {
		t.Fatalf("deleting a folder should free a slot: %v", err)
	}
	if folders, _ := ListFavoriteFolders("limituser"); len(folders) != MaxFavoriteFolders {
		t.Fatalf("limit user folders after refill = %d, want %d", len(folders), MaxFavoriteFolders)
	}

	// Deleting a custom folder removes only that folder.
	if err := DeleteFavoriteFolder("alice", music.ID); err != nil {
		t.Fatalf("DeleteFavoriteFolder(music): %v", err)
	}
	folders, _ = ListFavoriteFolders("alice")
	if len(folders) != 2 || folders[0].ID != defaultFolder.ID {
		t.Fatalf("alice folders after delete = %v", folderNames(folders))
	}
	for _, folder := range folders {
		if folder.ID == music.ID || folder.Name == "Music" {
			t.Fatalf("deleted folder still listed: %+v", folders)
		}
	}
	if err := DeleteFavoriteFolder("alice", music.ID); !errors.Is(err, ErrFavoriteFolderNotFound) {
		t.Fatalf("second delete = %v, want ErrFavoriteFolderNotFound", err)
	}
}

func TestFavoriteFolderAssignmentsMovesCountsAndCleanup(t *testing.T) {
	initFavoriteFolderTestDB(t)

	insertFavoriteFolderTestUpload(t, "v1", "Video One", "alice", "ready", true)
	insertFavoriteFolderTestUpload(t, "v2", "Video Two", "bob", "ready", true)
	insertFavoriteFolderTestUpload(t, "v3", "Video Three", "alice", "ready", true)
	insertFavoriteFolderTestUpload(t, "hidden", "Alice Draft", "alice", "ready", false)
	insertFavoriteFolderTestUpload(t, "proc", "Processing", "alice", "processing", false)
	if err := SetPublished("hidden", false); err != nil {
		t.Fatal(err)
	}

	aliceDefault, err := EnsureDefaultFolder("alice")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(alice): %v", err)
	}
	bobDefault, err := EnsureDefaultFolder("bob")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(bob): %v", err)
	}
	aliceStudy, err := CreateFavoriteFolder("alice", "Study")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(alice, Study): %v", err)
	}
	aliceMusic, err := CreateFavoriteFolder("alice", "Music")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(alice, Music): %v", err)
	}
	bobFolder, err := CreateFavoriteFolder("bob", "Bob Stuff")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(bob): %v", err)
	}

	if filenames, err := ListFavoriteFilenames("alice"); err != nil || len(filenames) != 0 {
		t.Fatalf("new user favorites = %v, %v", filenames, err)
	}
	if assignments, err := ListFavoriteAssignments("alice"); err != nil || len(assignments) != 0 {
		t.Fatalf("new user assignments = %v, %v", assignments, err)
	}
	if folderID, err := FavoriteFolderIDFor("v1", "alice"); err != nil || folderID != 0 {
		t.Fatalf("FavoriteFolderIDFor before favoriting = %d, %v", folderID, err)
	}
	if _, err := FavoriteFolderIDFor("", "alice"); err != nil {
		t.Fatalf("empty filename folder lookup: %v", err)
	}
	if folderID, err := FavoriteFolderIDFor("v1", ""); err != nil || folderID != 0 {
		t.Fatalf("empty username folder lookup = %d, %v", folderID, err)
	}
	if err := SetFavoriteInFolder("", "alice", true, nil); err == nil {
		t.Fatal("empty filename must be rejected")
	}
	if err := SetFavoriteInFolder("v1", "", true, nil); err == nil {
		t.Fatal("empty username must be rejected")
	}

	set := func(t *testing.T, filename, username string, folderID *int64) {
		t.Helper()
		if err := SetFavoriteInFolder(filename, username, true, folderID); err != nil {
			t.Fatalf("SetFavoriteInFolder(%s, %s, folder=%v): %v", filename, username, folderID, err)
		}
	}
	// Add favorites into explicit folders and into the default folder.
	set(t, "v1", "alice", &aliceStudy.ID)
	set(t, "v2", "alice", nil)
	set(t, "hidden", "alice", &aliceStudy.ID)
	set(t, "v3", "bob", &bobFolder.ID)
	set(t, "v1", "bob", nil)
	set(t, "v2", "bob", nil)
	if err := SetFavorite("v1", "carol", true); err != nil {
		t.Fatalf("SetFavorite(v1, carol): %v", err)
	}

	checkFolder := func(t *testing.T, filename, username string, want int64) {
		t.Helper()
		got, err := FavoriteFolderIDFor(filename, username)
		if err != nil || got != want {
			t.Fatalf("FavoriteFolderIDFor(%s, %s) = %d, %v; want %d", filename, username, got, err, want)
		}
	}
	checkFolder(t, "v1", "alice", aliceStudy.ID)
	checkFolder(t, "v2", "alice", aliceDefault.ID)
	checkFolder(t, "hidden", "alice", aliceStudy.ID)
	checkFolder(t, "v3", "bob", bobFolder.ID)
	checkFolder(t, "v1", "bob", bobDefault.ID)

	assignments, err := ListFavoriteAssignments("alice")
	if err != nil {
		t.Fatalf("ListFavoriteAssignments(alice): %v", err)
	}
	wantAssignments := map[string]int64{"v1": aliceStudy.ID, "v2": aliceDefault.ID, "hidden": aliceStudy.ID}
	if len(assignments) != len(wantAssignments) {
		t.Fatalf("alice assignments = %v, want %v", assignments, wantAssignments)
	}
	for filename, want := range wantAssignments {
		if assignments[filename] != want {
			t.Fatalf("assignment %s = %d, want %d (all: %v)", filename, assignments[filename], want, assignments)
		}
	}
	if assignments, _ := ListFavoriteAssignments(""); len(assignments) != 0 {
		t.Fatalf("empty username assignments = %v", assignments)
	}

	// Moving between folders keeps the favorite, its creation order and the
	// user-level favorite count.
	orderBefore, err := ListFavoriteFilenames("alice")
	if err != nil {
		t.Fatalf("ListFavoriteFilenames(alice): %v", err)
	}
	set(t, "v1", "alice", &aliceMusic.ID)
	checkFolder(t, "v1", "alice", aliceMusic.ID)
	if ok, err := IsFavorite("v1", "alice"); err != nil || !ok {
		t.Fatalf("moved favorite should stay favorited: %v, %v", ok, err)
	}
	orderAfter, _ := ListFavoriteFilenames("alice")
	if strings.Join(orderBefore, ",") != strings.Join(orderAfter, ",") {
		t.Fatalf("moving folders must not reorder favorites: before=%v after=%v", orderBefore, orderAfter)
	}
	if count, err := FavoriteCount("v1"); err != nil || count != 3 {
		t.Fatalf("FavoriteCount(v1) after move = %d, %v; want 3", count, err)
	}

	// The legacy SetFavorite call with no folder keeps an existing favorite in
	// its current custom folder and does not create a duplicate row.
	if err := SetFavorite("v1", "alice", true); err != nil {
		t.Fatalf("SetFavorite keep-folder: %v", err)
	}
	checkFolder(t, "v1", "alice", aliceMusic.ID)
	if count, _ := FavoriteCount("v1"); count != 3 {
		t.Fatalf("FavoriteCount(v1) after repeat = %d, want 3", count)
	}
	if names, _ := ListFavoriteFilenames("alice"); len(names) != 3 {
		t.Fatalf("repeat favorite must not duplicate rows: %v", names)
	}

	// An explicit default folder id moves the favorite back to the default.
	set(t, "v1", "alice", &aliceDefault.ID)
	checkFolder(t, "v1", "alice", aliceDefault.ID)
	set(t, "v1", "alice", &aliceMusic.ID)

	// Explicit folder ids must exist and belong to the caller. Failed moves
	// must leave both the favorite and its folder untouched.
	missingID := int64(987654)
	if err := SetFavoriteInFolder("v1", "alice", true, &missingID); !errors.Is(err, ErrFavoriteFolderNotFound) {
		t.Fatalf("favorite into unknown folder = %v, want ErrFavoriteFolderNotFound", err)
	}
	if err := SetFavoriteInFolder("v1", "alice", true, &bobFolder.ID); !errors.Is(err, ErrFavoriteFolderNotFound) {
		t.Fatalf("favorite into another user's folder = %v, want ErrFavoriteFolderNotFound", err)
	}
	if err := SetFavoriteInFolder("new-video", "alice", true, &bobFolder.ID); !errors.Is(err, ErrFavoriteFolderNotFound) {
		t.Fatalf("new favorite into another user's folder = %v, want ErrFavoriteFolderNotFound", err)
	}
	if ok, _ := IsFavorite("new-video", "alice"); ok {
		t.Fatal("failed favorite attempt must not create a favorite row")
	}
	checkFolder(t, "v1", "alice", aliceMusic.ID)
	if count, _ := FavoriteCount("v1"); count != 3 {
		t.Fatalf("failed moves must not change counts: %d", count)
	}
	// Even when removing a favorite, an explicit folder must still belong to
	// the caller; rejecting the request must not remove the favorite.
	if err := SetFavoriteInFolder("v1", "alice", false, &missingID); !errors.Is(err, ErrFavoriteFolderNotFound) {
		t.Fatalf("unfavorite with unknown folder = %v, want ErrFavoriteFolderNotFound", err)
	}
	if err := SetFavoriteInFolder("v1", "alice", false, &bobFolder.ID); !errors.Is(err, ErrFavoriteFolderNotFound) {
		t.Fatalf("unfavorite with another user's folder = %v, want ErrFavoriteFolderNotFound", err)
	}
	if ok, _ := IsFavorite("v1", "alice"); !ok {
		t.Fatal("rejected unfavorite must keep the favorite")
	}
	checkFolder(t, "v1", "alice", aliceMusic.ID)

	// Counts are distinct users across all folders, not rows or folders.
	if count, err := FavoriteCount("v1"); err != nil || count != 3 {
		t.Fatalf("FavoriteCount(v1) = %d, %v; want 3", count, err)
	}
	if count, _ := FavoriteCount("v2"); count != 2 {
		t.Fatalf("FavoriteCount(v2) = %d, want 2 (alice+bob)", count)
	}
	if count, _ := FavoriteCount("v3"); count != 1 {
		t.Fatalf("FavoriteCount(v3) = %d, want 1", count)
	}
	if count, _ := FavoriteCount("missing"); count != 0 {
		t.Fatalf("FavoriteCount(missing) = %d, want 0", count)
	}
	if count, err := FavoriteCount(""); err != nil || count != 0 {
		t.Fatalf("FavoriteCount(empty) = %d, %v; want 0", count, err)
	}
	counts, err := FavoriteCounts([]string{"v1", "v2", "v1", "missing", "", "hidden"})
	if err != nil {
		t.Fatalf("FavoriteCounts: %v", err)
	}
	if len(counts) != 3 || counts["v1"] != 3 || counts["v2"] != 2 || counts["hidden"] != 1 {
		t.Fatalf("FavoriteCounts = %v, want v1=3 v2=2 hidden=1 (missing/empty absent)", counts)
	}
	if counts, err := FavoriteCounts(nil); err != nil || len(counts) != 0 {
		t.Fatalf("FavoriteCounts(nil) = %v, %v", counts, err)
	}

	// Removing one user's favorite does not affect other users' rows or counts.
	if err := SetFavoriteInFolder("v1", "alice", false, nil); err != nil {
		t.Fatalf("unfavorite v1 for alice: %v", err)
	}
	if ok, _ := IsFavorite("v1", "alice"); ok {
		t.Fatal("alice should have unfavorited v1")
	}
	if ok, _ := IsFavorite("v1", "bob"); !ok {
		t.Fatal("bob's favorite must survive alice's unfavorite")
	}
	if ok, _ := IsFavorite("v1", "carol"); !ok {
		t.Fatal("carol's favorite must survive alice's unfavorite")
	}
	if count, _ := FavoriteCount("v1"); count != 2 {
		t.Fatalf("FavoriteCount(v1) after alice unfavorite = %d, want 2", count)
	}
	if filenames, _ := ListFavoriteFilenames("alice"); strings.Contains(strings.Join(filenames, ","), "v1") {
		t.Fatalf("alice favorites should not include v1: %v", filenames)
	}
	if names, _ := ListFavoriteFilenames("bob"); !strings.Contains(strings.Join(names, ","), "v1") {
		t.Fatalf("bob favorites should still include v1: %v", names)
	}

	// Re-add v1 for alice in Study, then delete Study. Its favorites (including
	// the owner's unpublished preview) move to the default folder and remain
	// favorited; another user's folders and favorites are untouched.
	set(t, "v1", "alice", &aliceStudy.ID)
	if err := DeleteFavoriteFolder("alice", aliceStudy.ID); err != nil {
		t.Fatalf("DeleteFavoriteFolder(alice, Study): %v", err)
	}
	checkFolder(t, "v1", "alice", aliceDefault.ID)
	checkFolder(t, "hidden", "alice", aliceDefault.ID)
	for _, filename := range []string{"v1", "hidden"} {
		if ok, err := IsFavorite(filename, "alice"); err != nil || !ok {
			t.Fatalf("%s should stay favorited after folder delete: %v, %v", filename, ok, err)
		}
	}
	assignments, _ = ListFavoriteAssignments("alice")
	if len(assignments) != 3 || assignments["v1"] != aliceDefault.ID || assignments["v2"] != aliceDefault.ID || assignments["hidden"] != aliceDefault.ID {
		t.Fatalf("assignments after folder delete = %v, want all in default %d", assignments, aliceDefault.ID)
	}
	if folders, _ := ListFavoriteFolders("alice"); len(folders) != 2 {
		t.Fatalf("alice should have default + Music left: %v", folderNames(folders))
	}
	checkFolder(t, "v3", "bob", bobFolder.ID)
	checkFolder(t, "v1", "bob", bobDefault.ID)
	checkFolder(t, "v2", "bob", bobDefault.ID)
	if folders, _ := ListFavoriteFolders("bob"); len(folders) != 2 || findFolderByName(t, folders, "Bob Stuff").ID != bobFolder.ID {
		t.Fatalf("bob's folders must survive alice's folder delete: %+v", folders)
	}
	if count, _ := FavoriteCount("v1"); count != 3 {
		t.Fatalf("FavoriteCount(v1) after folder delete = %d, want 3", count)
	}
	if count, _ := FavoriteCount("hidden"); count != 1 {
		t.Fatalf("FavoriteCount(hidden) after folder delete = %d, want 1", count)
	}

	// The favorites page list still contains every visible favorite after the
	// move: published v1/v2 plus the owner's own ready unpublished preview.
	visible, err := ListFavorites("alice")
	if err != nil {
		t.Fatalf("ListFavorites(alice): %v", err)
	}
	visibleNames := make([]string, 0, len(visible))
	for _, item := range visible {
		visibleNames = append(visibleNames, item.Filename)
	}
	for _, want := range []string{"v1", "v2", "hidden"} {
		if !strings.Contains(strings.Join(visibleNames, ","), want) {
			t.Fatalf("ListFavorites(alice) = %v, missing %s", visibleNames, want)
		}
	}
	if len(visible) != 3 {
		t.Fatalf("ListFavorites(alice) = %v, want 3 visible favorites", visibleNames)
	}

	// Deleting the other custom folder (empty) is fine and leaves the default.
	if err := DeleteFavoriteFolder("alice", aliceMusic.ID); err != nil {
		t.Fatalf("DeleteFavoriteFolder(alice, Music): %v", err)
	}
	folders, _ := ListFavoriteFolders("alice")
	if len(folders) != 1 || folders[0].ID != aliceDefault.ID || !folders[0].IsDefault {
		t.Fatalf("alice folders after deleting Music = %+v", folders)
	}
}

func TestFavoriteFolderMigrationMovesZeroInvalidAndForeignRows(t *testing.T) {
	initFavoriteFolderTestDB(t)

	insertFavoriteFolderTestUpload(t, "zero", "Zero", "alice", "ready", true)
	insertFavoriteFolderTestUpload(t, "invalid", "Invalid", "alice", "ready", true)
	insertFavoriteFolderTestUpload(t, "foreign", "Foreign", "alice", "ready", true)
	insertFavoriteFolderTestUpload(t, "valid", "Valid", "alice", "ready", true)

	aliceDefault, err := EnsureDefaultFolder("alice")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(alice): %v", err)
	}
	bobDefault, err := EnsureDefaultFolder("bob")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(bob): %v", err)
	}
	aliceStudy, err := CreateFavoriteFolder("alice", "Study")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(alice, Study): %v", err)
	}
	bobFolder, err := CreateFavoriteFolder("bob", "Bob Stuff")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(bob): %v", err)
	}

	insertLegacy := func(t *testing.T, filename, username string, folderID int64) {
		t.Helper()
		if _, err := db.Exec(
			`INSERT INTO video_favorites (filename, username, created_at, folder_id) VALUES (?,?,?,?)`,
			filename, username, "2024-01-01 00:00", folderID); err != nil {
			t.Fatalf("insert legacy favorite %s/%s: %v", username, filename, err)
		}
	}
	// Alice: zero, dangling, and a folder id owned by Bob must all move to her
	// default; a row already in her own custom folder must stay put.
	insertLegacy(t, "zero", "alice", 0)
	insertLegacy(t, "invalid", "alice", 999999)
	insertLegacy(t, "foreign", "alice", bobFolder.ID)
	insertLegacy(t, "valid", "alice", aliceStudy.ID)
	// Bob: zero and a folder id owned by Alice move to his default; his own
	// folder assignment is preserved.
	insertLegacy(t, "bob-zero", "bob", 0)
	insertLegacy(t, "bob-foreign", "bob", aliceStudy.ID)
	insertLegacy(t, "bob-valid", "bob", bobFolder.ID)

	if _, err := EnsureDefaultFolder("alice"); err != nil {
		t.Fatalf("EnsureDefaultFolder(alice) migration: %v", err)
	}
	aliceAssignments, err := ListFavoriteAssignments("alice")
	if err != nil {
		t.Fatalf("ListFavoriteAssignments(alice): %v", err)
	}
	wantAlice := map[string]int64{
		"zero": aliceDefault.ID, "invalid": aliceDefault.ID,
		"foreign": aliceDefault.ID, "valid": aliceStudy.ID,
	}
	if len(aliceAssignments) != len(wantAlice) {
		t.Fatalf("alice assignments = %v, want %v", aliceAssignments, wantAlice)
	}
	for filename, want := range wantAlice {
		if aliceAssignments[filename] != want {
			t.Fatalf("alice assignment %s = %d, want %d (all: %v)", filename, aliceAssignments[filename], want, aliceAssignments)
		}
	}

	if _, err := EnsureDefaultFolder("bob"); err != nil {
		t.Fatalf("EnsureDefaultFolder(bob) migration: %v", err)
	}
	bobAssignments, err := ListFavoriteAssignments("bob")
	if err != nil {
		t.Fatalf("ListFavoriteAssignments(bob): %v", err)
	}
	wantBob := map[string]int64{
		"bob-zero": bobDefault.ID, "bob-foreign": bobDefault.ID, "bob-valid": bobFolder.ID,
	}
	if len(bobAssignments) != len(wantBob) {
		t.Fatalf("bob assignments = %v, want %v", bobAssignments, wantBob)
	}
	for filename, want := range wantBob {
		if bobAssignments[filename] != want {
			t.Fatalf("bob assignment %s = %d, want %d (all: %v)", filename, bobAssignments[filename], want, bobAssignments)
		}
	}

	// Nothing was deleted by migration and no folder was created or removed.
	for _, filename := range []string{"zero", "invalid", "foreign", "valid"} {
		if ok, err := IsFavorite(filename, "alice"); err != nil || !ok {
			t.Fatalf("%s should remain favorited after migration: %v, %v", filename, ok, err)
		}
	}
	if folders, _ := ListFavoriteFolders("alice"); len(folders) != 2 || findFolderByName(t, folders, "Study").ID != aliceStudy.ID {
		t.Fatalf("alice folders after migration = %+v", folders)
	}
	if folders, _ := ListFavoriteFolders("bob"); len(folders) != 2 || findFolderByName(t, folders, "Bob Stuff").ID != bobFolder.ID {
		t.Fatalf("bob folders after migration = %+v", folders)
	}

	// The lazy entry points (list, folder id, assignments, set favorite) also
	// migrate legacy rows for a user that has never opened a folder endpoint.
	insertLegacy(t, "lazy-video", "lazy", 0)
	if _, err := db.Exec(
		`INSERT INTO video_favorites (filename, username, created_at, folder_id) VALUES (?,?,?,?)`,
		"lazy-stale", "lazy", "2024-01-01 00:00", bobFolder.ID); err != nil {
		t.Fatal(err)
	}
	lazyFolders, err := ListFavoriteFolders("lazy")
	if err != nil {
		t.Fatalf("ListFavoriteFolders(lazy): %v", err)
	}
	if len(lazyFolders) != 1 || !lazyFolders[0].IsDefault {
		t.Fatalf("lazy user default folder = %+v", lazyFolders)
	}
	lazyAssignments, err := ListFavoriteAssignments("lazy")
	if err != nil {
		t.Fatalf("ListFavoriteAssignments(lazy): %v", err)
	}
	if lazyAssignments["lazy-video"] != lazyFolders[0].ID || lazyAssignments["lazy-stale"] != lazyFolders[0].ID {
		t.Fatalf("lazy user assignments = %v, want both in default %d", lazyAssignments, lazyFolders[0].ID)
	}
}
