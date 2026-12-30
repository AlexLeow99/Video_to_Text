package web

import (
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func favoriteCardFolderForTest(t *testing.T, page, filename string) int64 {
	t.Helper()
	re := regexp.MustCompile(`(?s)data-favorite-card="` + regexp.QuoteMeta(filename) + `"[^>]*data-favorite-folder="(\d+)"`)
	match := re.FindStringSubmatch(page)
	if match == nil {
		t.Fatalf("favorite card %q or its data-favorite-folder was not found", filename)
	}
	id, err := strconv.ParseInt(match[1], 10, 64)
	if err != nil {
		t.Fatalf("favorite card %q folder id %q: %v", filename, match[1], err)
	}
	return id
}

func TestFavoritesPageFoldersCountsAndAssignments(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "alpha", "Alpha Video", "alice", true, true)
	seedFavoriteUpload(t, "beta", "Beta Video", "bob", true, true)
	seedFavoriteUpload(t, "gamma", "Gamma Video", "alice", true, true)
	seedFavoriteUpload(t, "draft", "Draft Video", "alice", true, false)
	alice := env.newClient(t)
	bob := env.newClient(t)
	carol := env.newClient(t)
	dave := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")
	env.register(t, carol, "carol")
	env.register(t, dave, "dave")

	aliceDefault := defaultFolderIDForTest(t, env, alice)
	bobDefault := defaultFolderIDForTest(t, env, bob)
	carolDefault := defaultFolderIDForTest(t, env, carol)
	study := createFavoriteFolderForTest(t, env, alice, "Study")
	music := createFavoriteFolderForTest(t, env, alice, "Music")
	bobList := createFavoriteFolderForTest(t, env, bob, "Bob List")

	favorite := func(t *testing.T, client *http.Client, filename string, folderID *int64, wantCount int) {
		t.Helper()
		status, body := setFavoriteInFolderForTest(t, env, client, filename, true, folderID)
		if status != http.StatusOK || !body.Favorited || body.Error != "" || body.Filename != filename || body.Count != wantCount {
			t.Fatalf("favorite %s = %d %+v, want count %d", filename, status, body, wantCount)
		}
	}
	// Alice: alpha -> Study, beta -> Music, gamma -> default, draft (owner
	// preview) -> Study. Carol and Bob add the cross-user counts.
	favorite(t, alice, "alpha", &study.ID, 1)
	favorite(t, alice, "beta", &music.ID, 1)
	favorite(t, alice, "gamma", &aliceDefault, 1)
	favorite(t, alice, "draft", &study.ID, 1)
	favorite(t, carol, "alpha", &carolDefault, 2)
	favorite(t, carol, "beta", &carolDefault, 2)
	favorite(t, bob, "beta", &bobList.ID, 3)

	resp, page := env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alice /favorites = %d", resp.StatusCode)
	}
	for _, want := range []string{
		`id="favoritesPage"`, `id="favoritesCount">4 saved<`, `href="/watch-later"`,
		`id="localCacheSection"`, `href="/offline"`, `id="favoriteFoldersData"`,
		`id="folderManageToggle"`, `id="folderManagePanel"`, `id="folderCreateForm"`,
		`id="favoriteEmptyState"`, `id="favoriteFolderEmptyState"`, `/static/favorites.js`, `/static/cache.js`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("favorites page missing %q", want)
		}
	}

	// Card order is newest favorite first; each card carries the folder id used
	// by client-side filtering and the folder selector.
	if got := favoriteCardOrderForTest(t, page); strings.Join(got, ",") != "draft,gamma,beta,alpha" {
		t.Fatalf("favorite card order = %v, want draft,gamma,beta,alpha", got)
	}
	for filename, wantFolder := range map[string]int64{
		"alpha": study.ID, "beta": music.ID, "gamma": aliceDefault, "draft": study.ID,
	} {
		if got := favoriteCardFolderForTest(t, page, filename); got != wantFolder {
			t.Errorf("card %s data-favorite-folder = %d, want %d", filename, got, wantFolder)
		}
	}

	// Folder tabs: all, default, then custom folders with visible counts.
	if got := favoriteFolderCountValueForTest(t, page, "all"); got != 4 {
		t.Errorf("all tab count = %d, want 4", got)
	}
	for _, tc := range []struct {
		folderID string
		want     int
	}{
		{strconv.FormatInt(aliceDefault, 10), 1},
		{strconv.FormatInt(study.ID, 10), 2},
		{strconv.FormatInt(music.ID, 10), 1},
	} {
		if got := favoriteFolderCountValueForTest(t, page, tc.folderID); got != tc.want {
			t.Errorf("folder %s tab count = %d, want %d", tc.folderID, got, tc.want)
		}
	}
	allTab := folderTabTagForTest(t, page, "all")
	if !strings.Contains(tagAttrForTest(t, allTab, "class"), "is-active") || tagAttrForTest(t, allTab, "aria-selected") != "true" {
		t.Fatalf("all tab should be active: %q", allTab)
	}
	studyTab := folderTabTagForTest(t, page, strconv.FormatInt(study.ID, 10))
	if strings.Contains(tagAttrForTest(t, studyTab, "class"), "is-active") || tagAttrForTest(t, studyTab, "aria-selected") != "false" {
		t.Fatalf("custom tab should not be active by default: %q", studyTab)
	}
	if !strings.Contains(page, `<span class="folder-tab-name">Study</span>`) || !strings.Contains(page, `<span class="folder-default-badge">Default</span>`) {
		t.Error("folder tabs should show custom names and the default badge")
	}

	// Every card has a multi-folder trigger button. The card exposes its full
	// membership set (single-folder here) and the trigger shows the primary
	// folder, so the trigger text distinguishes the cards.
	if got := strings.Count(page, `data-favorite-folder-trigger="`); got != 4 {
		t.Errorf("folder triggers = %d, want 4", got)
	}
	if got := strings.Count(page, `data-favorite-folder-trigger-text>`); got != 4 {
		t.Errorf("folder trigger labels = %d, want 4", got)
	}
	for _, tc := range []struct {
		filename    string
		folderID    int64
		triggerText string
	}{
		{"alpha", study.ID, "Study"},
		{"beta", music.ID, "Music"},
		{"gamma", aliceDefault, "Default favorites"},
		{"draft", study.ID, "Study"},
	} {
		card := favoriteCardTagForTest(t, page, tc.filename)
		wantFolder := strconv.FormatInt(tc.folderID, 10)
		if got := tagAttrForTest(t, card, "data-favorite-folder"); got != wantFolder {
			t.Errorf("card %s primary folder = %q, want %s", tc.filename, got, wantFolder)
		}
		if got := favoriteCardFoldersFromPage(t, page, tc.filename); !reflect.DeepEqual(got, []string{wantFolder}) {
			t.Errorf("card %s membership set = %v, want [%s]", tc.filename, got, wantFolder)
		}
		if got := favoriteCardTriggerTextForTest(t, page, tc.filename); got != tc.triggerText {
			t.Errorf("card %s trigger text = %q, want %q", tc.filename, got, tc.triggerText)
		}
		trigger := favoriteCardTriggerTagForTest(t, page, tc.filename)
		if tagAttrForTest(t, trigger, "aria-haspopup") != "menu" || tagAttrForTest(t, trigger, "aria-expanded") != "false" ||
			tagAttrForTest(t, trigger, "data-favorite-folder-trigger-title") == "" {
			t.Errorf("card %s trigger attributes are wrong: %q", tc.filename, trigger)
		}
	}
	if strings.Contains(page, `data-favorite-move="`) || strings.Contains(page, "</option>") {
		t.Error("favorites page should no longer render the legacy single-folder select")
	}

	// Cross-folder total counts are distinct users, not folder rows.
	for filename, want := range map[string]string{
		"alpha": "Favorited by 2", "beta": "Favorited by 3", "gamma": "Favorited by 1", "draft": "Favorited by 1",
	} {
		if !strings.Contains(page, `<span data-favorite-count-text="`+filename+`">`+want+`</span>`) {
			t.Errorf("favorite count text for %s missing %q", filename, want)
		}
	}
	if got := strings.Count(page, `data-favorite-count-text="`); got != 4 {
		t.Errorf("favorite count text nodes = %d, want 4", got)
	}

	// Non-empty page: grid visible, both empty states hidden.
	if tagHasHiddenForTest(t, page, "favoritesGrid") {
		t.Error("favoritesGrid should be visible")
	}
	if !tagHasHiddenForTest(t, page, "favoriteEmptyState") {
		t.Error("favoriteEmptyState should be hidden when favorites exist")
	}
	if !tagHasHiddenForTest(t, page, "favoriteFolderEmptyState") {
		t.Error("favoriteFolderEmptyState should start hidden")
	}
	if !tagHasHiddenForTest(t, page, "folderManagePanel") {
		t.Error("folderManagePanel should start hidden")
	}
	if tagAttrForTest(t, elementTagByID(t, page, "folderManageToggle"), "aria-expanded") != "false" {
		t.Error("folderManageToggle should start collapsed")
	}

	// Folder management: the default row is pinned and locked; custom rows
	// expose a drag handle plus icon-only rename/delete buttons. The rename
	// input is created client-side after clicking the pencil icon, so server
	// HTML must not render an inline input.
	defaultRow := folderManageRowForTest(t, page, strconv.FormatInt(aliceDefault, 10))
	if !strings.Contains(defaultRow, "Default favorites") || !strings.Contains(defaultRow, "folder-default-badge") {
		t.Errorf("default manage row is missing its localized name/badge: %q", defaultRow)
	}
	if !strings.Contains(defaultRow, "folder-row-pin") {
		t.Errorf("default manage row is missing its pin indicator: %q", defaultRow)
	}
	for _, banned := range []string{"data-folder-drag", "data-folder-rename", "data-folder-delete", "data-folder-rename-input"} {
		if strings.Contains(defaultRow, banned) {
			t.Errorf("default manage row must not expose %s: %q", banned, defaultRow)
		}
	}
	for _, folder := range []favoriteFolderJSONTest{study, music} {
		id := strconv.FormatInt(folder.ID, 10)
		row := folderManageRowForTest(t, page, id)
		for _, want := range []string{
			`data-folder-drag="` + id + `"`,
			`data-folder-rename="` + id + `"`,
			`data-folder-delete="` + id + `"`,
			`>` + folder.Name + `</span>`,
		} {
			if !strings.Contains(row, want) {
				t.Errorf("manage row for %s missing %q: %q", folder.Name, want, row)
			}
		}
		if strings.Contains(row, "data-folder-rename-input") || strings.Contains(row, "<input") {
			t.Errorf("manage row for %s must not render an inline rename input: %q", folder.Name, row)
		}
	}
	if got := strings.Count(page, `data-folder-row="`); got != 3 {
		t.Errorf("manage rows = %d, want 3", got)
	}

	// The embedded folder JSON drives the client-side picker/management UI.
	wantFolders := []favoriteFolderJSONTest{
		{ID: aliceDefault, Name: "Default favorites", IsDefault: true},
		{ID: study.ID, Name: "Study", IsDefault: false},
		{ID: music.ID, Name: "Music", IsDefault: false},
	}
	if got := favoriteFoldersDataFromPageForTest(t, page); !reflect.DeepEqual(got, wantFolders) {
		t.Fatalf("alice favoriteFoldersData = %+v, want %+v", got, wantFolders)
	}

	// /api/favorites returns the same folders and assignments the page used.
	status, index := favoritesAPIGetForTest(t, env, alice)
	if status != http.StatusOK || index.Error != "" {
		t.Fatalf("alice /api/favorites = %d error=%q", status, index.Error)
	}
	if index.Count != 4 || strings.Join(index.Favorites, ",") != "draft,gamma,beta,alpha" {
		t.Fatalf("alice favorites = %v count=%d", index.Favorites, index.Count)
	}
	if index.DefaultID != aliceDefault || !reflect.DeepEqual(index.Folders, wantFolders) {
		t.Fatalf("alice API folders = %+v default=%d", index.Folders, index.DefaultID)
	}
	wantAssignments := map[string]int64{
		"alpha": study.ID, "beta": music.ID, "gamma": aliceDefault, "draft": study.ID,
	}
	if !reflect.DeepEqual(index.Assignments, wantAssignments) {
		t.Fatalf("alice API assignments = %v, want %v", index.Assignments, wantAssignments)
	}

	// Bob's page and API only expose Bob's own folders, assignments and cards.
	resp, bobPage := env.request(t, bob, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bob /favorites = %d", resp.StatusCode)
	}
	if got := favoriteCardOrderForTest(t, bobPage); strings.Join(got, ",") != "beta" {
		t.Fatalf("bob favorite cards = %v, want beta", got)
	}
	if got := favoriteCardFolderForTest(t, bobPage, "beta"); got != bobList.ID {
		t.Errorf("bob beta folder = %d, want Bob List %d", got, bobList.ID)
	}
	if !strings.Contains(bobPage, `id="favoritesCount">1 saved<`) {
		t.Error("bob favorites count should be 1 saved")
	}
	if got := favoriteFolderCountValueForTest(t, bobPage, "all"); got != 1 {
		t.Errorf("bob all tab count = %d, want 1", got)
	}
	if got := favoriteFolderCountValueForTest(t, bobPage, strconv.FormatInt(bobList.ID, 10)); got != 1 {
		t.Errorf("bob custom tab count = %d, want 1", got)
	}
	if got := favoriteFolderCountValueForTest(t, bobPage, strconv.FormatInt(bobDefault, 10)); got != 0 {
		t.Errorf("bob default tab count = %d, want 0", got)
	}
	if !strings.Contains(bobPage, `<span data-favorite-count-text="beta">Favorited by 3</span>`) {
		t.Error("bob page should show the cross-user favorite count for beta")
	}
	if strings.Contains(bobPage, ">Study<") || strings.Contains(bobPage, ">Music<") || strings.Contains(bobPage, ">Alice") {
		t.Error("bob favorites page must not expose Alice's folders")
	}
	if got := strings.Count(bobPage, `data-folder-row="`); got != 2 {
		t.Errorf("bob manage rows = %d, want 2", got)
	}
	wantBobFolders := []favoriteFolderJSONTest{
		{ID: bobDefault, Name: "Default favorites", IsDefault: true},
		{ID: bobList.ID, Name: "Bob List", IsDefault: false},
	}
	if got := favoriteFoldersDataFromPageForTest(t, bobPage); !reflect.DeepEqual(got, wantBobFolders) {
		t.Fatalf("bob favoriteFoldersData = %+v, want %+v", got, wantBobFolders)
	}
	status, bobIndex := favoritesAPIGetForTest(t, env, bob)
	if status != http.StatusOK || bobIndex.Count != 1 || strings.Join(bobIndex.Favorites, ",") != "beta" {
		t.Fatalf("bob API favorites = %+v", bobIndex)
	}
	if !reflect.DeepEqual(bobIndex.Assignments, map[string]int64{"beta": bobList.ID}) || !reflect.DeepEqual(bobIndex.Folders, wantBobFolders) {
		t.Fatalf("bob API folders/assignments = %+v / %v", bobIndex.Folders, bobIndex.Assignments)
	}

	// Deleting Study moves its favorites (alpha, draft) to the default folder;
	// cards, tabs, selectors, management rows and assignments all follow.
	status, deleted := deleteFavoriteFolderForTest(t, env, alice, study.ID)
	if status != http.StatusOK || deleted.Error != "" || len(deleted.Folders) != 2 || deleted.Folders[0].ID != aliceDefault {
		t.Fatalf("delete Study = %d %+v", status, deleted)
	}
	resp, page = env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alice /favorites after folder delete = %d", resp.StatusCode)
	}
	if got := favoriteCardOrderForTest(t, page); strings.Join(got, ",") != "draft,gamma,beta,alpha" {
		t.Fatalf("card order after folder delete = %v", got)
	}
	for filename, wantFolder := range map[string]int64{
		"alpha": aliceDefault, "draft": aliceDefault, "gamma": aliceDefault, "beta": music.ID,
	} {
		if got := favoriteCardFolderForTest(t, page, filename); got != wantFolder {
			t.Errorf("after folder delete card %s folder = %d, want %d", filename, got, wantFolder)
		}
	}
	if got := favoriteFolderCountValueForTest(t, page, "all"); got != 4 {
		t.Errorf("all tab count after folder delete = %d, want 4", got)
	}
	for _, tc := range []struct {
		folderID string
		want     int
	}{
		{strconv.FormatInt(aliceDefault, 10), 3},
		{strconv.FormatInt(music.ID, 10), 1},
	} {
		if got := favoriteFolderCountValueForTest(t, page, tc.folderID); got != tc.want {
			t.Errorf("after folder delete folder %s count = %d, want %d", tc.folderID, got, tc.want)
		}
	}
	if strings.Contains(page, `data-folder-tab="`+strconv.FormatInt(study.ID, 10)+`"`) || strings.Contains(page, ">Study<") {
		t.Error("deleted Study folder is still rendered")
	}
	for _, filename := range []string{"alpha", "draft", "gamma"} {
		if got := favoriteCardTriggerTextForTest(t, page, filename); got != "Default favorites" {
			t.Errorf("card %s trigger text after folder delete = %q, want Default favorites", filename, got)
		}
		if got := favoriteCardFoldersFromPage(t, page, filename); !reflect.DeepEqual(got, []string{strconv.FormatInt(aliceDefault, 10)}) {
			t.Errorf("card %s membership set after folder delete = %v, want [%d]", filename, got, aliceDefault)
		}
	}
	if got := favoriteCardTriggerTextForTest(t, page, "beta"); got != "Music" {
		t.Errorf("beta trigger text after folder delete = %q, want Music", got)
	}
	if got := favoriteCardFoldersFromPage(t, page, "beta"); !reflect.DeepEqual(got, []string{strconv.FormatInt(music.ID, 10)}) {
		t.Errorf("beta membership set after folder delete = %v, want [%d]", got, music.ID)
	}
	deletedID := strconv.FormatInt(study.ID, 10)
	for _, card := range []string{"alpha", "draft", "gamma", "beta"} {
		got := strings.Join(favoriteCardFoldersFromPage(t, page, card), ",")
		if strings.Contains(","+got+",", ","+deletedID+",") {
			t.Errorf("card %s still references deleted folder %d: %q", card, study.ID, got)
		}
	}
	if got := strings.Count(page, `data-folder-row="`); got != 2 {
		t.Errorf("manage rows after folder delete = %d, want 2", got)
	}
	wantFoldersAfterDelete := []favoriteFolderJSONTest{
		{ID: aliceDefault, Name: "Default favorites", IsDefault: true},
		{ID: music.ID, Name: "Music", IsDefault: false},
	}
	if got := favoriteFoldersDataFromPageForTest(t, page); !reflect.DeepEqual(got, wantFoldersAfterDelete) {
		t.Fatalf("favoriteFoldersData after folder delete = %+v, want %+v", got, wantFoldersAfterDelete)
	}
	for filename, want := range map[string]string{
		"alpha": "Favorited by 2", "beta": "Favorited by 3", "gamma": "Favorited by 1", "draft": "Favorited by 1",
	} {
		if !strings.Contains(page, `<span data-favorite-count-text="`+filename+`">`+want+`</span>`) {
			t.Errorf("favorite count text for %s changed after folder delete", filename)
		}
	}
	status, index = favoritesAPIGetForTest(t, env, alice)
	if status != http.StatusOK || index.Count != 4 {
		t.Fatalf("alice API after folder delete = %d %+v", status, index)
	}
	wantAssignmentsAfterDelete := map[string]int64{
		"alpha": aliceDefault, "draft": aliceDefault, "gamma": aliceDefault, "beta": music.ID,
	}
	if !reflect.DeepEqual(index.Assignments, wantAssignmentsAfterDelete) || !reflect.DeepEqual(index.Folders, wantFoldersAfterDelete) || index.DefaultID != aliceDefault {
		t.Fatalf("alice API after folder delete folders=%+v assignments=%v", index.Folders, index.Assignments)
	}

	// Creating another folder adds an empty tab and management row without
	// disturbing existing cards.
	later := createFavoriteFolderForTest(t, env, alice, "Later")
	resp, page = env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alice /favorites after create = %d", resp.StatusCode)
	}
	if got := favoriteFolderCountValueForTest(t, page, strconv.FormatInt(later.ID, 10)); got != 0 {
		t.Errorf("new folder tab count = %d, want 0", got)
	}
	if got := favoriteFolderCountValueForTest(t, page, "all"); got != 4 {
		t.Errorf("all tab count after create = %d, want 4", got)
	}
	if got := favoriteCardFolderForTest(t, page, "alpha"); got != aliceDefault {
		t.Errorf("card alpha folder changed after create: %d", got)
	}
	if !strings.Contains(page, `data-folder-rename="`+strconv.FormatInt(later.ID, 10)+`"`) {
		t.Error("new folder missing from management list")
	}
	wantFoldersWithLater := append(append([]favoriteFolderJSONTest{}, wantFoldersAfterDelete...), favoriteFolderJSONTest{ID: later.ID, Name: "Later", IsDefault: false})
	if got := favoriteFoldersDataFromPageForTest(t, page); !reflect.DeepEqual(got, wantFoldersWithLater) {
		t.Fatalf("favoriteFoldersData after create = %+v, want %+v", got, wantFoldersWithLater)
	}

	// A user with no favorites sees the empty state, an empty grid, and only
	// the locked default folder.
	resp, davePage := env.request(t, dave, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dave /favorites = %d", resp.StatusCode)
	}
	for _, want := range []string{
		`id="favoritesCount">0 saved<`, "No favorites yet",
		"Open any video and choose a favorites folder to save it here.",
		`id="favoriteEmptyState"`, `id="favoritesGrid"`, `id="folderCreateForm"`, "Default favorites",
	} {
		if !strings.Contains(davePage, want) {
			t.Errorf("empty favorites page missing %q", want)
		}
	}
	if got := favoriteCardOrderForTest(t, davePage); len(got) != 0 {
		t.Errorf("dave favorites page should have no cards, got %v", got)
	}
	if !tagHasHiddenForTest(t, davePage, "favoritesGrid") {
		t.Error("dave favoritesGrid should be hidden")
	}
	if tagHasHiddenForTest(t, davePage, "favoriteEmptyState") {
		t.Error("dave favoriteEmptyState should be visible")
	}
	if !tagHasHiddenForTest(t, davePage, "favoriteFolderEmptyState") {
		t.Error("dave favoriteFolderEmptyState should start hidden")
	}
	if got := favoriteFolderCountValueForTest(t, davePage, "all"); got != 0 {
		t.Errorf("dave all tab count = %d, want 0", got)
	}
	if strings.Contains(davePage, `data-favorite-folder-trigger="`) || strings.Contains(davePage, `data-favorite-count-text="`) {
		t.Error("empty favorites page must not render card controls")
	}
	if got := strings.Count(davePage, `data-folder-row="`); got != 1 {
		t.Errorf("dave manage rows = %d, want 1", got)
	}
	daveDefault := defaultFolderIDForTest(t, env, dave)
	daveDefaultRow := folderManageRowForTest(t, davePage, strconv.FormatInt(daveDefault, 10))
	for _, banned := range []string{"data-folder-rename", "data-folder-delete"} {
		if strings.Contains(daveDefaultRow, banned) {
			t.Errorf("dave's default row must not expose %s", banned)
		}
	}
	wantDaveFolders := []favoriteFolderJSONTest{{ID: daveDefault, Name: "Default favorites", IsDefault: true}}
	if got := favoriteFoldersDataFromPageForTest(t, davePage); !reflect.DeepEqual(got, wantDaveFolders) {
		t.Fatalf("dave favoriteFoldersData = %+v, want %+v", got, wantDaveFolders)
	}
	status, daveIndex := favoritesAPIGetForTest(t, env, dave)
	if status != http.StatusOK || daveIndex.Count != 0 || daveIndex.Favorites == nil || len(daveIndex.Favorites) != 0 ||
		daveIndex.Assignments == nil || len(daveIndex.Assignments) != 0 || daveIndex.DefaultID != daveDefault {
		t.Fatalf("dave API favorites = %+v", daveIndex)
	}

	// Chinese page: default folder name/badge and counts are localized while
	// custom folder names stay as entered.
	setClientLangForTest(t, env, alice, "zh")
	resp, zhPage := env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alice zh /favorites = %d", resp.StatusCode)
	}
	for _, want := range []string{
		"我的收藏", "收藏的视频", "4 个", "默认收藏夹", `<span class="folder-default-badge">默认</span>`,
		`<span data-favorite-count-text="alpha">2 人收藏</span>`,
	} {
		if !strings.Contains(zhPage, want) {
			t.Errorf("zh favorites page missing %q", want)
		}
	}
	for _, filename := range []string{"alpha", "draft", "gamma"} {
		if got := favoriteCardTriggerTextForTest(t, zhPage, filename); got != "默认收藏夹" {
			t.Errorf("zh card %s trigger text = %q, want 默认收藏夹", filename, got)
		}
	}
	wantZhFolders := []favoriteFolderJSONTest{
		{ID: aliceDefault, Name: "默认收藏夹", IsDefault: true},
		{ID: music.ID, Name: "Music", IsDefault: false},
		{ID: later.ID, Name: "Later", IsDefault: false},
	}
	if got := favoriteFoldersDataFromPageForTest(t, zhPage); !reflect.DeepEqual(got, wantZhFolders) {
		t.Fatalf("zh favoriteFoldersData = %+v, want %+v", got, wantZhFolders)
	}
	setClientLangForTest(t, env, alice, "en")
}
