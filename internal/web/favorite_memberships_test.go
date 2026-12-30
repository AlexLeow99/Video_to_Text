package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"summavox/internal/store"
)

// Response shapes for the multi-folder favorite tests. They intentionally live
// here instead of in library_helpers_test.go so existing single-folder helpers
// and tests stay untouched.

type multiFavoriteState struct {
	Filename   string  `json:"filename"`
	Favorited  bool    `json:"favorited"`
	FolderID   int64   `json:"folder_id"`
	FolderName string  `json:"folder_name"`
	FolderIDs  []int64 `json:"folder_ids"`
	Count      int     `json:"count"`
	Error      string  `json:"error"`
}

type multiFavoritesIndex struct {
	Favorites         []string                 `json:"favorites"`
	Count             int                      `json:"count"`
	Folders           []favoriteFolderJSONTest `json:"folders"`
	Assignments       map[string]int64         `json:"assignments"`
	FolderAssignments map[string][]int64       `json:"folder_assignments"`
	DefaultID         int64                    `json:"default_id"`
	Error             string                   `json:"error"`
}

type multiFoldersResponse struct {
	Folder            favoriteFolderJSONTest   `json:"folder"`
	Folders           []favoriteFolderJSONTest `json:"folders"`
	DefaultID         int64                    `json:"default_id"`
	Assignments       map[string]int64         `json:"assignments"`
	FolderAssignments map[string][]int64       `json:"folder_assignments"`
	Error             string                   `json:"error"`
}

func multiFavoriteCallForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, method, filename, body string, headers map[string]string) (int, multiFavoriteState, string) {
	t.Helper()
	resp, raw := env.request(t, client, method, "/api/videos/"+filename+"/favorite", body, headers)
	var out multiFavoriteState
	if strings.TrimSpace(raw) != "" && strings.HasPrefix(strings.TrimSpace(raw), "{") {
		decodeTestJSON(t, raw, "multi favorite", &out)
	}
	return resp.StatusCode, out, raw
}

func postMultiFavoriteForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, filename string, payload map[string]any) (int, multiFavoriteState) {
	t.Helper()
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("encode favorite payload: %v", err)
	}
	status, out, _ := multiFavoriteCallForTest(t, env, client, http.MethodPost, filename, string(encoded), jsonHeaderForTest())
	return status, out
}

func postRawFavoriteForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, filename, body string) (int, string) {
	t.Helper()
	status, _, raw := multiFavoriteCallForTest(t, env, client, http.MethodPost, filename, body, jsonHeaderForTest())
	return status, raw
}

func favoriteStateMultiForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, filename string) (int, multiFavoriteState) {
	t.Helper()
	status, out, _ := multiFavoriteCallForTest(t, env, client, http.MethodGet, filename, "", nil)
	return status, out
}

func requireMultiFavoriteStateForTest(t *testing.T, status int, got, want multiFavoriteState) {
	t.Helper()
	if status != http.StatusOK {
		t.Fatalf("favorite request status = %d (%+v), want 200", status, got)
	}
	if got.Error != "" || got.Filename != want.Filename || got.Favorited != want.Favorited ||
		got.FolderID != want.FolderID || got.FolderName != want.FolderName || got.Count != want.Count {
		t.Fatalf("favorite response = %+v, want %+v", got, want)
	}
	if got.FolderIDs == nil {
		t.Fatalf("favorite response folder_ids is missing or null, want %v", want.FolderIDs)
	}
	if !reflect.DeepEqual(got.FolderIDs, want.FolderIDs) {
		t.Fatalf("favorite response folder_ids = %v, want %v (full response %+v)", got.FolderIDs, want.FolderIDs, got)
	}
}

func multiFavoritesAPIGetForTest(t *testing.T, env *favoritesTestEnv, client *http.Client) (int, multiFavoritesIndex) {
	t.Helper()
	resp, raw := env.request(t, client, http.MethodGet, "/api/favorites", "", nil)
	var out multiFavoritesIndex
	if strings.TrimSpace(raw) != "" && strings.HasPrefix(strings.TrimSpace(raw), "{") {
		decodeTestJSON(t, raw, "multi favorites index", &out)
	}
	return resp.StatusCode, out
}

func multiFoldersRequestForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, method, path, body string, headers map[string]string) (int, multiFoldersResponse) {
	t.Helper()
	resp, raw := env.request(t, client, method, path, body, headers)
	var out multiFoldersResponse
	if strings.TrimSpace(raw) != "" && strings.HasPrefix(strings.TrimSpace(raw), "{") {
		decodeTestJSON(t, raw, "multi folders", &out)
	}
	return resp.StatusCode, out
}

func multiFolderPostForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, path string, payload any) (int, multiFoldersResponse) {
	t.Helper()
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("encode folder payload: %v", err)
	}
	return multiFoldersRequestForTest(t, env, client, http.MethodPost, path, string(encoded), jsonHeaderForTest())
}

func multiFolderDeleteForTest(t *testing.T, env *favoritesTestEnv, client *http.Client, folderID int64) (int, multiFoldersResponse) {
	t.Helper()
	return multiFoldersRequestForTest(t, env, client, http.MethodPost,
		"/api/favorite-folders/"+strconv.FormatInt(folderID, 10)+"/delete", "", nil)
}

// requireFolderAssignmentsForTest asserts the folder list order, default id and
// both assignment maps of a folder API response.
func requireFolderAssignmentsForTest(t *testing.T, status int, got multiFoldersResponse, wantFolders []int64, wantDefault int64, wantAssignments map[string]int64, wantFolderAssignments map[string][]int64) {
	t.Helper()
	if status != http.StatusOK || got.Error != "" {
		t.Fatalf("folder response status = %d error=%q", status, got.Error)
	}
	ids := make([]int64, 0, len(got.Folders))
	for _, folder := range got.Folders {
		ids = append(ids, folder.ID)
	}
	if !reflect.DeepEqual(ids, wantFolders) {
		t.Fatalf("folder order = %v, want %v", ids, wantFolders)
	}
	if got.DefaultID != wantDefault {
		t.Fatalf("default_id = %d, want %d", got.DefaultID, wantDefault)
	}
	if got.Assignments == nil {
		t.Fatalf("assignments is missing or null, want %v", wantAssignments)
	}
	if !reflect.DeepEqual(got.Assignments, wantAssignments) {
		t.Fatalf("assignments = %v, want %v", got.Assignments, wantAssignments)
	}
	if got.FolderAssignments == nil {
		t.Fatalf("folder_assignments is missing or null, want %v", wantFolderAssignments)
	}
	if !reflect.DeepEqual(got.FolderAssignments, wantFolderAssignments) {
		t.Fatalf("folder_assignments = %v, want %v", got.FolderAssignments, wantFolderAssignments)
	}
}

// TestFavoriteMultiFolderAPIAndDistinctUserCounts exercises the public favorite
// API for multi-folder memberships: sorted folder_ids, primary folder
// compatibility, legacy single-folder moves, distinct-user counts across
// users/folders, and both assignment maps on /api/favorites.
func TestFavoriteMultiFolderAPIAndDistinctUserCounts(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "v1", "Video One", "alice", true, true)
	seedFavoriteUpload(t, "v2", "Video Two", "bob", true, true)
	seedFavoriteUpload(t, "hidden", "Alice Draft", "alice", true, false)
	alice := env.newClient(t)
	bob := env.newClient(t)
	carol := env.newClient(t)
	guest := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")
	env.register(t, carol, "carol")

	aliceDefault := defaultFolderIDForTest(t, env, alice)
	bobDefault := defaultFolderIDForTest(t, env, bob)
	carolDefault := defaultFolderIDForTest(t, env, carol)
	study := createFavoriteFolderForTest(t, env, alice, "Study")
	music := createFavoriteFolderForTest(t, env, alice, "Music")
	bobFolder := createFavoriteFolderForTest(t, env, bob, "Bob Stuff")

	// Guests are rejected before any folder logic.
	if status, raw := postRawFavoriteForTest(t, env, guest, "v1", fmt.Sprintf(`{"favorited":true,"folder_ids":[%d]}`, study.ID)); status != http.StatusUnauthorized {
		t.Fatalf("guest multi favorite = %d %s, want 401", status, raw)
	}

	// Baseline GET exposes an empty, non-null folder_ids list.
	status, state := favoriteStateMultiForTest(t, env, alice, "v1")
	requireMultiFavoriteStateForTest(t, status, state, multiFavoriteState{Filename: "v1", Favorited: false, FolderID: 0, FolderName: "", FolderIDs: []int64{}, Count: 0})

	// Multi-folder POST: duplicates ignored, sorted by display order, Study is
	// primary (default first, then Study before Music).
	status, body := postMultiFavoriteForTest(t, env, alice, "v1", map[string]any{"favorited": true, "folder_ids": []int64{music.ID, study.ID, music.ID}})
	requireMultiFavoriteStateForTest(t, status, body, multiFavoriteState{Filename: "v1", Favorited: true, FolderID: study.ID, FolderName: "Study", FolderIDs: []int64{study.ID, music.ID}, Count: 1})
	status, state = favoriteStateMultiForTest(t, env, alice, "v1")
	requireMultiFavoriteStateForTest(t, status, state, multiFavoriteState{Filename: "v1", Favorited: true, FolderID: study.ID, FolderName: "Study", FolderIDs: []int64{study.ID, music.ID}, Count: 1})

	// Bob (legacy default) and Carol (multi with one folder) bring the count to
	// 3 distinct users; Alice's two memberships still count once.
	if status, legacy := setFavoriteInFolderForTest(t, env, bob, "v1", true, nil); status != http.StatusOK || legacy.Count != 2 {
		t.Fatalf("bob legacy favorite v1 = %d %+v, want count 2", status, legacy)
	}
	status, bobState := favoriteStateMultiForTest(t, env, bob, "v1")
	requireMultiFavoriteStateForTest(t, status, bobState, multiFavoriteState{Filename: "v1", Favorited: true, FolderID: bobDefault, FolderName: "Default favorites", FolderIDs: []int64{bobDefault}, Count: 2})
	status, body = postMultiFavoriteForTest(t, env, carol, "v1", map[string]any{"favorited": true, "folder_ids": []int64{carolDefault}})
	requireMultiFavoriteStateForTest(t, status, body, multiFavoriteState{Filename: "v1", Favorited: true, FolderID: carolDefault, FolderName: "Default favorites", FolderIDs: []int64{carolDefault}, Count: 3})
	status, state = favoriteStateMultiForTest(t, env, alice, "v1")
	requireMultiFavoriteStateForTest(t, status, state, multiFavoriteState{Filename: "v1", Favorited: true, FolderID: study.ID, FolderName: "Study", FolderIDs: []int64{study.ID, music.ID}, Count: 3})

	// Removing one membership keeps the favorite and the other membership; the
	// distinct-user count does not change.
	status, body = postMultiFavoriteForTest(t, env, alice, "v1", map[string]any{"favorited": true, "folder_ids": []int64{music.ID}})
	requireMultiFavoriteStateForTest(t, status, body, multiFavoriteState{Filename: "v1", Favorited: true, FolderID: music.ID, FolderName: "Music", FolderIDs: []int64{music.ID}, Count: 3})
	status, state = favoriteStateMultiForTest(t, env, alice, "v1")
	requireMultiFavoriteStateForTest(t, status, state, multiFavoriteState{Filename: "v1", Favorited: true, FolderID: music.ID, FolderName: "Music", FolderIDs: []int64{music.ID}, Count: 3})

	// /api/favorites keeps assignments (primary) and adds folder_assignments.
	status, index := multiFavoritesAPIGetForTest(t, env, alice)
	if status != http.StatusOK || index.Error != "" {
		t.Fatalf("alice /api/favorites = %d error=%q", status, index.Error)
	}
	if index.Count != 1 || !reflect.DeepEqual(index.Favorites, []string{"v1"}) || index.DefaultID != aliceDefault {
		t.Fatalf("alice /api/favorites = %+v, want v1 count=1 default=%d", index, aliceDefault)
	}
	if index.Assignments == nil || !reflect.DeepEqual(index.Assignments, map[string]int64{"v1": music.ID}) {
		t.Fatalf("alice assignments = %v, want {v1: %d}", index.Assignments, music.ID)
	}
	if index.FolderAssignments == nil || !reflect.DeepEqual(index.FolderAssignments, map[string][]int64{"v1": {music.ID}}) {
		t.Fatalf("alice folder_assignments = %v, want {v1: [%d]}", index.FolderAssignments, music.ID)
	}
	if len(index.Folders) != 3 || index.Folders[0].ID != aliceDefault || !index.Folders[0].IsDefault {
		t.Fatalf("alice folders = %+v", index.Folders)
	}

	// Bob and Carol keep their own primary and multi assignment maps.
	status, bobIndex := multiFavoritesAPIGetForTest(t, env, bob)
	if status != http.StatusOK || bobIndex.Count != 1 || !reflect.DeepEqual(bobIndex.Assignments, map[string]int64{"v1": bobDefault}) ||
		!reflect.DeepEqual(bobIndex.FolderAssignments, map[string][]int64{"v1": {bobDefault}}) {
		t.Fatalf("bob /api/favorites = %+v", bobIndex)
	}
	status, carolIndex := multiFavoritesAPIGetForTest(t, env, carol)
	if status != http.StatusOK || carolIndex.Count != 1 || !reflect.DeepEqual(carolIndex.Assignments, map[string]int64{"v1": carolDefault}) ||
		!reflect.DeepEqual(carolIndex.FolderAssignments, map[string][]int64{"v1": {carolDefault}}) {
		t.Fatalf("carol /api/favorites = %+v", carolIndex)
	}

	// Unfavorite (no folder list) removes Alice's favorite everywhere and
	// reports the remaining distinct-user count; other users are untouched.
	status, body = postMultiFavoriteForTest(t, env, alice, "v1", map[string]any{"favorited": false})
	requireMultiFavoriteStateForTest(t, status, body, multiFavoriteState{Filename: "v1", Favorited: false, FolderID: 0, FolderName: "", FolderIDs: []int64{}, Count: 2})
	status, state = favoriteStateMultiForTest(t, env, alice, "v1")
	requireMultiFavoriteStateForTest(t, status, state, multiFavoriteState{Filename: "v1", Favorited: false, FolderID: 0, FolderName: "", FolderIDs: []int64{}, Count: 2})
	status, index = multiFavoritesAPIGetForTest(t, env, alice)
	if status != http.StatusOK || index.Count != 0 || index.Favorites == nil || len(index.Favorites) != 0 ||
		index.Assignments == nil || len(index.Assignments) != 0 || index.FolderAssignments == nil || len(index.FolderAssignments) != 0 {
		t.Fatalf("alice /api/favorites after unfavorite = %+v, want non-nil empty favorites/assignments", index)
	}
	if status, bobState := favoriteStateMultiForTest(t, env, bob, "v1"); status != http.StatusOK || !bobState.Favorited || bobState.Count != 2 || !reflect.DeepEqual(bobState.FolderIDs, []int64{bobDefault}) {
		t.Fatalf("bob state after alice unfavorite = %d %+v", status, bobState)
	}

	// A foreign folder id is rejected without creating a favorite.
	status, raw := postRawFavoriteForTest(t, env, alice, "v1", fmt.Sprintf(`{"favorited":true,"folder_ids":[%d]}`, bobFolder.ID))
	requireJSONErrorForTest(t, raw, status, http.StatusBadRequest, testErrFolderNotFound)
	if status, state := favoriteStateMultiForTest(t, env, alice, "v1"); status != http.StatusOK || state.Favorited || state.Count != 2 || state.FolderIDs == nil || len(state.FolderIDs) != 0 {
		t.Fatalf("alice state after rejected foreign favorite = %d %+v", status, state)
	}

	// Including the default folder makes it primary regardless of request order.
	status, body = postMultiFavoriteForTest(t, env, alice, "v1", map[string]any{"favorited": true, "folder_ids": []int64{music.ID, aliceDefault, study.ID}})
	requireMultiFavoriteStateForTest(t, status, body, multiFavoriteState{Filename: "v1", Favorited: true, FolderID: aliceDefault, FolderName: "Default favorites", FolderIDs: []int64{aliceDefault, study.ID, music.ID}, Count: 3})
	status, index = multiFavoritesAPIGetForTest(t, env, alice)
	if status != http.StatusOK || index.Count != 1 || !reflect.DeepEqual(index.Assignments, map[string]int64{"v1": aliceDefault}) ||
		!reflect.DeepEqual(index.FolderAssignments, map[string][]int64{"v1": {aliceDefault, study.ID, music.ID}}) {
		t.Fatalf("alice /api/favorites after multi re-add = %+v", index)
	}

	// Legacy single-folder move replaces all memberships with exactly that folder.
	status, body = postMultiFavoriteForTest(t, env, alice, "v1", map[string]any{"favorited": true, "folder_id": music.ID})
	requireMultiFavoriteStateForTest(t, status, body, multiFavoriteState{Filename: "v1", Favorited: true, FolderID: music.ID, FolderName: "Music", FolderIDs: []int64{music.ID}, Count: 3})
	// Legacy no-folder request keeps the remaining memberships.
	status, body = postMultiFavoriteForTest(t, env, alice, "v1", map[string]any{"favorited": true})
	requireMultiFavoriteStateForTest(t, status, body, multiFavoriteState{Filename: "v1", Favorited: true, FolderID: music.ID, FolderName: "Music", FolderIDs: []int64{music.ID}, Count: 3})
	_, index = multiFavoritesAPIGetForTest(t, env, alice)
	if !reflect.DeepEqual(index.FolderAssignments, map[string][]int64{"v1": {music.ID}}) || !reflect.DeepEqual(index.Assignments, map[string]int64{"v1": music.ID}) {
		t.Fatalf("alice /api/favorites after legacy move = %+v", index)
	}

	// Alice can save her own ready unpublished preview into multiple folders;
	// /api/favorites lists each visible favorite once with all memberships.
	status, body = postMultiFavoriteForTest(t, env, alice, "hidden", map[string]any{"favorited": true, "folder_ids": []int64{study.ID, music.ID}})
	requireMultiFavoriteStateForTest(t, status, body, multiFavoriteState{Filename: "hidden", Favorited: true, FolderID: study.ID, FolderName: "Study", FolderIDs: []int64{study.ID, music.ID}, Count: 1})
	status, index = multiFavoritesAPIGetForTest(t, env, alice)
	if status != http.StatusOK || index.Count != 2 || !reflect.DeepEqual(index.Favorites, []string{"hidden", "v1"}) {
		t.Fatalf("alice /api/favorites with hidden = %+v, want [hidden v1] count=2", index)
	}
	if !reflect.DeepEqual(index.FolderAssignments, map[string][]int64{
		"hidden": {study.ID, music.ID},
		"v1":     {music.ID},
	}) || !reflect.DeepEqual(index.Assignments, map[string]int64{"hidden": study.ID, "v1": music.ID}) {
		t.Fatalf("alice /api/favorites assignments with hidden = %+v / %v", index.FolderAssignments, index.Assignments)
	}
	// Bob cannot see Alice's unpublished preview in his own favorites index.
	if status, bobIndex := multiFavoritesAPIGetForTest(t, env, bob); status != http.StatusOK || strings.Join(bobIndex.Favorites, ",") != "v1" {
		t.Fatalf("bob /api/favorites after alice saved hidden = %d %+v", status, bobIndex)
	}
}

// TestFavoriteFolderIDsValidationAndRemovalSemantics verifies that malformed or
// foreign multi-folder requests are rejected atomically (400, no partial
// membership changes), that explicit folder ids on removal are still validated,
// and that favorited=false removes the favorite everywhere.
func TestFavoriteFolderIDsValidationAndRemovalSemantics(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "v1", "Video One", "alice", true, true)
	seedFavoriteUpload(t, "fresh", "Fresh Video", "alice", true, true)
	alice := env.newClient(t)
	bob := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")

	aliceDefault := defaultFolderIDForTest(t, env, alice)
	study := createFavoriteFolderForTest(t, env, alice, "Study")
	music := createFavoriteFolderForTest(t, env, alice, "Music")
	bobFolder := createFavoriteFolderForTest(t, env, bob, "Bob Stuff")

	// Seed a multi-folder favorite that every rejected request must preserve.
	status, body := postMultiFavoriteForTest(t, env, alice, "v1", map[string]any{"favorited": true, "folder_ids": []int64{study.ID, music.ID}})
	requireMultiFavoriteStateForTest(t, status, body, multiFavoriteState{Filename: "v1", Favorited: true, FolderID: study.ID, FolderName: "Study", FolderIDs: []int64{study.ID, music.ID}, Count: 1})
	want := multiFavoriteState{Filename: "v1", Favorited: true, FolderID: study.ID, FolderName: "Study", FolderIDs: []int64{study.ID, music.ID}, Count: 1}
	missing := int64(987654)

	assertUnchanged := func(t *testing.T, context string) {
		t.Helper()
		status, state := favoriteStateMultiForTest(t, env, alice, "v1")
		requireMultiFavoriteStateForTest(t, status, state, want)
		status, index := multiFavoritesAPIGetForTest(t, env, alice)
		if status != http.StatusOK || !reflect.DeepEqual(index.Assignments, map[string]int64{"v1": study.ID}) ||
			!reflect.DeepEqual(index.FolderAssignments, map[string][]int64{"v1": {study.ID, music.ID}}) || index.Count != 1 {
			t.Fatalf("%s: /api/favorites changed after rejected request: %+v", context, index)
		}
		// A brand-new video must not be favorited by rejected requests, even
		// when the invalid id comes after valid ones (validate all before write).
		if status, fresh := favoriteStateMultiForTest(t, env, alice, "fresh"); status != http.StatusOK || fresh.Favorited || fresh.Count != 0 || fresh.FolderIDs == nil || len(fresh.FolderIDs) != 0 {
			t.Fatalf("%s: rejected request affected fresh: %d %+v", context, status, fresh)
		}
	}

	for _, tc := range []struct {
		name       string
		body       string
		wantStatus int
		wantError  string
	}{
		{"empty folder_ids", `{"favorited":true,"folder_ids":[]}`, http.StatusBadRequest, testErrInvalidRequest},
		{"empty folder_ids on removal", `{"favorited":false,"folder_ids":[]}`, http.StatusBadRequest, testErrInvalidRequest},
		{"zero id", fmt.Sprintf(`{"favorited":true,"folder_ids":[%d,0]}`, study.ID), http.StatusBadRequest, testErrFolderNotFound},
		{"negative id", fmt.Sprintf(`{"favorited":true,"folder_ids":[%d,-1]}`, study.ID), http.StatusBadRequest, testErrFolderNotFound},
		{"only non-positive id", `{"favorited":true,"folder_ids":[0]}`, http.StatusBadRequest, testErrFolderNotFound},
		{"unknown id", fmt.Sprintf(`{"favorited":true,"folder_ids":[%d,%d]}`, study.ID, missing), http.StatusBadRequest, testErrFolderNotFound},
		{"foreign id", fmt.Sprintf(`{"favorited":true,"folder_ids":[%d,%d]}`, study.ID, bobFolder.ID), http.StatusBadRequest, testErrFolderNotFound},
		{"foreign id first", fmt.Sprintf(`{"favorited":true,"folder_ids":[%d,%d]}`, bobFolder.ID, study.ID), http.StatusBadRequest, testErrFolderNotFound},
		{"only foreign id", fmt.Sprintf(`{"favorited":true,"folder_ids":[%d]}`, bobFolder.ID), http.StatusBadRequest, testErrFolderNotFound},
		{"string instead of list", `{"favorited":true,"folder_ids":"1,2"}`, http.StatusBadRequest, testErrInvalidRequest},
		{"wrong element type", fmt.Sprintf(`{"favorited":true,"folder_ids":[%d,"%d"]}`, study.ID, music.ID), http.StatusBadRequest, testErrInvalidRequest},
		{"unknown field", fmt.Sprintf(`{"favorited":true,"folder_ids":[%d],"extra":1}`, study.ID), http.StatusBadRequest, testErrInvalidRequest},
		{"missing favorited", fmt.Sprintf(`{"folder_ids":[%d]}`, study.ID), http.StatusBadRequest, testErrInvalidRequest},
		{"negative legacy folder_id with folder_ids", fmt.Sprintf(`{"favorited":true,"folder_ids":[%d],"folder_id":-1}`, study.ID), http.StatusBadRequest, testErrInvalidRequest},
		{"removal with unknown folder_ids", fmt.Sprintf(`{"favorited":false,"folder_ids":[%d]}`, missing), http.StatusBadRequest, testErrFolderNotFound},
		{"removal with foreign folder_ids", fmt.Sprintf(`{"favorited":false,"folder_ids":[%d]}`, bobFolder.ID), http.StatusBadRequest, testErrFolderNotFound},
		{"removal with mixed folder_ids", fmt.Sprintf(`{"favorited":false,"folder_ids":[%d,%d]}`, study.ID, bobFolder.ID), http.StatusBadRequest, testErrFolderNotFound},
		{"legacy removal with unknown folder_id", fmt.Sprintf(`{"favorited":false,"folder_id":%d}`, missing), http.StatusBadRequest, testErrFolderNotFound},
		{"legacy removal with foreign folder_id", fmt.Sprintf(`{"favorited":false,"folder_id":%d}`, bobFolder.ID), http.StatusBadRequest, testErrFolderNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, raw := postRawFavoriteForTest(t, env, alice, "v1", tc.body)
			requireJSONErrorForTest(t, raw, status, tc.wantStatus, tc.wantError)
			assertUnchanged(t, tc.name)
		})
	}

	// A null folder_ids behaves like an omitted field (legacy keep semantics)
	// and leaves existing multi-memberships alone.
	status, body = postMultiFavoriteForTest(t, env, alice, "v1", map[string]any{"favorited": true, "folder_ids": nil})
	requireMultiFavoriteStateForTest(t, status, body, want)

	// When both fields are present, folder_ids is the explicit membership set.
	status, body = postMultiFavoriteForTest(t, env, alice, "v1", map[string]any{"favorited": true, "folder_id": bobFolder.ID, "folder_ids": []int64{music.ID}})
	requireMultiFavoriteStateForTest(t, status, body, multiFavoriteState{Filename: "v1", Favorited: true, FolderID: music.ID, FolderName: "Music", FolderIDs: []int64{music.ID}, Count: 1})
	// Restore the multi-folder state for the removal checks below.
	status, body = postMultiFavoriteForTest(t, env, alice, "v1", map[string]any{"favorited": true, "folder_ids": []int64{study.ID, music.ID}})
	requireMultiFavoriteStateForTest(t, status, body, want)

	// Explicit folder_ids on removal are validated (covered above) but a valid
	// list still unfavorites everywhere, not just the named folder.
	status, body = postMultiFavoriteForTest(t, env, alice, "v1", map[string]any{"favorited": false, "folder_ids": []int64{music.ID}})
	requireMultiFavoriteStateForTest(t, status, body, multiFavoriteState{Filename: "v1", Favorited: false, FolderID: 0, FolderName: "", FolderIDs: []int64{}, Count: 0})
	status, state := favoriteStateMultiForTest(t, env, alice, "v1")
	requireMultiFavoriteStateForTest(t, status, state, multiFavoriteState{Filename: "v1", Favorited: false, FolderID: 0, FolderName: "", FolderIDs: []int64{}, Count: 0})
	status, index := multiFavoritesAPIGetForTest(t, env, alice)
	if status != http.StatusOK || index.Count != 0 || len(index.Assignments) != 0 || len(index.FolderAssignments) != 0 || index.Assignments == nil || index.FolderAssignments == nil {
		t.Fatalf("alice /api/favorites after explicit-folder removal = %+v", index)
	}

	// Re-add both folders, then remove with the full valid list: still gone
	// everywhere. Then re-add and remove via the legacy explicit folder_id.
	for _, tc := range []struct {
		name string
		body string
	}{
		{"full folder_ids list", fmt.Sprintf(`{"favorited":false,"folder_ids":[%d,%d]}`, study.ID, music.ID)},
		{"legacy explicit folder_id", fmt.Sprintf(`{"favorited":false,"folder_id":%d}`, study.ID)},
	} {
		status, body := postMultiFavoriteForTest(t, env, alice, "v1", map[string]any{"favorited": true, "folder_ids": []int64{study.ID, music.ID}})
		requireMultiFavoriteStateForTest(t, status, body, want)
		status, raw := postRawFavoriteForTest(t, env, alice, "v1", tc.body)
		if status != http.StatusOK {
			t.Fatalf("%s: removal = %d %s, want 200", tc.name, status, raw)
		}
		status, state := favoriteStateMultiForTest(t, env, alice, "v1")
		requireMultiFavoriteStateForTest(t, status, state, multiFavoriteState{Filename: "v1", Favorited: false, FolderID: 0, FolderName: "", FolderIDs: []int64{}, Count: 0})
		status, index := multiFavoritesAPIGetForTest(t, env, alice)
		if status != http.StatusOK || index.Count != 0 || len(index.FolderAssignments) != 0 {
			t.Fatalf("%s: /api/favorites after removal = %+v", tc.name, index)
		}
	}

	// Once validation passes, a previously rejected new favorite is stored
	// with the default folder first (default pinned ahead of custom folders).
	status, body = postMultiFavoriteForTest(t, env, alice, "fresh", map[string]any{"favorited": true, "folder_ids": []int64{music.ID, aliceDefault}})
	requireMultiFavoriteStateForTest(t, status, body, multiFavoriteState{Filename: "fresh", Favorited: true, FolderID: aliceDefault, FolderName: "Default favorites", FolderIDs: []int64{aliceDefault, music.ID}, Count: 1})
}

// TestFavoriteFolderMutationsReturnAssignmentsAfterMembershipMoves checks that
// folder list/create/rename/reorder/delete responses include assignments and
// folder_assignments, that reordering re-evaluates the primary folder, and that
// deleting a folder moves memberships to the default folder while preserving
// other memberships and other users' data.
func TestFavoriteFolderMutationsReturnAssignmentsAfterMembershipMoves(t *testing.T) {
	env := newFavoritesTestEnv(t)
	for _, filename := range []string{"v1", "v2", "v3", "v4"} {
		seedFavoriteUpload(t, filename, "Video "+filename, "alice", true, true)
	}
	seedFavoriteUpload(t, "bob-only", "Bob Only", "bob", true, true)
	alice := env.newClient(t)
	bob := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")

	aliceDefault := defaultFolderIDForTest(t, env, alice)
	bobDefault := defaultFolderIDForTest(t, env, bob)
	study := createFavoriteFolderForTest(t, env, alice, "Study")
	music := createFavoriteFolderForTest(t, env, alice, "Music")
	bobFolder := createFavoriteFolderForTest(t, env, bob, "Bob Stuff")

	aliceSeed := []struct {
		filename  string
		folderIDs []int64
	}{
		{"v1", []int64{study.ID, music.ID}},
		{"v2", []int64{aliceDefault, study.ID}},
		{"v3", []int64{study.ID}},
		{"v4", []int64{music.ID}},
	}
	for _, seed := range aliceSeed {
		status, body := postMultiFavoriteForTest(t, env, alice, seed.filename, map[string]any{"favorited": true, "folder_ids": seed.folderIDs})
		if status != http.StatusOK || !body.Favorited || body.Error != "" {
			t.Fatalf("seed alice %s = %d %+v", seed.filename, status, body)
		}
	}
	for _, seed := range []struct {
		filename  string
		folderIDs []int64
	}{
		{"v1", []int64{bobFolder.ID}},
		{"v2", []int64{bobDefault, bobFolder.ID}},
		{"bob-only", []int64{bobFolder.ID}},
	} {
		status, body := postMultiFavoriteForTest(t, env, bob, seed.filename, map[string]any{"favorited": true, "folder_ids": seed.folderIDs})
		if status != http.StatusOK || !body.Favorited || body.Error != "" {
			t.Fatalf("seed bob %s = %d %+v", seed.filename, status, body)
		}
	}

	aliceAssignments := map[string]int64{"v1": study.ID, "v2": aliceDefault, "v3": study.ID, "v4": music.ID}
	aliceFolderAssignments := map[string][]int64{
		"v1": {study.ID, music.ID},
		"v2": {aliceDefault, study.ID},
		"v3": {study.ID},
		"v4": {music.ID},
	}

	// GET /api/favorite-folders carries the new assignment maps too.
	status, listed := multiFoldersRequestForTest(t, env, alice, http.MethodGet, "/api/favorite-folders", "", nil)
	requireFolderAssignmentsForTest(t, status, listed, []int64{aliceDefault, study.ID, music.ID}, aliceDefault, aliceAssignments, aliceFolderAssignments)

	// Create: keeps "folder" and includes both refreshed assignment maps.
	status, created := multiFolderPostForTest(t, env, alice, "/api/favorite-folders", map[string]any{"name": "Books"})
	requireFolderAssignmentsForTest(t, status, created, []int64{aliceDefault, study.ID, music.ID, created.Folder.ID}, aliceDefault, aliceAssignments, aliceFolderAssignments)
	if created.Folder.ID <= 0 || created.Folder.Name != "Books" || created.Folder.IsDefault {
		t.Fatalf("create folder payload = %+v", created.Folder)
	}
	books := created.Folder

	// Rename: folder ids and assignments stay stable.
	status, renamed := multiFolderPostForTest(t, env, alice, "/api/favorite-folders/"+strconv.FormatInt(music.ID, 10)+"/rename", map[string]any{"name": "Tunes"})
	requireFolderAssignmentsForTest(t, status, renamed, []int64{aliceDefault, study.ID, music.ID, books.ID}, aliceDefault, aliceAssignments, aliceFolderAssignments)
	if renamed.Folders[2].ID != music.ID || renamed.Folders[2].Name != "Tunes" {
		t.Fatalf("rename response folders = %+v, want Tunes at Music's slot", renamed.Folders)
	}

	// Reorder [Music, Study, Books]: multi-folder memberships are unchanged, but
	// the primary folder (legacy folder_id) follows the new display order.
	status, reordered := multiFolderPostForTest(t, env, alice, "/api/favorite-folders/reorder", map[string]any{"folder_ids": []int64{music.ID, study.ID, books.ID}})
	afterReorder := map[string]int64{"v1": music.ID, "v2": aliceDefault, "v3": study.ID, "v4": music.ID}
	afterReorderSets := map[string][]int64{
		"v1": {music.ID, study.ID},
		"v2": {aliceDefault, study.ID},
		"v3": {study.ID},
		"v4": {music.ID},
	}
	requireFolderAssignmentsForTest(t, status, reordered, []int64{aliceDefault, music.ID, study.ID, books.ID}, aliceDefault, afterReorder, afterReorderSets)
	// The favorite mutation response agrees with the new primary for v1.
	status, state := favoriteStateMultiForTest(t, env, alice, "v1")
	requireMultiFavoriteStateForTest(t, status, state, multiFavoriteState{Filename: "v1", Favorited: true, FolderID: music.ID, FolderName: "Tunes", FolderIDs: []int64{music.ID, study.ID}, Count: 2})

	// Delete Study: its memberships move to the default folder; other custom
	// memberships survive and favorites already in the default are not duplicated.
	status, deleted := multiFolderDeleteForTest(t, env, alice, study.ID)
	afterDelete := map[string]int64{"v1": aliceDefault, "v2": aliceDefault, "v3": aliceDefault, "v4": music.ID}
	afterDeleteSets := map[string][]int64{
		"v1": {aliceDefault, music.ID},
		"v2": {aliceDefault},
		"v3": {aliceDefault},
		"v4": {music.ID},
	}
	requireFolderAssignmentsForTest(t, status, deleted, []int64{aliceDefault, music.ID, books.ID}, aliceDefault, afterDelete, afterDeleteSets)

	// The delete response must not leak another user's favorites/folders.
	for _, filename := range []string{"bob-only"} {
		if _, ok := deleted.Assignments[filename]; ok {
			t.Fatalf("alice delete response leaked bob's favorite %q: %v", filename, deleted.Assignments)
		}
		if _, ok := deleted.FolderAssignments[filename]; ok {
			t.Fatalf("alice delete response leaked bob's favorite %q: %v", filename, deleted.FolderAssignments)
		}
	}

	// GET /api/favorites agrees with the delete response.
	status, index := multiFavoritesAPIGetForTest(t, env, alice)
	if status != http.StatusOK || index.Error != "" || index.Count != 4 || index.DefaultID != aliceDefault {
		t.Fatalf("alice /api/favorites after folder delete = %d %+v", status, index)
	}
	if !reflect.DeepEqual(index.Assignments, afterDelete) || !reflect.DeepEqual(index.FolderAssignments, afterDeleteSets) {
		t.Fatalf("alice /api/favorites after folder delete assignments = %v / %v, want %v / %v", index.Assignments, index.FolderAssignments, afterDelete, afterDeleteSets)
	}
	// The cross-folder count still counts distinct users: v1 has Alice (now in
	// two folders) and Bob (one folder), so the count is 2, not 3 or 4.
	status, v1 := favoriteStateMultiForTest(t, env, alice, "v1")
	requireMultiFavoriteStateForTest(t, status, v1, multiFavoriteState{Filename: "v1", Favorited: true, FolderID: aliceDefault, FolderName: "Default favorites", FolderIDs: []int64{aliceDefault, music.ID}, Count: 2})
	if status, v2 := favoriteStateMultiForTest(t, env, alice, "v2"); status != http.StatusOK || v2.Count != 2 || !reflect.DeepEqual(v2.FolderIDs, []int64{aliceDefault}) {
		t.Fatalf("v2 after folder delete = %d %+v, want default-only membership and count 2", status, v2)
	}

	// Bob's memberships, folders and index are untouched by Alice's mutations.
	bobAssignments := map[string]int64{"v1": bobFolder.ID, "v2": bobDefault, "bob-only": bobFolder.ID}
	bobFolderAssignments := map[string][]int64{
		"v1":       {bobFolder.ID},
		"v2":       {bobDefault, bobFolder.ID},
		"bob-only": {bobFolder.ID},
	}
	status, bobFolders := multiFoldersRequestForTest(t, env, bob, http.MethodGet, "/api/favorite-folders", "", nil)
	requireFolderAssignmentsForTest(t, status, bobFolders, []int64{bobDefault, bobFolder.ID}, bobDefault, bobAssignments, bobFolderAssignments)
	status, bobIndex := multiFavoritesAPIGetForTest(t, env, bob)
	if status != http.StatusOK || bobIndex.Count != 3 || bobIndex.DefaultID != bobDefault {
		t.Fatalf("bob /api/favorites after alice folder delete = %d %+v", status, bobIndex)
	}
	if !reflect.DeepEqual(bobIndex.Assignments, bobAssignments) || !reflect.DeepEqual(bobIndex.FolderAssignments, bobFolderAssignments) {
		t.Fatalf("bob /api/favorites assignments changed: %v / %v", bobIndex.Assignments, bobIndex.FolderAssignments)
	}
	for _, leaked := range []string{"v3", "v4"} {
		if _, ok := bobIndex.FolderAssignments[leaked]; ok {
			t.Fatalf("bob /api/favorites leaked alice's favorite %q", leaked)
		}
	}
	status, bobV2 := favoriteStateMultiForTest(t, env, bob, "v2")
	requireMultiFavoriteStateForTest(t, status, bobV2, multiFavoriteState{Filename: "v2", Favorited: true, FolderID: bobDefault, FolderName: "Default favorites", FolderIDs: []int64{bobDefault, bobFolder.ID}, Count: 2})

	// A folder created after the delete is appended and the response carries
	// the current assignments (including the default memberships added above).
	status, later := multiFolderPostForTest(t, env, alice, "/api/favorite-folders", map[string]any{"name": "Later"})
	requireFolderAssignmentsForTest(t, status, later, []int64{aliceDefault, music.ID, books.ID, later.Folder.ID}, aliceDefault, afterDelete, afterDeleteSets)
	if later.Folder.ID <= 0 || later.Folder.Name != "Later" {
		t.Fatalf("create Later payload = %+v", later.Folder)
	}

	// Deleting the remaining custom folders later moves the memberships of v1
	// and v4 (music) and v2/v3 (already default) to the default folder without
	// duplicates; Books (empty) disappears cleanly.
	if status, deleted := multiFolderDeleteForTest(t, env, alice, music.ID); status != http.StatusOK || deleted.Error != "" {
		t.Fatalf("delete Tunes = %d %+v", status, deleted)
	}
	afterMusicDelete := map[string]int64{"v1": aliceDefault, "v2": aliceDefault, "v3": aliceDefault, "v4": aliceDefault}
	afterMusicDeleteSets := map[string][]int64{
		"v1": {aliceDefault},
		"v2": {aliceDefault},
		"v3": {aliceDefault},
		"v4": {aliceDefault},
	}
	if status, deleted := multiFolderDeleteForTest(t, env, alice, books.ID); status != http.StatusOK || deleted.Error != "" || deleted.DefaultID != aliceDefault {
		t.Fatalf("delete Books = %d %+v", status, deleted)
	} else {
		requireFolderAssignmentsForTest(t, status, deleted, []int64{aliceDefault, later.Folder.ID}, aliceDefault, afterMusicDelete, afterMusicDeleteSets)
	}
}

// TestApplyFavoriteFolderMembershipsPopulatesPrimaryAndFullSet unit-tests the
// page decoration helper: each favorite gets its primary folder plus the full
// display-ordered membership set, and folder counts count memberships while the
// all-favorites total counts videos once.
func TestApplyFavoriteFolderMembershipsPopulatesPrimaryAndFullSet(t *testing.T) {
	folders := []store.FavoriteFolder{
		{ID: 1, IsDefault: true},
		{ID: 2, Name: "Study"},
		{ID: 3, Name: "Music"},
	}
	favorites := []store.Upload{
		{Filename: "alpha"},
		{Filename: "beta"},
		{Filename: "gamma"},
		{Filename: "delta"},
	}
	memberships := map[string][]int64{
		"alpha": {2, 3},
		"beta":  {1, 2},
		"gamma": nil,      // no mapping -> default fallback
		"delta": {3, 999}, // unknown folder filtered out
	}
	counts, assignments, folderAssignments := applyFavoriteFolderMemberships(favorites, folders, memberships, 1)

	wantPrimary := []int64{2, 1, 1, 3}
	wantSets := [][]int64{{2, 3}, {1, 2}, {1}, {3}}
	for i := range favorites {
		if favorites[i].FavoriteFolderID != wantPrimary[i] {
			t.Errorf("favorites[%d] (%s) primary = %d, want %d", i, favorites[i].Filename, favorites[i].FavoriteFolderID, wantPrimary[i])
		}
		if favorites[i].FavoriteFolderIDs == nil || !reflect.DeepEqual(favorites[i].FavoriteFolderIDs, wantSets[i]) {
			t.Errorf("favorites[%d] (%s) folder ids = %v, want %v", i, favorites[i].Filename, favorites[i].FavoriteFolderIDs, wantSets[i])
		}
	}
	wantCounts := map[int64]int{1: 2, 2: 2, 3: 2}
	if !reflect.DeepEqual(counts, wantCounts) {
		t.Errorf("folder counts = %v, want %v", counts, wantCounts)
	}
	if _, ok := counts[999]; ok {
		t.Errorf("stale folder 999 must not be counted: %v", counts)
	}
	// The "all" total is len(favorites) (= 4), while folder memberships sum to
	// 6 because alpha/beta are each in two folders.
	if len(favorites) != 4 {
		t.Errorf("favorites total = %d, want 4", len(favorites))
	}
	wantAssignments := map[string]int64{"alpha": 2, "beta": 1, "gamma": 1, "delta": 3}
	if !reflect.DeepEqual(assignments, wantAssignments) {
		t.Errorf("primary assignments = %v, want %v", assignments, wantAssignments)
	}
	wantFolderAssignments := map[string][]int64{
		"alpha": {2, 3},
		"beta":  {1, 2},
		"gamma": {1},
		"delta": {3},
	}
	if !reflect.DeepEqual(folderAssignments, wantFolderAssignments) {
		t.Errorf("folder assignments = %v, want %v", folderAssignments, wantFolderAssignments)
	}
}

// TestFavoritesPageMultiFolderCountsAndMemberships renders the real favorites
// page with multi-folder memberships and asserts the per-card membership
// attributes, trigger labels, folder counts (once per membership, never
// inflating the all total) and distinct-user favorite counts, before and after
// a folder reorder/delete.
func TestFavoritesPageMultiFolderCountsAndMemberships(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "alpha", "Alpha Video", "alice", true, true)
	seedFavoriteUpload(t, "beta", "Beta Video", "bob", true, true)
	seedFavoriteUpload(t, "gamma", "Gamma Video", "alice", true, true)
	seedFavoriteUpload(t, "delta", "Delta Video", "alice", true, true)
	alice := env.newClient(t)
	bob := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")

	aliceDefault := defaultFolderIDForTest(t, env, alice)
	bobDefault := defaultFolderIDForTest(t, env, bob)
	study := createFavoriteFolderForTest(t, env, alice, "Study")
	music := createFavoriteFolderForTest(t, env, alice, "Music")
	bobFolder := createFavoriteFolderForTest(t, env, bob, "Bob Stuff")

	type favoriteSeed struct {
		client    *http.Client
		filename  string
		folderIDs []int64
	}
	for _, seed := range []favoriteSeed{
		{alice, "alpha", []int64{study.ID, music.ID}},
		{alice, "beta", []int64{aliceDefault, study.ID}},
		{alice, "gamma", []int64{study.ID}},
		{alice, "delta", []int64{aliceDefault}},
		{bob, "alpha", []int64{bobFolder.ID}},
	} {
		status, body := postMultiFavoriteForTest(t, env, seed.client, seed.filename, map[string]any{"favorited": true, "folder_ids": seed.folderIDs})
		if status != http.StatusOK || !body.Favorited || body.Error != "" {
			t.Fatalf("seed %s = %d %+v", seed.filename, status, body)
		}
	}

	// Helper asserting the rendered card contract for one favorite.
	assertCard := func(t *testing.T, page, filename string, wantPrimary int64, wantFolders []int64, wantTrigger string) {
		t.Helper()
		wantFolderStrings := make([]string, 0, len(wantFolders))
		for _, id := range wantFolders {
			wantFolderStrings = append(wantFolderStrings, strconv.FormatInt(id, 10))
		}
		card := favoriteCardTagForTest(t, page, filename)
		if got := tagAttrForTest(t, card, "data-favorite-folder"); got != strconv.FormatInt(wantPrimary, 10) {
			t.Errorf("card %s data-favorite-folder = %q, want primary %d", filename, got, wantPrimary)
		}
		if got := favoriteCardFoldersFromPage(t, page, filename); !reflect.DeepEqual(got, wantFolderStrings) {
			t.Errorf("card %s data-favorite-folders = %v, want %v (display order)", filename, got, wantFolderStrings)
		}
		if got := favoriteCardTriggerTextForTest(t, page, filename); got != wantTrigger {
			t.Errorf("card %s trigger text = %q, want %q", filename, got, wantTrigger)
		}
		trigger := favoriteCardTriggerTagForTest(t, page, filename)
		if tagAttrForTest(t, trigger, "aria-haspopup") != "menu" || tagAttrForTest(t, trigger, "aria-expanded") != "false" {
			t.Errorf("card %s trigger should open a collapsed menu: %q", filename, trigger)
		}
	}

	resp, page := env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alice /favorites = %d", resp.StatusCode)
	}
	// Card order is newest favorite first; each video is rendered once even
	// when it belongs to several folders.
	if got := favoriteCardOrderForTest(t, page); strings.Join(got, ",") != "delta,gamma,beta,alpha" {
		t.Fatalf("favorite card order = %v, want delta,gamma,beta,alpha", got)
	}
	if got := strings.Count(page, `data-favorite-card="`); got != 4 {
		t.Fatalf("favorite cards = %d, want 4 unique videos", got)
	}
	// Folder counts: each visible favorite counts once per folder it belongs to,
	// but the "all" total counts videos once (4), not memberships (6).
	for _, tc := range []struct {
		folderID string
		want     int
	}{
		{"all", 4},
		{strconv.FormatInt(aliceDefault, 10), 2},
		{strconv.FormatInt(study.ID, 10), 3},
		{strconv.FormatInt(music.ID, 10), 1},
	} {
		if got := favoriteFolderCountValueForTest(t, page, tc.folderID); got != tc.want {
			t.Errorf("folder %s tab count = %d, want %d", tc.folderID, got, tc.want)
		}
	}
	// Cards expose primary + full sorted membership list and the primary folder
	// label on the multi-select trigger.
	assertCard(t, page, "alpha", study.ID, []int64{study.ID, music.ID}, "Study")
	assertCard(t, page, "beta", aliceDefault, []int64{aliceDefault, study.ID}, "Default favorites")
	assertCard(t, page, "gamma", study.ID, []int64{study.ID}, "Study")
	assertCard(t, page, "delta", aliceDefault, []int64{aliceDefault}, "Default favorites")
	if got := strings.Count(page, `data-favorite-folder-trigger="`); got != 4 {
		t.Errorf("folder trigger buttons = %d, want 4", got)
	}
	if strings.Contains(page, `data-favorite-move="`) || strings.Contains(page, "</option>") {
		t.Error("favorites page should not render the legacy single-folder select")
	}
	// Distinct-user counts: alpha was favorited by Alice (two memberships) and
	// Bob (one), so it reads 2; the others have one distinct user.
	for filename, want := range map[string]string{
		"alpha": "Favorited by 2", "beta": "Favorited by 1", "gamma": "Favorited by 1", "delta": "Favorited by 1",
	} {
		if !strings.Contains(page, `<span data-favorite-count-text="`+filename+`">`+want+`</span>`) {
			t.Errorf("favorite count text for %s missing %q", filename, want)
		}
	}
	if got := strings.Count(page, `data-favorite-count-text="`); got != 4 {
		t.Errorf("favorite count text nodes = %d, want 4", got)
	}
	wantFolders := []favoriteFolderJSONTest{
		{ID: aliceDefault, Name: "Default favorites", IsDefault: true},
		{ID: study.ID, Name: "Study", IsDefault: false},
		{ID: music.ID, Name: "Music", IsDefault: false},
	}
	if got := favoriteFoldersDataFromPageForTest(t, page); !reflect.DeepEqual(got, wantFolders) {
		t.Fatalf("alice favoriteFoldersData = %+v, want %+v", got, wantFolders)
	}

	// /api/favorites returns the same four videos, distinct count and both
	// assignment maps (visible favorites only).
	status, index := multiFavoritesAPIGetForTest(t, env, alice)
	if status != http.StatusOK || index.Error != "" || index.Count != 4 || index.DefaultID != aliceDefault {
		t.Fatalf("alice /api/favorites = %d %+v", status, index)
	}
	if got := strings.Join(index.Favorites, ","); got != "delta,gamma,beta,alpha" {
		t.Fatalf("alice /api/favorites favorites = %v", index.Favorites)
	}
	wantAssignments := map[string]int64{"alpha": study.ID, "beta": aliceDefault, "gamma": study.ID, "delta": aliceDefault}
	wantFolderAssignments := map[string][]int64{
		"alpha": {study.ID, music.ID},
		"beta":  {aliceDefault, study.ID},
		"gamma": {study.ID},
		"delta": {aliceDefault},
	}
	if !reflect.DeepEqual(index.Assignments, wantAssignments) || !reflect.DeepEqual(index.FolderAssignments, wantFolderAssignments) {
		t.Fatalf("alice /api/favorites assignments = %v / %v, want %v / %v", index.Assignments, index.FolderAssignments, wantAssignments, wantFolderAssignments)
	}

	// Reorder [Music, Study]: memberships are untouched, counts stay the same,
	// and the primary folder of a multi-folder favorite follows display order.
	status, reordered := multiFolderPostForTest(t, env, alice, "/api/favorite-folders/reorder", map[string]any{"folder_ids": []int64{music.ID, study.ID}})
	if status != http.StatusOK || reordered.Error != "" {
		t.Fatalf("reorder alice = %d %+v", status, reordered)
	}
	wantAfterReorderAssignments := map[string]int64{"alpha": music.ID, "beta": aliceDefault, "gamma": study.ID, "delta": aliceDefault}
	wantAfterReorderSets := map[string][]int64{
		"alpha": {music.ID, study.ID},
		"beta":  {aliceDefault, study.ID},
		"gamma": {study.ID},
		"delta": {aliceDefault},
	}
	if !reflect.DeepEqual(reordered.Assignments, wantAfterReorderAssignments) || !reflect.DeepEqual(reordered.FolderAssignments, wantAfterReorderSets) {
		t.Fatalf("reorder response assignments = %v / %v", reordered.Assignments, reordered.FolderAssignments)
	}
	resp, page = env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alice /favorites after reorder = %d", resp.StatusCode)
	}
	assertCard(t, page, "alpha", music.ID, []int64{music.ID, study.ID}, "Music")
	assertCard(t, page, "beta", aliceDefault, []int64{aliceDefault, study.ID}, "Default favorites")
	assertCard(t, page, "gamma", study.ID, []int64{study.ID}, "Study")
	assertCard(t, page, "delta", aliceDefault, []int64{aliceDefault}, "Default favorites")
	for _, tc := range []struct {
		folderID string
		want     int
	}{
		{"all", 4},
		{strconv.FormatInt(aliceDefault, 10), 2},
		{strconv.FormatInt(study.ID, 10), 3},
		{strconv.FormatInt(music.ID, 10), 1},
	} {
		if got := favoriteFolderCountValueForTest(t, page, tc.folderID); got != tc.want {
			t.Errorf("after reorder folder %s tab count = %d, want %d", tc.folderID, got, tc.want)
		}
	}

	// Delete Study: alpha keeps Music and gains the default membership (primary
	// default), beta also drops its Study membership, gamma moves to default.
	status, deleted := multiFolderDeleteForTest(t, env, alice, study.ID)
	if status != http.StatusOK || deleted.Error != "" {
		t.Fatalf("delete Study = %d %+v", status, deleted)
	}
	wantAfterDeleteAssignments := map[string]int64{"alpha": aliceDefault, "beta": aliceDefault, "gamma": aliceDefault, "delta": aliceDefault}
	wantAfterDeleteSets := map[string][]int64{
		"alpha": {aliceDefault, music.ID},
		"beta":  {aliceDefault},
		"gamma": {aliceDefault},
		"delta": {aliceDefault},
	}
	if !reflect.DeepEqual(deleted.Assignments, wantAfterDeleteAssignments) || !reflect.DeepEqual(deleted.FolderAssignments, wantAfterDeleteSets) {
		t.Fatalf("delete Study response assignments = %v / %v", deleted.Assignments, deleted.FolderAssignments)
	}
	resp, page = env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alice /favorites after folder delete = %d", resp.StatusCode)
	}
	if got := favoriteCardOrderForTest(t, page); strings.Join(got, ",") != "delta,gamma,beta,alpha" {
		t.Fatalf("card order after folder delete = %v, want delta,gamma,beta,alpha", got)
	}
	assertCard(t, page, "alpha", aliceDefault, []int64{aliceDefault, music.ID}, "Default favorites")
	assertCard(t, page, "beta", aliceDefault, []int64{aliceDefault}, "Default favorites")
	assertCard(t, page, "gamma", aliceDefault, []int64{aliceDefault}, "Default favorites")
	assertCard(t, page, "delta", aliceDefault, []int64{aliceDefault}, "Default favorites")
	for _, tc := range []struct {
		folderID string
		want     int
	}{
		{"all", 4},
		{strconv.FormatInt(aliceDefault, 10), 4},
		{strconv.FormatInt(music.ID, 10), 1},
	} {
		if got := favoriteFolderCountValueForTest(t, page, tc.folderID); got != tc.want {
			t.Errorf("after folder delete folder %s tab count = %d, want %d", tc.folderID, got, tc.want)
		}
	}
	if strings.Contains(page, `data-folder-tab="`+strconv.FormatInt(study.ID, 10)+`"`) || strings.Contains(page, ">Study<") {
		t.Error("deleted Study folder is still rendered")
	}
	// Counts are still distinct users after memberships moved.
	if !strings.Contains(page, `<span data-favorite-count-text="alpha">Favorited by 2</span>`) {
		t.Error("alpha should still report 2 distinct users after folder delete")
	}
	for filename, want := range map[string]string{"beta": "Favorited by 1", "gamma": "Favorited by 1", "delta": "Favorited by 1"} {
		if !strings.Contains(page, `<span data-favorite-count-text="`+filename+`">`+want+`</span>`) {
			t.Errorf("after folder delete favorite count for %s missing %q", filename, want)
		}
	}
	// /api/favorites agrees with the rendered page after the move.
	status, index = multiFavoritesAPIGetForTest(t, env, alice)
	if status != http.StatusOK || index.Count != 4 || !reflect.DeepEqual(index.Assignments, wantAfterDeleteAssignments) || !reflect.DeepEqual(index.FolderAssignments, wantAfterDeleteSets) {
		t.Fatalf("alice /api/favorites after folder delete = %d %+v", status, index)
	}

	// Bob's page only exposes his own favorite, folder and single membership,
	// while alpha's cross-user count reflects both users.
	resp, bobPage := env.request(t, bob, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bob /favorites = %d", resp.StatusCode)
	}
	if got := favoriteCardOrderForTest(t, bobPage); strings.Join(got, ",") != "alpha" {
		t.Fatalf("bob favorite cards = %v, want alpha only", got)
	}
	assertCard(t, bobPage, "alpha", bobFolder.ID, []int64{bobFolder.ID}, "Bob Stuff")
	for _, tc := range []struct {
		folderID string
		want     int
	}{
		{"all", 1},
		{strconv.FormatInt(bobDefault, 10), 0},
		{strconv.FormatInt(bobFolder.ID, 10), 1},
	} {
		if got := favoriteFolderCountValueForTest(t, bobPage, tc.folderID); got != tc.want {
			t.Errorf("bob page folder %s tab count = %d, want %d", tc.folderID, got, tc.want)
		}
	}
	if !strings.Contains(bobPage, `<span data-favorite-count-text="alpha">Favorited by 2</span>`) {
		t.Error("bob page should show alpha's distinct-user count of 2")
	}
	for _, banned := range []string{">Study<", ">Music<", `data-favorite-card="beta"`, `data-favorite-card="gamma"`, `data-favorite-card="delta"`} {
		if strings.Contains(bobPage, banned) {
			t.Errorf("bob favorites page must not expose %q", banned)
		}
	}
}
