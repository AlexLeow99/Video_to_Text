package store

import (
	"database/sql"
	"errors"
	"reflect"
	"testing"
)

// Helpers for the multi-folder favorites membership tests.

func favoriteMembershipRowsForTest(t *testing.T, folderID int64) int {
	t.Helper()
	var count int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM video_favorite_folders WHERE folder_id = ?`, folderID).Scan(&count); err != nil {
		t.Fatalf("count memberships for folder %d: %v", folderID, err)
	}
	return count
}

func favoriteMembershipRowsForFavoriteForTest(t *testing.T, filename string) int {
	t.Helper()
	var count int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM video_favorite_folders WHERE filename = ?`, filename).Scan(&count); err != nil {
		t.Fatalf("count memberships for %s: %v", filename, err)
	}
	return count
}

func favoriteMembershipRowsForUserFavoriteForTest(t *testing.T, username, filename string) int {
	t.Helper()
	var count int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM video_favorite_folders WHERE username = ? AND filename = ?`,
		username, filename).Scan(&count); err != nil {
		t.Fatalf("count memberships for %s/%s: %v", username, filename, err)
	}
	return count
}

func requireFavoriteFolderIDsForTest(t *testing.T, filename, username string, want []int64) {
	t.Helper()
	got, err := FavoriteFolderIDsFor(filename, username)
	if err != nil {
		t.Fatalf("FavoriteFolderIDsFor(%s, %s): %v", filename, username, err)
	}
	if got == nil {
		t.Fatalf("FavoriteFolderIDsFor(%s, %s) returned a nil slice, want %v", filename, username, want)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("FavoriteFolderIDsFor(%s, %s) = %v, want %v", filename, username, got, want)
	}
}

func requireFavoritePrimaryForTest(t *testing.T, filename, username string, want int64) {
	t.Helper()
	got, err := FavoriteFolderIDFor(filename, username)
	if err != nil {
		t.Fatalf("FavoriteFolderIDFor(%s, %s): %v", filename, username, err)
	}
	if got != want {
		t.Fatalf("FavoriteFolderIDFor(%s, %s) = %d, want primary %d", filename, username, got, want)
	}
}

func requireFavoriteFolderIDColumnForTest(t *testing.T, filename, username string, want int64) {
	t.Helper()
	var got int64
	if err := db.QueryRow(
		`SELECT folder_id FROM video_favorites WHERE filename = ? AND username = ?`,
		filename, username).Scan(&got); err != nil {
		t.Fatalf("read folder_id for %s/%s: %v", username, filename, err)
	}
	if got != want {
		t.Fatalf("video_favorites.folder_id for %s/%s = %d, want primary %d", username, filename, got, want)
	}
}

func requireFavoriteMembershipMapForTest(t *testing.T, username string, want map[string][]int64) {
	t.Helper()
	got, err := ListFavoriteFolderAssignments(username)
	if err != nil {
		t.Fatalf("ListFavoriteFolderAssignments(%s): %v", username, err)
	}
	if got == nil {
		t.Fatalf("ListFavoriteFolderAssignments(%s) returned nil map", username)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ListFavoriteFolderAssignments(%s) = %v, want %v", username, got, want)
	}
}

func requireFavoritePrimaryMapForTest(t *testing.T, username string, want map[string]int64) {
	t.Helper()
	got, err := ListFavoriteAssignments(username)
	if err != nil {
		t.Fatalf("ListFavoriteAssignments(%s): %v", username, err)
	}
	if got == nil {
		t.Fatalf("ListFavoriteAssignments(%s) returned nil map", username)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ListFavoriteAssignments(%s) = %v, want %v", username, got, want)
	}
}

// TestFavoriteMultiFolderMembershipsLifecycleAndDistinctCounts covers the core
// multi-folder behavior: a favorite can belong to several folders, removing one
// membership keeps the others, removing the last unfavorites, and the public
// favorite count stays one per distinct user regardless of folder memberships.
func TestFavoriteMultiFolderMembershipsLifecycleAndDistinctCounts(t *testing.T) {
	initFavoriteFolderTestDB(t)
	insertFavoriteFolderTestUpload(t, "v1", "Video One", "alice", "ready", true)
	insertFavoriteFolderTestUpload(t, "v2", "Video Two", "alice", "ready", true)

	aliceDefault, err := EnsureDefaultFolder("alice")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(alice): %v", err)
	}
	if _, err := EnsureDefaultFolder("bob"); err != nil {
		t.Fatalf("EnsureDefaultFolder(bob): %v", err)
	}
	study, err := CreateFavoriteFolder("alice", "Study")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Study): %v", err)
	}
	music, err := CreateFavoriteFolder("alice", "Music")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Music): %v", err)
	}
	bobFolder, err := CreateFavoriteFolder("bob", "Bob Stuff")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(bob): %v", err)
	}

	// Empty states are non-nil slices/maps so JSON renders [] and {} rather
	// than null for clients.
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{})
	requireFavoritePrimaryForTest(t, "v1", "alice", 0)
	requireFavoriteMembershipMapForTest(t, "alice", map[string][]int64{})
	requireFavoritePrimaryMapForTest(t, "alice", map[string]int64{})
	requireFavoriteMembershipMapForTest(t, "", map[string][]int64{})
	requireFavoritePrimaryMapForTest(t, "", map[string]int64{})
	requireFavoriteFolderIDsForTest(t, "v1", "", []int64{})
	requireFavoriteFolderIDsForTest(t, "", "alice", []int64{})
	requireFavoritePrimaryForTest(t, "", "alice", 0)
	requireFavoritePrimaryForTest(t, "v1", "", 0)

	// Saving one video into two folders at once: duplicates in the request are
	// ignored and request order does not decide the primary folder.
	if err := SetFavoriteInFolders("v1", "alice", true, []int64{music.ID, study.ID, music.ID}); err != nil {
		t.Fatalf("SetFavoriteInFolders(v1 -> Study, Music): %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{study.ID, music.ID})
	requireFavoritePrimaryForTest(t, "v1", "alice", study.ID)
	requireFavoriteFolderIDColumnForTest(t, "v1", "alice", study.ID)
	requireFavoriteMembershipMapForTest(t, "alice", map[string][]int64{"v1": {study.ID, music.ID}})
	requireFavoritePrimaryMapForTest(t, "alice", map[string]int64{"v1": study.ID})
	if ok, err := IsFavorite("v1", "alice"); err != nil || !ok {
		t.Fatalf("IsFavorite(v1, alice) = %v, %v; want true", ok, err)
	}

	// Each folder counts the membership once; the favorite count stays one
	// distinct user even though two membership rows exist.
	if got := favoriteMembershipRowsForTest(t, study.ID); got != 1 {
		t.Fatalf("Study memberships = %d, want 1 (v1 once)", got)
	}
	if got := favoriteMembershipRowsForTest(t, music.ID); got != 1 {
		t.Fatalf("Music memberships = %d, want 1 (v1 once)", got)
	}
	if count, err := FavoriteCount("v1"); err != nil || count != 1 {
		t.Fatalf("FavoriteCount(v1) = %d, %v; want 1 distinct user despite two folders", count, err)
	}
	if counts, err := FavoriteCounts([]string{"v1", "v2"}); err != nil || counts["v1"] != 1 || counts["v2"] != 0 {
		t.Fatalf("FavoriteCounts = %v, %v; want v1=1 and v2 absent/zero", counts, err)
	}
	// Lists still contain each favorited video exactly once.
	visible, err := ListFavorites("alice")
	if err != nil {
		t.Fatalf("ListFavorites(alice): %v", err)
	}
	if len(visible) != 1 || visible[0].Filename != "v1" {
		t.Fatalf("ListFavorites(alice) = %+v, want only v1 once", visible)
	}
	names, err := ListFavoriteFilenames("alice")
	if err != nil {
		t.Fatalf("ListFavoriteFilenames(alice): %v", err)
	}
	if !reflect.DeepEqual(names, []string{"v1"}) {
		t.Fatalf("ListFavoriteFilenames(alice) = %v, want [v1] once", names)
	}

	// Another user favoriting the same video makes the distinct-user count 2,
	// without changing Alice's memberships.
	if err := SetFavoriteInFolders("v1", "bob", true, []int64{bobFolder.ID}); err != nil {
		t.Fatalf("SetFavoriteInFolders(bob v1 -> Bob Stuff): %v", err)
	}
	if count, _ := FavoriteCount("v1"); count != 2 {
		t.Fatalf("FavoriteCount(v1) after bob = %d, want 2", count)
	}
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{study.ID, music.ID})
	requireFavoriteFolderIDsForTest(t, "v1", "bob", []int64{bobFolder.ID})
	requireFavoriteMembershipMapForTest(t, "bob", map[string][]int64{"v1": {bobFolder.ID}})

	// Removing one membership keeps the favorite and the remaining folder.
	if err := SetFavoriteInFolders("v1", "alice", true, []int64{music.ID}); err != nil {
		t.Fatalf("SetFavoriteInFolders(v1 -> Music only): %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{music.ID})
	requireFavoritePrimaryForTest(t, "v1", "alice", music.ID)
	requireFavoriteFolderIDColumnForTest(t, "v1", "alice", music.ID)
	requireFavoriteMembershipMapForTest(t, "alice", map[string][]int64{"v1": {music.ID}})
	requireFavoritePrimaryMapForTest(t, "alice", map[string]int64{"v1": music.ID})
	if ok, _ := IsFavorite("v1", "alice"); !ok {
		t.Fatal("v1 must stay favorited while at least one membership remains")
	}
	if got := favoriteMembershipRowsForTest(t, study.ID); got != 0 {
		t.Fatalf("Study memberships after removal = %d, want 0", got)
	}
	if got := favoriteMembershipRowsForTest(t, music.ID); got != 1 {
		t.Fatalf("Music memberships after removal = %d, want 1", got)
	}
	if count, _ := FavoriteCount("v1"); count != 2 {
		t.Fatalf("FavoriteCount(v1) after removing one membership = %d, want 2 (alice+bob)", count)
	}

	// Adding the default folder alongside custom folders makes the default the
	// primary (it is pinned first in display order) without dropping others.
	if err := SetFavoriteInFolders("v1", "alice", true, []int64{study.ID, aliceDefault.ID, music.ID}); err != nil {
		t.Fatalf("SetFavoriteInFolders(v1 -> default, Study, Music): %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{aliceDefault.ID, study.ID, music.ID})
	requireFavoritePrimaryForTest(t, "v1", "alice", aliceDefault.ID)
	requireFavoriteFolderIDColumnForTest(t, "v1", "alice", aliceDefault.ID)
	requireFavoriteMembershipMapForTest(t, "alice", map[string][]int64{"v1": {aliceDefault.ID, study.ID, music.ID}})
	requireFavoritePrimaryMapForTest(t, "alice", map[string]int64{"v1": aliceDefault.ID})
	if got := favoriteMembershipRowsForTest(t, aliceDefault.ID); got != 1 {
		t.Fatalf("default folder memberships = %d, want 1 (v1)", got)
	}
	if got := favoriteMembershipRowsForTest(t, study.ID); got != 1 {
		t.Fatalf("Study memberships after re-add = %d, want 1", got)
	}
	if got := favoriteMembershipRowsForTest(t, music.ID); got != 1 {
		t.Fatalf("Music memberships after re-add = %d, want 1", got)
	}
	if count, _ := FavoriteCount("v1"); count != 2 {
		t.Fatalf("FavoriteCount(v1) with three memberships = %d, want 2 distinct users", count)
	}

	// Removing the favorite (no folder list) deletes every membership for that
	// user and the favorite row, leaving other users untouched.
	if err := SetFavoriteInFolders("v1", "alice", false, nil); err != nil {
		t.Fatalf("SetFavoriteInFolders(v1 alice false): %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{})
	requireFavoritePrimaryForTest(t, "v1", "alice", 0)
	requireFavoriteMembershipMapForTest(t, "alice", map[string][]int64{})
	requireFavoritePrimaryMapForTest(t, "alice", map[string]int64{})
	if ok, _ := IsFavorite("v1", "alice"); ok {
		t.Fatal("v1 should be unfavorited for alice")
	}
	if got := favoriteMembershipRowsForFavoriteForTest(t, "v1"); got != 1 {
		t.Fatalf("memberships for v1 after alice unfavorite = %d, want only bob's 1", got)
	}
	if count, _ := FavoriteCount("v1"); count != 1 {
		t.Fatalf("FavoriteCount(v1) after alice unfavorite = %d, want 1 (bob only)", count)
	}
	requireFavoriteFolderIDsForTest(t, "v1", "bob", []int64{bobFolder.ID})
	if ok, _ := IsFavorite("v1", "bob"); !ok {
		t.Fatal("bob's favorite must survive alice's unfavorite")
	}

	// Unfavoriting is idempotent and works for rows that never existed.
	if err := SetFavoriteInFolders("v1", "alice", false, nil); err != nil {
		t.Fatalf("repeat unfavorite: %v", err)
	}
	if err := SetFavoriteInFolders("never-favorited", "alice", false, nil); err != nil {
		t.Fatalf("unfavorite missing row: %v", err)
	}
	// Empty identifiers are rejected for writes.
	if err := SetFavoriteInFolders("", "alice", true, []int64{study.ID}); err == nil {
		t.Fatal("empty filename must be rejected")
	}
	if err := SetFavoriteInFolders("v2", "", true, []int64{study.ID}); err == nil {
		t.Fatal("empty username must be rejected")
	}
}

// TestFavoriteMembershipLegacyCompatibilityAndPrimaryFolder checks the legacy
// single-folder entry points on top of the membership table, including move
// semantics, keep semantics, display-order primary selection and reorder.
func TestFavoriteMembershipLegacyCompatibilityAndPrimaryFolder(t *testing.T) {
	initFavoriteFolderTestDB(t)
	insertFavoriteFolderTestUpload(t, "v1", "Video One", "alice", "ready", true)
	insertFavoriteFolderTestUpload(t, "v2", "Video Two", "alice", "ready", true)
	insertFavoriteFolderTestUpload(t, "v3", "Video Three", "alice", "ready", true)

	aliceDefault, err := EnsureDefaultFolder("alice")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(alice): %v", err)
	}
	bobDefault, err := EnsureDefaultFolder("bob")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(bob): %v", err)
	}
	study, err := CreateFavoriteFolder("alice", "Study")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Study): %v", err)
	}
	music, err := CreateFavoriteFolder("alice", "Music")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Music): %v", err)
	}
	books, err := CreateFavoriteFolder("alice", "Books")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Books): %v", err)
	}

	// Legacy SetFavorite adds a new favorite to the default folder.
	if err := SetFavorite("v1", "alice", true); err != nil {
		t.Fatalf("SetFavorite(v1): %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{aliceDefault.ID})
	requireFavoritePrimaryForTest(t, "v1", "alice", aliceDefault.ID)

	// Legacy no-folder call keeps existing memberships, including multi-folder.
	if err := SetFavoriteInFolders("v1", "alice", true, []int64{study.ID, music.ID}); err != nil {
		t.Fatalf("SetFavoriteInFolders(v1 -> Study, Music): %v", err)
	}
	if err := SetFavorite("v1", "alice", true); err != nil {
		t.Fatalf("SetFavorite keep-memberships: %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{study.ID, music.ID})
	requireFavoritePrimaryForTest(t, "v1", "alice", study.ID)
	// A zero folder pointer behaves like the legacy "no explicit folder" call.
	zero := int64(0)
	if err := SetFavoriteInFolder("v1", "alice", true, &zero); err != nil {
		t.Fatalf("SetFavoriteInFolder zero folder: %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{study.ID, music.ID})

	// Legacy explicit folder_id replaces memberships with exactly that folder.
	if err := SetFavoriteInFolder("v1", "alice", true, &music.ID); err != nil {
		t.Fatalf("SetFavoriteInFolder(v1 -> Music): %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{music.ID})
	requireFavoritePrimaryForTest(t, "v1", "alice", music.ID)
	requireFavoriteFolderIDColumnForTest(t, "v1", "alice", music.ID)
	requireFavoriteMembershipMapForTest(t, "alice", map[string][]int64{"v1": {music.ID}})

	// Primary is chosen by folder display order, not request order.
	if err := SetFavoriteInFolders("v2", "alice", true, []int64{music.ID, study.ID, books.ID}); err != nil {
		t.Fatalf("SetFavoriteInFolders(v2 -> Music, Study, Books): %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "v2", "alice", []int64{study.ID, music.ID, books.ID})
	requireFavoritePrimaryForTest(t, "v2", "alice", study.ID)
	requireFavoriteFolderIDColumnForTest(t, "v2", "alice", study.ID)

	// Reordering custom folders changes display order and therefore the primary
	// folder for multi-folder favorites; memberships themselves are unchanged.
	if err := ReorderFavoriteFolders("alice", []int64{music.ID, books.ID, study.ID}); err != nil {
		t.Fatalf("ReorderFavoriteFolders(alice): %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "v2", "alice", []int64{music.ID, books.ID, study.ID})
	requireFavoritePrimaryForTest(t, "v2", "alice", music.ID)
	requireFavoriteFolderIDColumnForTest(t, "v2", "alice", music.ID)
	requireFavoriteMembershipMapForTest(t, "alice", map[string][]int64{
		"v1": {music.ID},
		"v2": {music.ID, books.ID, study.ID},
	})
	requireFavoritePrimaryMapForTest(t, "alice", map[string]int64{
		"v1": music.ID,
		"v2": music.ID,
	})

	// A favorite that includes the default folder is always primary in it,
	// even when the default folder is requested last.
	if err := SetFavoriteInFolders("v2", "alice", true, []int64{study.ID, aliceDefault.ID, music.ID}); err != nil {
		t.Fatalf("SetFavoriteInFolders(v2 -> Study, default, Music): %v", err)
	}
	// Current custom order: Music (1), Books (2), Study (3); default is pinned.
	requireFavoriteFolderIDsForTest(t, "v2", "alice", []int64{aliceDefault.ID, music.ID, study.ID})
	requireFavoritePrimaryForTest(t, "v2", "alice", aliceDefault.ID)
	requireFavoriteFolderIDColumnForTest(t, "v2", "alice", aliceDefault.ID)

	// Legacy removal still validates an explicit folder id first, and a
	// rejected removal must leave every membership intact.
	missing := int64(987654)
	if err := SetFavoriteInFolder("v2", "alice", false, &missing); !errors.Is(err, ErrFavoriteFolderNotFound) {
		t.Fatalf("unfavorite with unknown folder = %v, want ErrFavoriteFolderNotFound", err)
	}
	if err := SetFavoriteInFolder("v2", "alice", false, &bobDefault.ID); !errors.Is(err, ErrFavoriteFolderNotFound) {
		t.Fatalf("unfavorite with foreign folder = %v, want ErrFavoriteFolderNotFound", err)
	}
	requireFavoriteFolderIDsForTest(t, "v2", "alice", []int64{aliceDefault.ID, music.ID, study.ID})
	if ok, _ := IsFavorite("v2", "alice"); !ok {
		t.Fatal("rejected unfavorite must keep the favorite")
	}

	// A valid explicit folder id on removal unfavorites everywhere (legacy
	// behavior deleted the favorite row, so no membership may survive).
	if err := SetFavoriteInFolder("v2", "alice", false, &study.ID); err != nil {
		t.Fatalf("unfavorite v2 with explicit folder: %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "v2", "alice", []int64{})
	if ok, _ := IsFavorite("v2", "alice"); ok {
		t.Fatal("explicit-folder unfavorite must remove the favorite everywhere")
	}
	if got := favoriteMembershipRowsForFavoriteForTest(t, "v2"); got != 0 {
		t.Fatalf("v2 membership rows after unfavorite = %d, want 0", got)
	}

	// Duplicate ids collapse to one membership.
	if err := SetFavoriteInFolders("v3", "alice", true, []int64{study.ID, study.ID, study.ID}); err != nil {
		t.Fatalf("SetFavoriteInFolders(v3 duplicates): %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "v3", "alice", []int64{study.ID})
	if got := favoriteMembershipRowsForFavoriteForTest(t, "v3"); got != 1 {
		t.Fatalf("v3 membership rows after duplicate request = %d, want 1", got)
	}
}

// TestFavoriteFolderDeleteMovesMembershipsAndKeepsOthers checks that deleting a
// custom folder moves only its own memberships to the default folder: no
// duplicates when the favorite is already there, other custom memberships stay,
// and other users are untouched.
func TestFavoriteFolderDeleteMovesMembershipsAndKeepsOthers(t *testing.T) {
	initFavoriteFolderTestDB(t)
	for _, filename := range []string{"v1", "v2", "v3", "v4", "v5", "v6"} {
		insertFavoriteFolderTestUpload(t, filename, "Video "+filename, "alice", "ready", true)
	}

	aliceDefault, err := EnsureDefaultFolder("alice")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(alice): %v", err)
	}
	bobDefault, err := EnsureDefaultFolder("bob")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(bob): %v", err)
	}
	study, err := CreateFavoriteFolder("alice", "Study")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Study): %v", err)
	}
	music, err := CreateFavoriteFolder("alice", "Music")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Music): %v", err)
	}
	books, err := CreateFavoriteFolder("alice", "Books")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Books): %v", err)
	}
	bobFolder, err := CreateFavoriteFolder("bob", "Bob Stuff")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(bob): %v", err)
	}

	set := func(t *testing.T, filename, username string, folderIDs ...int64) {
		t.Helper()
		if err := SetFavoriteInFolders(filename, username, true, folderIDs); err != nil {
			t.Fatalf("SetFavoriteInFolders(%s, %s, %v): %v", filename, username, folderIDs, err)
		}
	}

	// Alice's memberships cover every interesting shape:
	//   v1: Study + Music        (deleted folder is primary; another custom stays)
	//   v2: Study + default      (already in default -> no duplicate)
	//   v3: Study only           (moves to default, stays favorited)
	//   v4: Music + default      (not in Study -> untouched)
	//   v5: Study + default + Music (already in default and another custom)
	//   v6: Books only           (not in Study -> untouched)
	// Bob: v1 in his custom folder; v2 in his default + custom folder.
	set(t, "v1", "alice", study.ID, music.ID)
	set(t, "v2", "alice", study.ID, aliceDefault.ID)
	set(t, "v3", "alice", study.ID)
	set(t, "v4", "alice", music.ID, aliceDefault.ID)
	set(t, "v5", "alice", study.ID, aliceDefault.ID, music.ID)
	set(t, "v6", "alice", books.ID)
	set(t, "v1", "bob", bobFolder.ID)
	set(t, "v2", "bob", bobDefault.ID, bobFolder.ID)

	if count, _ := FavoriteCount("v1"); count != 2 {
		t.Fatalf("FavoriteCount(v1) before delete = %d, want 2 distinct users", count)
	}

	if err := DeleteFavoriteFolder("alice", study.ID); err != nil {
		t.Fatalf("DeleteFavoriteFolder(Study): %v", err)
	}

	// v1 keeps Music and gains the default membership; the default folder is
	// pinned first, so it becomes the primary.
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{aliceDefault.ID, music.ID})
	requireFavoritePrimaryForTest(t, "v1", "alice", aliceDefault.ID)
	// v2 was already in the default folder -> a single default membership.
	requireFavoriteFolderIDsForTest(t, "v2", "alice", []int64{aliceDefault.ID})
	// v3 moved from the deleted folder to the default folder.
	requireFavoriteFolderIDsForTest(t, "v3", "alice", []int64{aliceDefault.ID})
	// v4 and v6 are unaffected by the delete.
	requireFavoriteFolderIDsForTest(t, "v4", "alice", []int64{aliceDefault.ID, music.ID})
	requireFavoriteFolderIDsForTest(t, "v5", "alice", []int64{aliceDefault.ID, music.ID})
	requireFavoriteFolderIDsForTest(t, "v6", "alice", []int64{books.ID})
	for _, filename := range []string{"v1", "v2", "v3", "v4", "v5"} {
		requireFavoriteFolderIDColumnForTest(t, filename, "alice", aliceDefault.ID)
		if ok, _ := IsFavorite(filename, "alice"); !ok {
			t.Fatalf("%s should stay favorited after its folder was deleted", filename)
		}
	}
	requireFavoriteFolderIDColumnForTest(t, "v6", "alice", books.ID)
	requireFavoriteMembershipMapForTest(t, "alice", map[string][]int64{
		"v1": {aliceDefault.ID, music.ID},
		"v2": {aliceDefault.ID},
		"v3": {aliceDefault.ID},
		"v4": {aliceDefault.ID, music.ID},
		"v5": {aliceDefault.ID, music.ID},
		"v6": {books.ID},
	})
	requireFavoritePrimaryMapForTest(t, "alice", map[string]int64{
		"v1": aliceDefault.ID,
		"v2": aliceDefault.ID,
		"v3": aliceDefault.ID,
		"v4": aliceDefault.ID,
		"v5": aliceDefault.ID,
		"v6": books.ID,
	})

	// No membership points at the deleted folder, and no favorite gained a
	// duplicate default membership.
	if got := favoriteMembershipRowsForTest(t, study.ID); got != 0 {
		t.Fatalf("memberships for deleted Study = %d, want 0", got)
	}
	var duplicateDefaults int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM (
		   SELECT filename, username FROM video_favorite_folders
		   WHERE folder_id = ? GROUP BY filename, username HAVING COUNT(*) > 1)`,
		aliceDefault.ID).Scan(&duplicateDefaults); err != nil {
		t.Fatalf("check duplicate default memberships: %v", err)
	}
	if duplicateDefaults != 0 {
		t.Fatalf("duplicate default memberships found: %d", duplicateDefaults)
	}
	// Membership counts per folder: default has v1..v5, Music has v1,v4,v5,
	// Books has v6. A video in multiple folders counts once in each.
	if got := favoriteMembershipRowsForTest(t, aliceDefault.ID); got != 5 {
		t.Fatalf("default memberships after delete = %d, want 5", got)
	}
	if got := favoriteMembershipRowsForTest(t, music.ID); got != 3 {
		t.Fatalf("Music memberships after delete = %d, want 3", got)
	}
	if got := favoriteMembershipRowsForTest(t, books.ID); got != 1 {
		t.Fatalf("Books memberships after delete = %d, want 1", got)
	}
	// The favorite count still counts distinct users, not memberships: v1 has
	// only Alice (2 memberships) and Bob (1) => 2.
	if count, _ := FavoriteCount("v1"); count != 2 {
		t.Fatalf("FavoriteCount(v1) after folder delete = %d, want 2 distinct users", count)
	}
	if count, _ := FavoriteCount("v2"); count != 2 {
		t.Fatalf("FavoriteCount(v2) after folder delete = %d, want 2 distinct users", count)
	}

	// Bob's folders and memberships survive Alice's folder deletion.
	requireFavoriteFolderIDsForTest(t, "v1", "bob", []int64{bobFolder.ID})
	requireFavoriteFolderIDsForTest(t, "v2", "bob", []int64{bobDefault.ID, bobFolder.ID})
	requireFavoritePrimaryForTest(t, "v2", "bob", bobDefault.ID)
	requireFavoriteMembershipMapForTest(t, "bob", map[string][]int64{
		"v1": {bobFolder.ID},
		"v2": {bobDefault.ID, bobFolder.ID},
	})
	if folders, err := ListFavoriteFolders("bob"); err != nil || len(folders) != 2 || findFolderByName(t, folders, "Bob Stuff").ID != bobFolder.ID {
		t.Fatalf("bob folders after alice folder delete = %+v, %v", folders, err)
	}
	if folders, _ := ListFavoriteFolders("alice"); len(folders) != 3 {
		t.Fatalf("alice folders after deleting Study = %v, want default + Music + Books", folderNames(folders))
	}

	// Deleting Music moves v1/v4/v5's Music memberships to the default folder,
	// which they already have: no duplicates, Books membership for v6 remains.
	if err := DeleteFavoriteFolder("alice", music.ID); err != nil {
		t.Fatalf("DeleteFavoriteFolder(Music): %v", err)
	}
	for _, filename := range []string{"v1", "v2", "v3", "v4", "v5"} {
		requireFavoriteFolderIDsForTest(t, filename, "alice", []int64{aliceDefault.ID})
	}
	requireFavoriteFolderIDsForTest(t, "v6", "alice", []int64{books.ID})
	if got := favoriteMembershipRowsForTest(t, aliceDefault.ID); got != 5 {
		t.Fatalf("default memberships after deleting Music = %d, want 5", got)
	}
	if got := favoriteMembershipRowsForTest(t, music.ID); got != 0 {
		t.Fatalf("memberships for deleted Music = %d, want 0", got)
	}

	// Deleting Books moves v6 to the default folder; deleting an empty folder
	// afterwards changes nothing.
	if err := DeleteFavoriteFolder("alice", books.ID); err != nil {
		t.Fatalf("DeleteFavoriteFolder(Books): %v", err)
	}
	for _, filename := range []string{"v1", "v2", "v3", "v4", "v5", "v6"} {
		requireFavoriteFolderIDsForTest(t, filename, "alice", []int64{aliceDefault.ID})
		requireFavoriteFolderPrimaryForTest(t, filename)
	}
	empty, err := CreateFavoriteFolder("alice", "Empty")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Empty): %v", err)
	}
	if err := DeleteFavoriteFolder("alice", empty.ID); err != nil {
		t.Fatalf("DeleteFavoriteFolder(Empty): %v", err)
	}
	for _, filename := range []string{"v1", "v2", "v3", "v4", "v5", "v6"} {
		requireFavoriteFolderIDsForTest(t, filename, "alice", []int64{aliceDefault.ID})
	}
	if folders, _ := ListFavoriteFolders("alice"); len(folders) != 1 || !folders[0].IsDefault {
		t.Fatalf("alice folders after deleting all custom folders = %+v", folders)
	}
}

// requireFavoriteFolderPrimaryForTest is a small readability helper used above.
func requireFavoriteFolderPrimaryForTest(t *testing.T, filename string) {
	// The default folder is the only remaining folder for these favorites, so
	// FavoriteFolderIDFor must agree with the single default membership.
	t.Helper()
	folders, err := ListFavoriteFolders("alice")
	if err != nil || len(folders) == 0 {
		t.Fatalf("ListFavoriteFolders(alice): %+v, %v", folders, err)
	}
	got, err := FavoriteFolderIDFor(filename, "alice")
	if err != nil {
		t.Fatalf("FavoriteFolderIDFor(%s, alice): %v", filename, err)
	}
	if got != folders[0].ID {
		t.Fatalf("FavoriteFolderIDFor(%s, alice) = %d, want default %d", filename, got, folders[0].ID)
	}
}

// TestFavoriteMembershipMigrationBackfillAndRestart simulates a database from
// the single-folder release (video_favorites.folder_id, no membership table),
// verifies Init rebuilds memberships from folder_id (with default/foreign
// fallbacks), then verifies multi-folder memberships survive restarts and
// repeated idempotent Init/backfill runs.
func TestFavoriteMembershipMigrationBackfillAndRestart(t *testing.T) {
	path := initFavoriteFolderTestDB(t)

	aliceDefault, err := EnsureDefaultFolder("alice")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(alice): %v", err)
	}
	bobDefault, err := EnsureDefaultFolder("bob")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(bob): %v", err)
	}
	study, err := CreateFavoriteFolder("alice", "Study")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Study): %v", err)
	}
	music, err := CreateFavoriteFolder("alice", "Music")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Music): %v", err)
	}
	books, err := CreateFavoriteFolder("alice", "Books")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Books): %v", err)
	}
	bobFolder, err := CreateFavoriteFolder("bob", "Bob Stuff")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(bob): %v", err)
	}

	// Seed favorites, then downgrade the database to the previous release's
	// shape by dropping the membership table. folder_id is the only membership
	// information the old release stored.
	if err := SetFavoriteInFolder("v1", "alice", true, &study.ID); err != nil {
		t.Fatalf("seed v1: %v", err)
	}
	if err := SetFavoriteInFolder("v2", "alice", true, &music.ID); err != nil {
		t.Fatalf("seed v2: %v", err)
	}
	if err := SetFavoriteInFolder("v1", "bob", true, &bobFolder.ID); err != nil {
		t.Fatalf("seed bob v1: %v", err)
	}
	if err := Close(); err != nil {
		t.Fatalf("Close before downgrade: %v", err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	if _, err := raw.Exec(`DROP TABLE video_favorite_folders`); err != nil {
		t.Fatalf("drop membership table: %v", err)
	}
	// Legacy rows inserted directly: zero, dangling and foreign folder ids all
	// must fall back to the owner's default folder. A valid folder_id is kept.
	for _, row := range []struct {
		filename string
		username string
		folderID int64
	}{
		{"legacy-zero", "alice", 0},
		{"legacy-stale", "alice", 999999},
		{"legacy-foreign", "alice", bobFolder.ID},
		{"legacy-valid", "alice", study.ID},
		{"legacy-bob-zero", "bob", 0},
	} {
		if _, err := raw.Exec(
			`INSERT INTO video_favorites (filename, username, created_at, folder_id) VALUES (?,?,?,?)`,
			row.filename, row.username, "2024-01-01 00:00", row.folderID); err != nil {
			t.Fatalf("insert legacy favorite %s/%s: %v", row.username, row.filename, err)
		}
	}
	// v2 becomes a legacy row whose folder_id points at Music; v1 keeps Study.
	if _, err := raw.Exec(`UPDATE video_favorites SET folder_id = ? WHERE filename = 'v2' AND username = 'alice'`, music.ID); err != nil {
		t.Fatalf("set legacy v2 folder: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	if err := Init(path); err != nil {
		t.Fatalf("Init over single-folder db: %v", err)
	}
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close()
			db = nil
		}
	})

	// Init backfilled the membership table from folder_id.
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{study.ID})
	requireFavoriteFolderIDsForTest(t, "v2", "alice", []int64{music.ID})
	requireFavoriteFolderIDColumnForTest(t, "v2", "alice", music.ID)
	requireFavoriteFolderIDsForTest(t, "v1", "bob", []int64{bobFolder.ID})
	requireFavoriteMembershipMapForTest(t, "alice", map[string][]int64{
		"v1":             {study.ID},
		"v2":             {music.ID},
		"legacy-zero":    {aliceDefault.ID},
		"legacy-stale":   {aliceDefault.ID},
		"legacy-foreign": {aliceDefault.ID},
		"legacy-valid":   {study.ID},
	})
	requireFavoritePrimaryMapForTest(t, "alice", map[string]int64{
		"v1":             study.ID,
		"v2":             music.ID,
		"legacy-zero":    aliceDefault.ID,
		"legacy-stale":   aliceDefault.ID,
		"legacy-foreign": aliceDefault.ID,
		"legacy-valid":   study.ID,
	})
	requireFavoriteMembershipMapForTest(t, "bob", map[string][]int64{
		"v1":              {bobFolder.ID},
		"legacy-bob-zero": {bobDefault.ID},
	})
	// A legacy row's folder_id is migrated to its primary membership.
	requireFavoriteFolderIDColumnForTest(t, "legacy-zero", "alice", aliceDefault.ID)
	requireFavoriteFolderIDColumnForTest(t, "legacy-foreign", "alice", aliceDefault.ID)
	requireFavoriteFolderIDColumnForTest(t, "legacy-valid", "alice", study.ID)

	// Add a multi-folder favorite, then restart twice: memberships must not be
	// collapsed to the primary folder and repeated backfill must be idempotent.
	if err := SetFavoriteInFolders("v1", "alice", true, []int64{study.ID, music.ID, books.ID}); err != nil {
		t.Fatalf("set v1 multi: %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{study.ID, music.ID, books.ID})
	if got := favoriteMembershipRowsForUserFavoriteForTest(t, "alice", "v1"); got != 3 {
		t.Fatalf("v1 membership rows before restart = %d, want 3", got)
	}
	if err := Close(); err != nil {
		t.Fatalf("Close before restart: %v", err)
	}
	if err := Init(path); err != nil {
		t.Fatalf("Init restart 1: %v", err)
	}
	if err := Close(); err != nil {
		t.Fatalf("Close after restart 1: %v", err)
	}
	if err := Init(path); err != nil {
		t.Fatalf("Init restart 2: %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{study.ID, music.ID, books.ID})
	requireFavoritePrimaryForTest(t, "v1", "alice", study.ID)
	requireFavoriteFolderIDColumnForTest(t, "v1", "alice", study.ID)
	if got := favoriteMembershipRowsForUserFavoriteForTest(t, "alice", "v1"); got != 3 {
		t.Fatalf("v1 membership rows after restarts = %d, want 3 (multi-membership collapsed?)", got)
	}
	// Other users' data is unchanged by restarts.
	requireFavoriteFolderIDsForTest(t, "v1", "bob", []int64{bobFolder.ID})
	// Calling the backfill explicitly any number of times changes nothing.
	for i := 0; i < 2; i++ {
		if err := EnsureFavoriteFolderMemberships("alice"); err != nil {
			t.Fatalf("EnsureFavoriteFolderMemberships(alice) run %d: %v", i, err)
		}
	}
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{study.ID, music.ID, books.ID})
	// Only one default folder exists after all init/backfill runs.
	var defaultRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM favorite_folders WHERE username = 'alice' AND is_default = 1`).Scan(&defaultRows); err != nil {
		t.Fatalf("count default folders: %v", err)
	}
	if defaultRows != 1 {
		t.Fatalf("alice default folder rows = %d, want 1", defaultRows)
	}

	// Rows inserted behind the store's back are repaired lazily by read paths.
	if _, err := db.Exec(
		`INSERT INTO video_favorites (filename, username, created_at, folder_id) VALUES (?,?,?,?)`,
		"lazy-video", "alice", "2024-01-01 00:00", 0); err != nil {
		t.Fatalf("insert lazy favorite: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO video_favorites (filename, username, created_at, folder_id) VALUES (?,?,?,?)`,
		"lazy-valid", "alice", "2024-01-01 00:00", music.ID); err != nil {
		t.Fatalf("insert lazy valid favorite: %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "lazy-video", "alice", []int64{aliceDefault.ID})
	requireFavoriteFolderIDsForTest(t, "lazy-valid", "alice", []int64{music.ID})
	// The lazy repair must not touch the existing multi-folder membership.
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{study.ID, music.ID, books.ID})
}

// TestFavoriteMembershipInvalidListsAreAtomic verifies that every invalid
// multi-folder request fails before any write, leaving memberships, the legacy
// primary column and the distinct-user favorite count untouched.
func TestFavoriteMembershipInvalidListsAreAtomic(t *testing.T) {
	initFavoriteFolderTestDB(t)
	insertFavoriteFolderTestUpload(t, "v1", "Video One", "alice", "ready", true)
	insertFavoriteFolderTestUpload(t, "fresh", "Fresh Video", "alice", "ready", true)

	aliceDefault, err := EnsureDefaultFolder("alice")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(alice): %v", err)
	}
	if _, err := EnsureDefaultFolder("bob"); err != nil {
		t.Fatalf("EnsureDefaultFolder(bob): %v", err)
	}
	study, err := CreateFavoriteFolder("alice", "Study")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Study): %v", err)
	}
	music, err := CreateFavoriteFolder("alice", "Music")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Music): %v", err)
	}
	bobFolder, err := CreateFavoriteFolder("bob", "Bob Stuff")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(bob): %v", err)
	}
	if err := SetFavoriteInFolders("v1", "alice", true, []int64{study.ID, music.ID}); err != nil {
		t.Fatalf("seed multi-folder v1: %v", err)
	}

	missing := int64(987654)
	invalidLists := []struct {
		name      string
		folderIDs []int64
	}{
		{"empty list", []int64{}},
		{"nil list", nil},
		{"zero id", []int64{study.ID, 0}},
		{"negative id", []int64{study.ID, -1}},
		{"unknown id", []int64{study.ID, missing}},
		{"foreign id", []int64{study.ID, bobFolder.ID}},
		{"foreign id first", []int64{bobFolder.ID, study.ID}},
		{"only foreign id", []int64{bobFolder.ID}},
	}
	for _, tc := range invalidLists {
		if err := SetFavoriteInFolders("v1", "alice", true, tc.folderIDs); !errors.Is(err, ErrFavoriteFolderNotFound) {
			t.Fatalf("SetFavoriteInFolders(%s) = %v, want ErrFavoriteFolderNotFound", tc.name, err)
		}
		// State must be identical after each rejected request.
		requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{study.ID, music.ID})
		requireFavoritePrimaryForTest(t, "v1", "alice", study.ID)
		requireFavoriteFolderIDColumnForTest(t, "v1", "alice", study.ID)
		requireFavoriteMembershipMapForTest(t, "alice", map[string][]int64{"v1": {study.ID, music.ID}})
		requireFavoritePrimaryMapForTest(t, "alice", map[string]int64{"v1": study.ID})
		if ok, _ := IsFavorite("v1", "alice"); !ok {
			t.Fatalf("%s: rejected request removed the favorite", tc.name)
		}
		if got := favoriteMembershipRowsForFavoriteForTest(t, "v1"); got != 2 {
			t.Fatalf("%s: v1 membership rows = %d, want 2", tc.name, got)
		}
		if count, _ := FavoriteCount("v1"); count != 1 {
			t.Fatalf("%s: FavoriteCount(v1) = %d, want 1", tc.name, count)
		}

		// A brand-new favorite must not be created when validation fails, even
		// when the invalid id comes after a valid one (validate ALL before write).
		if err := SetFavoriteInFolders("fresh", "alice", true, tc.folderIDs); !errors.Is(err, ErrFavoriteFolderNotFound) {
			t.Fatalf("SetFavoriteInFolders(fresh, %s) = %v, want ErrFavoriteFolderNotFound", tc.name, err)
		}
		if ok, _ := IsFavorite("fresh", "alice"); ok {
			t.Fatalf("%s: rejected request created a favorite row for fresh", tc.name)
		}
		if got := favoriteMembershipRowsForFavoriteForTest(t, "fresh"); got != 0 {
			t.Fatalf("%s: rejected request created %d memberships for fresh", tc.name, got)
		}
	}

	// Explicit folder ids on removal are validated too, and a rejection must
	// not unfavorite the video or remove any membership.
	for name, folderIDs := range map[string][]int64{
		"unknown":       {missing},
		"foreign":       {bobFolder.ID},
		"zero":          {0},
		"negative":      {-1},
		"mixed foreign": {study.ID, bobFolder.ID},
	} {
		if err := SetFavoriteInFolders("v1", "alice", false, folderIDs); !errors.Is(err, ErrFavoriteFolderNotFound) {
			t.Fatalf("SetFavoriteInFolders(false, %s) = %v, want ErrFavoriteFolderNotFound", name, err)
		}
		requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{study.ID, music.ID})
		if ok, _ := IsFavorite("v1", "alice"); !ok {
			t.Fatalf("%s: rejected removal removed the favorite", name)
		}
		if got := favoriteMembershipRowsForFavoriteForTest(t, "v1"); got != 2 {
			t.Fatalf("%s: rejected removal changed membership rows to %d, want 2", name, got)
		}
	}

	// A valid explicit-folder removal still unfavorites everywhere, even
	// though only one of the two folders was named.
	if err := SetFavoriteInFolders("v1", "alice", false, []int64{music.ID}); err != nil {
		t.Fatalf("valid removal with explicit folder: %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "v1", "alice", []int64{})
	if ok, _ := IsFavorite("v1", "alice"); ok {
		t.Fatal("valid removal must unfavorite v1 everywhere")
	}
	if got := favoriteMembershipRowsForFavoriteForTest(t, "v1"); got != 0 {
		t.Fatalf("v1 membership rows after unfavorite = %d, want 0", got)
	}
	// A previously rejected video can be favorited once the list is valid; the
	// default plus a custom folder is stored with default as primary.
	if err := SetFavoriteInFolders("fresh", "alice", true, []int64{music.ID, aliceDefault.ID}); err != nil {
		t.Fatalf("valid favorite for fresh: %v", err)
	}
	requireFavoriteFolderIDsForTest(t, "fresh", "alice", []int64{aliceDefault.ID, music.ID})
	requireFavoritePrimaryForTest(t, "fresh", "alice", aliceDefault.ID)
}

// TestDeleteFavoritesForRemovesMemberships checks that deleting a video clears
// favorite rows and folder memberships for every user, while leaving other
// favorites and folders untouched.
func TestDeleteFavoritesForRemovesMemberships(t *testing.T) {
	initFavoriteFolderTestDB(t)

	aliceDefault, err := EnsureDefaultFolder("alice")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(alice): %v", err)
	}
	if _, err := EnsureDefaultFolder("bob"); err != nil {
		t.Fatalf("EnsureDefaultFolder(bob): %v", err)
	}
	study, err := CreateFavoriteFolder("alice", "Study")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Study): %v", err)
	}
	music, err := CreateFavoriteFolder("alice", "Music")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Music): %v", err)
	}
	bobFolder, err := CreateFavoriteFolder("bob", "Bob Stuff")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(bob): %v", err)
	}
	if err := SetFavoriteInFolders("v1", "alice", true, []int64{study.ID, music.ID}); err != nil {
		t.Fatalf("seed alice v1: %v", err)
	}
	if err := SetFavoriteInFolders("v1", "bob", true, []int64{bobFolder.ID}); err != nil {
		t.Fatalf("seed bob v1: %v", err)
	}
	if err := SetFavoriteInFolders("v2", "alice", true, []int64{aliceDefault.ID, study.ID}); err != nil {
		t.Fatalf("seed alice v2: %v", err)
	}

	DeleteFavoritesFor("v1")

	if got := favoriteMembershipRowsForFavoriteForTest(t, "v1"); got != 0 {
		t.Fatalf("v1 membership rows after DeleteFavoritesFor = %d, want 0", got)
	}
	for _, username := range []string{"alice", "bob"} {
		if ok, _ := IsFavorite("v1", username); ok {
			t.Fatalf("v1 should be deleted for %s", username)
		}
		if ids, err := FavoriteFolderIDsFor("v1", username); err != nil || ids == nil || len(ids) != 0 {
			t.Fatalf("FavoriteFolderIDsFor(v1, %s) = %v, %v; want empty non-nil", username, ids, err)
		}
	}
	// v2 and its memberships survive; folders themselves are not deleted.
	requireFavoriteFolderIDsForTest(t, "v2", "alice", []int64{aliceDefault.ID, study.ID})
	if got := favoriteMembershipRowsForTest(t, study.ID); got != 1 {
		t.Fatalf("Study memberships after deleting v1 = %d, want 1 (v2)", got)
	}
	if got := favoriteMembershipRowsForTest(t, music.ID); got != 0 {
		t.Fatalf("Music memberships after deleting v1 = %d, want 0", got)
	}
	if folders, _ := ListFavoriteFolders("alice"); len(folders) != 3 {
		t.Fatalf("folders must survive DeleteFavoritesFor: %v", folderNames(folders))
	}
	// Deleting a never-favorited video is a no-op.
	DeleteFavoritesFor("never-existed")
}
