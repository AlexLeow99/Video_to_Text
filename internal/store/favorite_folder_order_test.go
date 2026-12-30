package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

// Helpers for the persisted custom-folder order tests. They pin both the
// observable order returned by ListFavoriteFolders and the sort_order values
// stored in the database, so a regression in either layer is caught.

func favoriteFolderIDsForOrderTest(t *testing.T, username string) []int64 {
	t.Helper()
	folders, err := ListFavoriteFolders(username)
	if err != nil {
		t.Fatalf("ListFavoriteFolders(%s): %v", username, err)
	}
	ids := make([]int64, 0, len(folders))
	for _, folder := range folders {
		ids = append(ids, folder.ID)
	}
	return ids
}

func requireFavoriteFolderOrderForTest(t *testing.T, username string, want []int64) {
	t.Helper()
	if got := favoriteFolderIDsForOrderTest(t, username); !reflect.DeepEqual(got, want) {
		t.Fatalf("folder order for %s = %v, want %v", username, got, want)
	}
}

func favoriteFolderSortOrdersForTest(t *testing.T, username string) map[int64]int {
	t.Helper()
	rows, err := db.Query(`SELECT id, sort_order FROM favorite_folders WHERE username = ?`, username)
	if err != nil {
		t.Fatalf("query folder sort orders for %s: %v", username, err)
	}
	defer rows.Close()
	orders := map[int64]int{}
	for rows.Next() {
		var id int64
		var order int
		if err := rows.Scan(&id, &order); err != nil {
			t.Fatalf("scan folder sort order: %v", err)
		}
		orders[id] = order
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate folder sort orders: %v", err)
	}
	return orders
}

func requireFavoriteFolderSortOrdersForTest(t *testing.T, username string, want map[int64]int) {
	t.Helper()
	if got := favoriteFolderSortOrdersForTest(t, username); !reflect.DeepEqual(got, want) {
		t.Fatalf("folder sort_order for %s = %v, want %v", username, got, want)
	}
}

func insertFavoriteFolderRowForOrderTest(t *testing.T, username, name string, isDefault, sortOrder int) int64 {
	t.Helper()
	result, err := db.Exec(
		`INSERT INTO favorite_folders (username, name, is_default, sort_order, created_at) VALUES (?,?,?,?,?)`,
		username, name, isDefault, sortOrder, "2024-01-01 00:00")
	if err != nil {
		t.Fatalf("insert folder row %s/%s: %v", username, name, err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatalf("last insert id for %s/%s: %v", username, name, err)
	}
	return id
}

func TestFavoriteFolderOrderFreshDBAndLifecycle(t *testing.T) {
	path := initFavoriteFolderTestDB(t)

	if exists, err := columnExists("favorite_folders", "sort_order"); err != nil || !exists {
		t.Fatalf("fresh favorite_folders schema missing sort_order: exists=%v err=%v", exists, err)
	}

	defaultFolder, err := EnsureDefaultFolder("alice")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(alice): %v", err)
	}
	alpha, err := CreateFavoriteFolder("alice", "Alpha")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Alpha): %v", err)
	}
	beta, err := CreateFavoriteFolder("alice", "Beta")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Beta): %v", err)
	}
	gamma, err := CreateFavoriteFolder("alice", "Gamma")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Gamma): %v", err)
	}

	// Creating folders without reordering keeps the historical order: the
	// default first, then custom folders in creation order with sort_order 1..n.
	requireFavoriteFolderOrderForTest(t, "alice", []int64{defaultFolder.ID, alpha.ID, beta.ID, gamma.ID})
	requireFavoriteFolderSortOrdersForTest(t, "alice", map[int64]int{
		defaultFolder.ID: 0, alpha.ID: 1, beta.ID: 2, gamma.ID: 3,
	})

	if err := ReorderFavoriteFolders("alice", []int64{gamma.ID, alpha.ID, beta.ID}); err != nil {
		t.Fatalf("ReorderFavoriteFolders: %v", err)
	}
	requireFavoriteFolderOrderForTest(t, "alice", []int64{defaultFolder.ID, gamma.ID, alpha.ID, beta.ID})
	requireFavoriteFolderSortOrdersForTest(t, "alice", map[int64]int{
		defaultFolder.ID: 0, gamma.ID: 1, alpha.ID: 2, beta.ID: 3,
	})
	// Repeated reads return the persisted order.
	requireFavoriteFolderOrderForTest(t, "alice", []int64{defaultFolder.ID, gamma.ID, alpha.ID, beta.ID})

	// Restarting the database must not reset the chosen order.
	if err := Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := Init(path); err != nil {
		t.Fatalf("Init after restart: %v", err)
	}
	requireFavoriteFolderOrderForTest(t, "alice", []int64{defaultFolder.ID, gamma.ID, alpha.ID, beta.ID})
	requireFavoriteFolderSortOrdersForTest(t, "alice", map[int64]int{
		defaultFolder.ID: 0, gamma.ID: 1, alpha.ID: 2, beta.ID: 3,
	})

	// Rename keeps the folder in its slot.
	if err := RenameFavoriteFolder("alice", gamma.ID, "Reading"); err != nil {
		t.Fatalf("RenameFavoriteFolder(Gamma -> Reading): %v", err)
	}
	requireFavoriteFolderOrderForTest(t, "alice", []int64{defaultFolder.ID, gamma.ID, alpha.ID, beta.ID})
	requireFavoriteFolderSortOrdersForTest(t, "alice", map[int64]int{
		defaultFolder.ID: 0, gamma.ID: 1, alpha.ID: 2, beta.ID: 3,
	})
	folders, err := ListFavoriteFolders("alice")
	if err != nil {
		t.Fatalf("ListFavoriteFolders(alice) after rename: %v", err)
	}
	if len(folders) != 4 || folders[0].ID != defaultFolder.ID || folders[1].ID != gamma.ID || folders[1].Name != "Reading" {
		t.Fatalf("rename must keep position and name: %+v", folders)
	}

	// Creating after a reorder appends the new folder at the end.
	delta, err := CreateFavoriteFolder("alice", "Delta")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Delta): %v", err)
	}
	requireFavoriteFolderOrderForTest(t, "alice", []int64{defaultFolder.ID, gamma.ID, alpha.ID, beta.ID, delta.ID})
	requireFavoriteFolderSortOrdersForTest(t, "alice", map[int64]int{
		defaultFolder.ID: 0, gamma.ID: 1, alpha.ID: 2, beta.ID: 3, delta.ID: 4,
	})

	// Deleting leaves the remaining order intact; gaps in sort_order are fine.
	if err := DeleteFavoriteFolder("alice", alpha.ID); err != nil {
		t.Fatalf("DeleteFavoriteFolder(Alpha): %v", err)
	}
	requireFavoriteFolderOrderForTest(t, "alice", []int64{defaultFolder.ID, gamma.ID, beta.ID, delta.ID})
	requireFavoriteFolderSortOrdersForTest(t, "alice", map[int64]int{
		defaultFolder.ID: 0, gamma.ID: 1, beta.ID: 3, delta.ID: 4,
	})

	// Reorder the gapped remaining folders, using a padded username.
	if err := ReorderFavoriteFolders("  alice  ", []int64{delta.ID, beta.ID, gamma.ID}); err != nil {
		t.Fatalf("ReorderFavoriteFolders padded username: %v", err)
	}
	requireFavoriteFolderOrderForTest(t, "alice", []int64{defaultFolder.ID, delta.ID, beta.ID, gamma.ID})
	requireFavoriteFolderSortOrdersForTest(t, "alice", map[int64]int{
		defaultFolder.ID: 0, delta.ID: 1, beta.ID: 2, gamma.ID: 3,
	})

	// Collapsing to one custom folder still allows reordering that folder.
	for _, id := range []int64{beta.ID, gamma.ID, delta.ID} {
		if err := DeleteFavoriteFolder("alice", id); err != nil {
			t.Fatalf("DeleteFavoriteFolder(%d): %v", id, err)
		}
	}
	requireFavoriteFolderOrderForTest(t, "alice", []int64{defaultFolder.ID})
	only, err := CreateFavoriteFolder("alice", "Only")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(Only): %v", err)
	}
	if err := ReorderFavoriteFolders("alice", []int64{only.ID}); err != nil {
		t.Fatalf("ReorderFavoriteFolders(single custom folder): %v", err)
	}
	requireFavoriteFolderOrderForTest(t, "alice", []int64{defaultFolder.ID, only.ID})
	requireFavoriteFolderSortOrdersForTest(t, "alice", map[int64]int{defaultFolder.ID: 0, only.ID: 1})

	// Another user's folders are unaffected by alice's ordering.
	bobDefault, err := EnsureDefaultFolder("bob")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(bob): %v", err)
	}
	bobFirst, err := CreateFavoriteFolder("bob", "Bob First")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(bob, Bob First): %v", err)
	}
	bobSecond, err := CreateFavoriteFolder("bob", "Bob Second")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(bob, Bob Second): %v", err)
	}
	requireFavoriteFolderOrderForTest(t, "bob", []int64{bobDefault.ID, bobFirst.ID, bobSecond.ID})
	if err := ReorderFavoriteFolders("alice", []int64{only.ID}); err != nil {
		t.Fatalf("ReorderFavoriteFolders(alice) after bob setup: %v", err)
	}
	requireFavoriteFolderOrderForTest(t, "bob", []int64{bobDefault.ID, bobFirst.ID, bobSecond.ID})
	requireFavoriteFolderSortOrdersForTest(t, "bob", map[int64]int{bobDefault.ID: 0, bobFirst.ID: 1, bobSecond.ID: 2})
}

func TestFavoriteFolderSortOrderMigrationBackfillAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "favorite-order-legacy.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	// The pre-ordering schema: favorite_folders has no sort_order column yet.
	if _, err := raw.Exec(`CREATE TABLE favorite_folders (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT NOT NULL,
		name TEXT NOT NULL,
		is_default INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL)`); err != nil {
		t.Fatalf("create legacy favorite_folders: %v", err)
	}
	insert := func(id int64, username, name string, isDefault int) {
		t.Helper()
		if _, err := raw.Exec(
			`INSERT INTO favorite_folders (id, username, name, is_default, created_at) VALUES (?,?,?,?,?)`,
			id, username, name, isDefault, "2024-01-01 00:00"); err != nil {
			t.Fatalf("insert legacy folder %d (%s): %v", id, name, err)
		}
	}
	insert(1, "alice", "Old B", 0)
	insert(2, "alice", "Old A", 0)
	insert(3, "alice", DefaultFavoriteFolderName, 1)
	insert(4, "bob", "Bob One", 0)
	insert(5, "bob", "Bob Two", 0)
	insert(6, "carol", "Carol Only", 0)
	insert(7, "dave", "Dave A", 0)
	insert(8, "dave", "Dave B", 0)
	insert(9, "dave", DefaultFavoriteFolderName, 0)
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

	if exists, err := columnExists("favorite_folders", "sort_order"); err != nil || !exists {
		t.Fatalf("migrated favorite_folders missing sort_order: exists=%v err=%v", exists, err)
	}
	// One-time backfill: the default folder stays at 0 and custom folders rank
	// 1..n per user in their previous display order (id ASC).
	requireFavoriteFolderSortOrdersForTest(t, "alice", map[int64]int{3: 0, 1: 1, 2: 2})
	requireFavoriteFolderSortOrdersForTest(t, "bob", map[int64]int{4: 1, 5: 2})
	requireFavoriteFolderSortOrdersForTest(t, "carol", map[int64]int{6: 1})
	requireFavoriteFolderSortOrdersForTest(t, "dave", map[int64]int{7: 1, 8: 2, 9: 3})

	// The visible order is unchanged from the pre-ordering release: default
	// first, then creation order.
	requireFavoriteFolderOrderForTest(t, "alice", []int64{3, 1, 2})

	bobFolders, err := ListFavoriteFolders("bob")
	if err != nil {
		t.Fatalf("ListFavoriteFolders(bob): %v", err)
	}
	if len(bobFolders) != 3 || !bobFolders[0].IsDefault || bobFolders[1].ID != 4 || bobFolders[2].ID != 5 {
		t.Fatalf("bob folders after migration = %+v, want lazily created default, Bob One (4), Bob Two (5)", bobFolders)
	}
	requireFavoriteFolderOrderForTest(t, "bob", []int64{bobFolders[0].ID, 4, 5})

	carolFolders, err := ListFavoriteFolders("carol")
	if err != nil {
		t.Fatalf("ListFavoriteFolders(carol): %v", err)
	}
	if len(carolFolders) != 2 || !carolFolders[0].IsDefault || carolFolders[1].ID != 6 {
		t.Fatalf("carol folders after migration = %+v, want lazy default then Carol Only (6)", carolFolders)
	}

	// Dave's pre-existing reserved-name row is promoted to the default folder
	// and is pinned first even though it was created last.
	requireFavoriteFolderOrderForTest(t, "dave", []int64{9, 7, 8})
	daveFolders, err := ListFavoriteFolders("dave")
	if err != nil {
		t.Fatalf("ListFavoriteFolders(dave): %v", err)
	}
	if len(daveFolders) != 3 || !daveFolders[0].IsDefault || daveFolders[0].ID != 9 {
		t.Fatalf("dave folders after promotion = %+v, want promoted default (9) pinned first", daveFolders)
	}

	// Reorder, restart, and confirm the one-time backfill does not run again
	// and overwrite the user's chosen order.
	if err := ReorderFavoriteFolders("alice", []int64{2, 1}); err != nil {
		t.Fatalf("ReorderFavoriteFolders(alice): %v", err)
	}
	requireFavoriteFolderOrderForTest(t, "alice", []int64{3, 2, 1})
	requireFavoriteFolderSortOrdersForTest(t, "alice", map[int64]int{3: 0, 1: 2, 2: 1})

	if err := Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := Init(path); err != nil {
		t.Fatalf("second Init: %v", err)
	}
	requireFavoriteFolderOrderForTest(t, "alice", []int64{3, 2, 1})
	requireFavoriteFolderSortOrdersForTest(t, "alice", map[int64]int{3: 0, 1: 2, 2: 1})

	// Rows with equal sort_order fall back to creation (id) order, and the
	// default folder stays pinned first even when it has a higher sort_order.
	firstID := insertFavoriteFolderRowForOrderTest(t, "equal", "First", 0, 0)
	secondID := insertFavoriteFolderRowForOrderTest(t, "equal", "Second", 0, 0)
	defaultID := insertFavoriteFolderRowForOrderTest(t, "equal", DefaultFavoriteFolderName, 1, 5)
	requireFavoriteFolderOrderForTest(t, "equal", []int64{defaultID, firstID, secondID})
}

func TestReorderFavoriteFoldersRejectsInvalidListsAtomically(t *testing.T) {
	initFavoriteFolderTestDB(t)

	aliceDefault, err := EnsureDefaultFolder("alice")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(alice): %v", err)
	}
	alpha, err := CreateFavoriteFolder("alice", "Alpha")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(alice, Alpha): %v", err)
	}
	beta, err := CreateFavoriteFolder("alice", "Beta")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(alice, Beta): %v", err)
	}
	gamma, err := CreateFavoriteFolder("alice", "Gamma")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(alice, Gamma): %v", err)
	}
	bobDefault, err := EnsureDefaultFolder("bob")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(bob): %v", err)
	}
	bobFolder, err := CreateFavoriteFolder("bob", "Bob Folder")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(bob, Bob Folder): %v", err)
	}
	carolDefault, err := EnsureDefaultFolder("carol")
	if err != nil {
		t.Fatalf("EnsureDefaultFolder(carol): %v", err)
	}

	aliceOrder := []int64{aliceDefault.ID, alpha.ID, beta.ID, gamma.ID}
	aliceSort := map[int64]int{aliceDefault.ID: 0, alpha.ID: 1, beta.ID: 2, gamma.ID: 3}
	bobOrder := []int64{bobDefault.ID, bobFolder.ID}
	bobSort := map[int64]int{bobDefault.ID: 0, bobFolder.ID: 1}
	requireFavoriteFolderOrderForTest(t, "alice", aliceOrder)
	requireFavoriteFolderSortOrdersForTest(t, "alice", aliceSort)
	requireFavoriteFolderOrderForTest(t, "bob", bobOrder)
	requireFavoriteFolderSortOrdersForTest(t, "bob", bobSort)

	// An empty or whitespace-only username is rejected before any lookup.
	for _, username := range []string{"", "   ", "\t\n"} {
		if err := ReorderFavoriteFolders(username, []int64{gamma.ID, alpha.ID, beta.ID}); err == nil {
			t.Fatalf("ReorderFavoriteFolders(%q, ...) must fail for a blank username", username)
		}
	}

	for _, tc := range []struct {
		name string
		user string
		ids  []int64
	}{
		{"nil list", "alice", nil},
		{"empty list", "alice", []int64{}},
		{"missing folder", "alice", []int64{beta.ID, alpha.ID}},
		{"extra unknown folder", "alice", []int64{gamma.ID, alpha.ID, beta.ID, 987654}},
		{"duplicate folder", "alice", []int64{alpha.ID, beta.ID, beta.ID}},
		{"duplicate and missing", "alice", []int64{alpha.ID, gamma.ID, gamma.ID}},
		{"duplicate with full set", "alice", []int64{alpha.ID, beta.ID, gamma.ID, gamma.ID}},
		{"foreign folder alone", "alice", []int64{bobFolder.ID}},
		{"foreign mixed with missing", "alice", []int64{bobFolder.ID, alpha.ID, beta.ID}},
		{"foreign appended", "alice", []int64{alpha.ID, beta.ID, gamma.ID, bobFolder.ID}},
		{"default alone", "alice", []int64{aliceDefault.ID}},
		{"default plus customs", "alice", []int64{aliceDefault.ID, alpha.ID, beta.ID}},
		{"default appended to all customs", "alice", []int64{alpha.ID, beta.ID, gamma.ID, aliceDefault.ID}},
		{"non-positive zero", "alice", []int64{alpha.ID, 0, beta.ID}},
		{"negative id", "alice", []int64{alpha.ID, -1, beta.ID}},
		{"unknown id", "alice", []int64{alpha.ID, beta.ID, 987654}},
		{"valid prefix then invalid tail", "alice", []int64{gamma.ID, beta.ID, 0}},
		{"bob using alice folder", "bob", []int64{alpha.ID}},
		{"bob using all alice folders", "bob", []int64{alpha.ID, beta.ID, gamma.ID}},
		{"bob using alice folder plus own", "bob", []int64{bobFolder.ID, alpha.ID}},
		{"carol empty list", "carol", nil},
		{"carol non-nil empty list", "carol", []int64{}},
		{"carol default only", "carol", []int64{carolDefault.ID}},
		{"carol unknown id", "carol", []int64{987654}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ReorderFavoriteFolders(tc.user, tc.ids)
			if !errors.Is(err, ErrFavoriteFolderInvalidOrder) {
				t.Fatalf("ReorderFavoriteFolders(%s, %v) = %v, want ErrFavoriteFolderInvalidOrder", tc.user, tc.ids, err)
			}
		})
	}

	// None of the rejected requests may have changed any stored order, even
	// when the invalid id came after a valid-looking prefix.
	requireFavoriteFolderOrderForTest(t, "alice", aliceOrder)
	requireFavoriteFolderSortOrdersForTest(t, "alice", aliceSort)
	requireFavoriteFolderOrderForTest(t, "bob", bobOrder)
	requireFavoriteFolderSortOrdersForTest(t, "bob", bobSort)
	requireFavoriteFolderOrderForTest(t, "carol", []int64{carolDefault.ID})

	// Reordering bob's own folders only touches bob, and trimming the username
	// still finds the right user.
	if err := ReorderFavoriteFolders("  alice  ", []int64{gamma.ID, beta.ID, alpha.ID}); err != nil {
		t.Fatalf("ReorderFavoriteFolders(alice) valid order: %v", err)
	}
	requireFavoriteFolderOrderForTest(t, "alice", []int64{aliceDefault.ID, gamma.ID, beta.ID, alpha.ID})
	requireFavoriteFolderSortOrdersForTest(t, "alice", map[int64]int{
		aliceDefault.ID: 0, gamma.ID: 1, beta.ID: 2, alpha.ID: 3,
	})
	requireFavoriteFolderOrderForTest(t, "bob", bobOrder)
	requireFavoriteFolderSortOrdersForTest(t, "bob", bobSort)

	// A single custom folder is a complete order for users with one custom
	// folder (bob), and alice's order must stay untouched.
	if err := ReorderFavoriteFolders("bob", []int64{bobFolder.ID}); err != nil {
		t.Fatalf("ReorderFavoriteFolders(bob, own folder): %v", err)
	}
	requireFavoriteFolderOrderForTest(t, "bob", bobOrder)
	requireFavoriteFolderSortOrdersForTest(t, "bob", bobSort)
	requireFavoriteFolderOrderForTest(t, "alice", []int64{aliceDefault.ID, gamma.ID, beta.ID, alpha.ID})

	// After a competing folder is added or removed, the list no longer matches
	// the user's custom set and must be rejected without partial writes.
	extra, err := CreateFavoriteFolder("bob", "Bob Extra")
	if err != nil {
		t.Fatalf("CreateFavoriteFolder(bob, Bob Extra): %v", err)
	}
	if err := ReorderFavoriteFolders("bob", []int64{bobFolder.ID}); !errors.Is(err, ErrFavoriteFolderInvalidOrder) {
		t.Fatalf("stale order for bob = %v, want ErrFavoriteFolderInvalidOrder", err)
	}
	requireFavoriteFolderOrderForTest(t, "bob", []int64{bobDefault.ID, bobFolder.ID, extra.ID})
	requireFavoriteFolderSortOrdersForTest(t, "bob", map[int64]int{bobDefault.ID: 0, bobFolder.ID: 1, extra.ID: 2})
}
