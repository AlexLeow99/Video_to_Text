package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"summavox/internal/config"
	"summavox/internal/store"
)

// favoritesTestEnv wires a real HTTP handler to an isolated database and the
// real templates/static sources. Runtime media folders stay in a temp dir so
// delete tests can never touch repository files.
type favoritesTestEnv struct {
	server *httptest.Server
}

func newFavoritesTestEnv(t *testing.T) *favoritesTestEnv {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	old := struct {
		staticDir, templatesDir, videosDir, audiosDir, subtitlesDir, imagesDir, userDir, commentsDir, secretKey string
	}{
		config.StaticDir, config.TemplatesDir, config.VideosDir, config.AudiosDir,
		config.SubtitlesDir, config.ImagesDir, config.UserDir, config.CommentsDir, config.SecretKey,
	}
	t.Cleanup(func() {
		config.StaticDir = old.staticDir
		config.TemplatesDir = old.templatesDir
		config.VideosDir = old.videosDir
		config.AudiosDir = old.audiosDir
		config.SubtitlesDir = old.subtitlesDir
		config.ImagesDir = old.imagesDir
		config.UserDir = old.userDir
		config.CommentsDir = old.commentsDir
		config.SecretKey = old.secretKey
	})

	config.StaticDir = filepath.Join(repoRoot, "static")
	config.TemplatesDir = filepath.Join(repoRoot, "templates")
	config.SecretKey = "unit-test-only-session-secret"
	runtime := t.TempDir()
	config.VideosDir = filepath.Join(runtime, "videos")
	config.AudiosDir = filepath.Join(runtime, "audios")
	config.SubtitlesDir = filepath.Join(runtime, "subtitles")
	config.ImagesDir = filepath.Join(runtime, "images")
	config.UserDir = filepath.Join(runtime, "user")
	config.CommentsDir = filepath.Join(runtime, "uploads", "comments")
	for _, dir := range []string{
		config.VideosDir, config.AudiosDir, config.SubtitlesDir,
		config.ImagesDir, config.UserDir, config.CommentsDir,
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Init(filepath.Join(runtime, "favorites-test.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})
	server := httptest.NewServer(New())
	t.Cleanup(server.Close)
	return &favoritesTestEnv{server: server}
}

func (e *favoritesTestEnv) newClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (e *favoritesTestEnv) request(t *testing.T, client *http.Client, method, path, body string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, e.server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s: %v", method, path, err)
	}
	return resp, string(data)
}

func (e *favoritesTestEnv) register(t *testing.T, client *http.Client, username string) {
	t.Helper()
	form := url.Values{
		"username":   {username},
		"email":      {username + "@example.com"},
		"password":   {"FavoritePass123!"},
		"repassword": {"FavoritePass123!"},
	}
	resp, body := e.request(t, client, http.MethodPost, "/register", form.Encode(), map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
		"Accept":       "application/json",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("register %s: %d %s", username, resp.StatusCode, body)
	}
}

func (e *favoritesTestEnv) login(t *testing.T, client *http.Client, username string) {
	t.Helper()
	form := url.Values{"username": {username}, "password": {"FavoritePass123!"}}
	resp, body := e.request(t, client, http.MethodPost, "/login", form.Encode(), map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
		"Accept":       "application/json",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login %s: %d %s", username, resp.StatusCode, body)
	}
}

func seedFavoriteUpload(t *testing.T, filename, title, owner string, ready, published bool) {
	t.Helper()
	u := &store.Upload{
		Filename: filename, Title: title, Username: owner,
		Status: "ready", Progress: 100, Stage: "done", Published: published,
	}
	if !ready {
		u.Status, u.Progress, u.Stage = "processing", 35, "converting"
	}
	if err := store.InsertUpload(u); err != nil {
		t.Fatalf("insert %s: %v", filename, err)
	}
}

func decodeJSONBody(t *testing.T, body string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("decode JSON %q: %v", body, err)
	}
	return out
}

func favoriteJSON(t *testing.T, env *favoritesTestEnv, client *http.Client, filename string, favorited bool) (int, map[string]any) {
	t.Helper()
	resp, body := env.request(t, client, http.MethodPost, "/api/videos/"+filename+"/favorite",
		`{"favorited":`+map[bool]string{true: "true", false: "false"}[favorited]+`}`,
		map[string]string{"Content-Type": "application/json"})
	var decoded map[string]any
	if body != "" {
		decoded = decodeJSONBody(t, body)
	}
	return resp.StatusCode, decoded
}

func favoriteState(t *testing.T, env *favoritesTestEnv, client *http.Client, filename string) (int, map[string]any) {
	t.Helper()
	resp, body := env.request(t, client, http.MethodGet, "/api/videos/"+filename+"/favorite", "", nil)
	var decoded map[string]any
	if body != "" {
		decoded = decodeJSONBody(t, body)
	}
	return resp.StatusCode, decoded
}

func favoritesList(t *testing.T, env *favoritesTestEnv, client *http.Client) (int, []string, int) {
	t.Helper()
	resp, body := env.request(t, client, http.MethodGet, "/api/favorites", "", nil)
	decoded := decodeJSONBody(t, body)
	raw, _ := decoded["favorites"].([]any)
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	count, _ := decoded["count"].(float64)
	return resp.StatusCode, out, int(count)
}

func TestFavoriteAPIValidationAndPermissions(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "v1", "Favorite One", "alice", true, true)
	seedFavoriteUpload(t, "hidden", "Alice Draft", "alice", true, false)
	seedFavoriteUpload(t, "proc", "Processing Video", "alice", false, true)
	alice := env.newClient(t)
	bob := env.newClient(t)
	guest := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")

	// Guests are redirected from the page and rejected by every API.
	resp, _ := env.request(t, guest, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/login" {
		t.Fatalf("guest /favorites = %d location=%q", resp.StatusCode, resp.Header.Get("Location"))
	}
	for _, tc := range []struct{ method, path, body, ct string }{
		{http.MethodGet, "/api/favorites", "", ""},
		{http.MethodGet, "/api/videos/v1/favorite", "", ""},
		{http.MethodPost, "/api/videos/v1/favorite", `{"favorited":true}`, "application/json"},
	} {
		resp, body := env.request(t, guest, tc.method, tc.path, tc.body, map[string]string{"Content-Type": tc.ct})
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("guest %s %s = %d %s, want 401", tc.method, tc.path, resp.StatusCode, body)
		}
	}

	// Another user's unpublished video and a processing video cannot be
	// favorited; the owner can favorite their own ready unpublished preview.
	if status, _ := favoriteJSON(t, env, bob, "hidden", true); status != http.StatusNotFound {
		t.Fatalf("bob favorite hidden = %d, want 404", status)
	}
	if status, body := favoriteState(t, env, bob, "hidden"); status != http.StatusNotFound {
		t.Fatalf("bob state hidden = %d %v, want 404", status, body)
	}
	// The favorite mutation response now includes the resolved folder and the
	// cross-folder distinct-user count, even when folder_id was omitted.
	if status, body := favoriteJSON(t, env, alice, "hidden", true); status != http.StatusOK {
		t.Fatalf("alice favorite own hidden = %d, want 200", status)
	} else if body["favorited"] != true || body["filename"] != "hidden" || body["folder_name"] != "Default favorites" || body["count"] != float64(1) {
		t.Fatalf("alice favorite own hidden response = %v", body)
	} else if folderID, ok := body["folder_id"].(float64); !ok || folderID <= 0 {
		t.Fatalf("alice favorite own hidden folder_id = %v, want positive folder id", body["folder_id"])
	}
	if status, _ := favoriteJSON(t, env, alice, "proc", true); status != http.StatusConflict {
		t.Fatalf("favorite processing = %d, want 409", status)
	}
	if status, _ := favoriteState(t, env, alice, "proc"); status != http.StatusConflict {
		t.Fatalf("state processing = %d, want 409", status)
	}
	if status, _ := favoriteJSON(t, env, alice, "missing", true); status != http.StatusNotFound {
		t.Fatalf("favorite missing = %d, want 404", status)
	}

	// Writes must be same-origin JSON with exactly one boolean "favorited".
	valid := `{"favorited":true}`
	for name, tc := range map[string]struct {
		body    string
		headers map[string]string
		status  int
	}{
		"base":             {valid, map[string]string{"Content-Type": "application/json"}, http.StatusOK},
		"missing field":    {`{}`, map[string]string{"Content-Type": "application/json"}, http.StatusBadRequest},
		"unknown field":    {`{"favorited":true,"extra":1}`, map[string]string{"Content-Type": "application/json"}, http.StatusBadRequest},
		"wrong type":       {`{"favorited":"yes"}`, map[string]string{"Content-Type": "application/json"}, http.StatusBadRequest},
		"malformed":        {`{`, map[string]string{"Content-Type": "application/json"}, http.StatusBadRequest},
		"trailing payload": {`{"favorited":true}{"favorited":false}`, map[string]string{"Content-Type": "application/json"}, http.StatusBadRequest},
		"not JSON":         {valid, map[string]string{"Content-Type": "text/plain"}, http.StatusUnsupportedMediaType},
		"cross origin":     {valid, map[string]string{"Content-Type": "application/json", "Origin": "http://evil.example"}, http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			// Use a separate video for the base call so invalid attempts can be
			// checked for side effects before the final true state.
			target := "v1"
			resp, body := env.request(t, alice, http.MethodPost, "/api/videos/"+target+"/favorite", tc.body, tc.headers)
			if resp.StatusCode != tc.status {
				t.Fatalf("%s: status %d body %s, want %d", name, resp.StatusCode, body, tc.status)
			}
		})
	}
	// Only the valid call should have changed state; it set v1 to true.
	if status, body := favoriteState(t, env, alice, "v1"); status != http.StatusOK || body["favorited"] != true {
		t.Fatalf("state v1 after validation = %d %v, want true", status, body)
	}
	if status, _ := favoriteJSON(t, env, alice, "v1", true); status != http.StatusOK {
		t.Fatalf("repeat favorite = %d, want 200", status)
	}
	if status, body := favoriteState(t, env, bob, "v1"); status != http.StatusOK || body["favorited"] != false {
		t.Fatalf("bob state v1 = %d %v, want false", status, body)
	}
	if status, body := favoriteJSON(t, env, alice, "v1", false); status != http.StatusOK || body["favorited"] != false {
		t.Fatalf("unfavorite = %d %v", status, body)
	}
	if status, body := favoriteState(t, env, alice, "v1"); status != http.StatusOK || body["favorited"] != false {
		t.Fatalf("state after unfavorite = %d %v", status, body)
	}

	// The list API is scoped to the signed-in user and reports its count.
	if status, names, count := favoritesList(t, env, alice); status != http.StatusOK || count != 1 || len(names) != 1 || names[0] != "hidden" {
		t.Fatalf("alice favorites list = %d %v count=%d", status, names, count)
	}
	if status, names, count := favoritesList(t, env, bob); status != http.StatusOK || count != 0 || len(names) != 0 {
		t.Fatalf("bob favorites list = %d %v count=%d", status, names, count)
	}
	if resp, _ := env.request(t, guest, http.MethodGet, "/api/favorites", "", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("guest favorites list = %d, want 401", resp.StatusCode)
	}
}

func TestFavoritesPageOrderingAndDeletionCleanup(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "v1", "First Favorite", "alice", true, true)
	seedFavoriteUpload(t, "v2", "Second Favorite", "bob", true, true)
	seedFavoriteUpload(t, "draft", "Alice Draft", "alice", true, false)
	alice := env.newClient(t)
	bob := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")

	// Alice's newest favorite comes first; re-adding v1 is idempotent and must
	// not bump it ahead of the others.
	for _, name := range []string{"v1", "v2", "draft", "v1"} {
		if status, _ := favoriteJSON(t, env, alice, name, true); status != http.StatusOK {
			t.Fatalf("alice favorite %s = %d", name, status)
		}
	}
	if status, names, count := favoritesList(t, env, alice); status != http.StatusOK || count != 3 || strings.Join(names, ",") != "draft,v2,v1" {
		t.Fatalf("alice favorites = %v count=%d status=%d", names, count, status)
	}
	if status, _ := favoriteJSON(t, env, bob, "v2", true); status != http.StatusOK {
		t.Fatalf("bob favorite v2 = %d", status)
	}

	// The owner's page exposes her own ready unpublished preview; another
	// user's page only shows that user's visible favorites.
	resp, page := env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alice favorites page = %d", resp.StatusCode)
	}
	for _, want := range []string{"My favorites", "3 saved", `data-favorite-card="v1"`, `data-favorite-card="v2"`, `data-favorite-card="draft"`, "First Favorite", "Second Favorite", "Alice Draft", "href=\"/favorites\""} {
		if !strings.Contains(page, want) {
			t.Fatalf("alice favorites page missing %q", want)
		}
	}
	resp, bobPage := env.request(t, bob, http.MethodGet, "/favorites", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bob favorites page = %d", resp.StatusCode)
	}
	if !strings.Contains(bobPage, `data-favorite-card="v2"`) || strings.Contains(bobPage, `data-favorite-card="v1"`) || strings.Contains(bobPage, `data-favorite-card="draft"`) {
		t.Fatalf("bob page should contain only his own favorite: %s", bobPage)
	}
	if !strings.Contains(bobPage, "1 saved") {
		t.Fatalf("bob page missing count: %s", bobPage)
	}
	// Bob can favorite a public video by someone else, then it appears.
	if status, _ := favoriteJSON(t, env, bob, "v1", true); status != http.StatusOK {
		t.Fatalf("bob favorite v1 = %d", status)
	}
	_, bobPage = env.request(t, bob, http.MethodGet, "/favorites", "", nil)
	if !strings.Contains(bobPage, `data-favorite-card="v1"`) || !strings.Contains(bobPage, "2 saved") {
		t.Fatalf("bob page after favoriting v1 is missing v1/count: %s", bobPage)
	}

	// Alice and Bob also save v1 to watch later (and Bob saves v2); deleting v1
	// must clean those rows for every user as well.
	if status, body := setWatchLaterForTest(t, env, alice, "v1", true); status != http.StatusOK || !body.WatchLater {
		t.Fatalf("alice watch later v1 = %d %+v", status, body)
	}
	if status, body := setWatchLaterForTest(t, env, bob, "v1", true); status != http.StatusOK || !body.WatchLater {
		t.Fatalf("bob watch later v1 = %d %+v", status, body)
	}
	if status, body := setWatchLaterForTest(t, env, bob, "v2", true); status != http.StatusOK || !body.WatchLater {
		t.Fatalf("bob watch later v2 = %d %+v", status, body)
	}

	// Unpublishing hides the video from Bob (including his existing favorite)
	// while Alice, its owner, still sees it.
	if err := store.SetPublished("v1", false); err != nil {
		t.Fatal(err)
	}
	if status, names, _ := favoritesList(t, env, bob); status != http.StatusOK || strings.Join(names, ",") != "v2" {
		t.Fatalf("bob favorites after unpublish = %v status=%d", names, status)
	}
	if status, _ := favoriteState(t, env, bob, "v1"); status != http.StatusNotFound {
		t.Fatalf("bob state of unpublished v1 = %d, want 404", status)
	}
	_, bobPage = env.request(t, bob, http.MethodGet, "/favorites", "", nil)
	if strings.Contains(bobPage, `data-favorite-card="v1"`) || !strings.Contains(bobPage, "1 saved") {
		t.Fatalf("bob page should drop unpublished v1: %s", bobPage)
	}
	_, alicePage := env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	if !strings.Contains(alicePage, `data-favorite-card="v1"`) || !strings.Contains(alicePage, "3 saved") {
		t.Fatalf("owner page should keep her unpublished ready video: %s", alicePage)
	}

	// Deleting the owner's video removes favorites and watch-later rows for
	// every user.
	resp, _ = env.request(t, alice, http.MethodPost, "/delete", url.Values{"filename": {"v1"}}.Encode(),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/manageVideo" {
		t.Fatalf("delete v1 = %d location=%q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if _, names, _ := favoritesList(t, env, alice); strings.Join(names, ",") != "draft,v2" {
		t.Fatalf("alice favorites after delete = %v, want draft,v2", names)
	}
	if _, names, _ := favoritesList(t, env, bob); strings.Join(names, ",") != "v2" {
		t.Fatalf("bob favorites after delete = %v, want v2", names)
	}
	if resp, _ := env.request(t, alice, http.MethodGet, "/player/v1", "", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("deleted player = %d, want 404", resp.StatusCode)
	}
	if status, names, count := watchLaterListForTest(t, env, bob); status != http.StatusOK || count != 1 || strings.Join(names, ",") != "v2" {
		t.Fatalf("bob watch later after delete = %d %v count=%d, want v2", status, names, count)
	}
	if status, names, count := watchLaterListForTest(t, env, alice); status != http.StatusOK || count != 0 || len(names) != 0 {
		t.Fatalf("alice watch later after delete = %d %v count=%d, want empty", status, names, count)
	}
	// Re-insert the upload with the same filename: the favorites and watch-later
	// rows for v1 must have been deleted by /delete, not merely hidden while the
	// upload was missing.
	if err := store.InsertUpload(&store.Upload{
		Filename: "v1", Title: "Restored First Favorite", Username: "alice",
		Status: "ready", Progress: 100, Stage: "done", Published: true,
	}); err != nil {
		t.Fatalf("re-insert v1: %v", err)
	}
	for name, client := range map[string]*http.Client{"alice": alice, "bob": bob} {
		if _, names, _ := favoritesList(t, env, client); strings.Contains(strings.Join(names, ","), "v1") {
			t.Errorf("%s favorites resurrected deleted v1 rows: %v", name, names)
		}
	}
	if _, names, count := watchLaterListForTest(t, env, bob); count != 1 || strings.Contains(strings.Join(names, ","), "v1") {
		t.Errorf("bob watch later resurrected deleted v1 rows: %v count=%d", names, count)
	}
	if _, names, count := watchLaterListForTest(t, env, alice); count != 0 || strings.Contains(strings.Join(names, ","), "v1") {
		t.Errorf("alice watch later resurrected deleted v1 rows: %v count=%d", names, count)
	}
	store.DeleteUpload("v1")

	// The Chinese page uses the same account data and translated headings.
	u, _ := url.Parse(env.server.URL)
	alice.Jar.SetCookies(u, []*http.Cookie{{Name: "lang", Value: "zh", Path: "/"}})
	_, zhPage := env.request(t, alice, http.MethodGet, "/favorites", "", nil)
	for _, want := range []string{"我的收藏", "收藏的视频", "2 个", "取消收藏", "本机缓存", "打开离线播放器"} {
		if !strings.Contains(zhPage, want) {
			t.Fatalf("zh favorites page missing %q", want)
		}
	}
}

func TestFavoriteStateOnIndexAndPlayer(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "ui1", "Index Favorite One", "creator", true, true)
	seedFavoriteUpload(t, "ui2", "Index Favorite Two", "creator", true, true)
	alice := env.newClient(t)
	bob := env.newClient(t)
	carol := env.newClient(t)
	guest := env.newClient(t)
	env.register(t, alice, "alice")
	env.register(t, bob, "bob")
	env.register(t, carol, "carol")

	aliceDefault := defaultFolderIDForTest(t, env, alice)
	aliceFolder := createFavoriteFolderForTest(t, env, alice, "Alice Picks")
	bobDefault := defaultFolderIDForTest(t, env, bob)
	bobFolder := createFavoriteFolderForTest(t, env, bob, "Bob Picks")
	carolDefault := defaultFolderIDForTest(t, env, carol)

	// Alice favorites ui1 into a custom folder; Bob favorites ui1 into his
	// default folder and ui2 into a custom folder. Carol favorites nothing.
	if status, body := setFavoriteInFolderForTest(t, env, alice, "ui1", true, &aliceFolder.ID); status != http.StatusOK || body.FolderID != aliceFolder.ID || body.FolderName != "Alice Picks" || body.Count != 1 {
		t.Fatalf("alice favorite ui1 = %d %+v", status, body)
	}
	if status, body := setFavoriteInFolderForTest(t, env, bob, "ui1", true, nil); status != http.StatusOK || body.FolderID != bobDefault || body.FolderName != "Default favorites" || body.Count != 2 {
		t.Fatalf("bob favorite ui1 = %d %+v", status, body)
	}
	if status, body := setFavoriteInFolderForTest(t, env, bob, "ui2", true, &bobFolder.ID); status != http.StatusOK || body.FolderID != bobFolder.ID || body.FolderName != "Bob Picks" || body.Count != 1 {
		t.Fatalf("bob favorite ui2 = %d %+v", status, body)
	}
	if status, body := setWatchLaterForTest(t, env, alice, "ui1", true); status != http.StatusOK || !body.WatchLater {
		t.Fatalf("alice watch later ui1 = %d %+v", status, body)
	}
	if status, body := setWatchLaterForTest(t, env, bob, "ui2", true); status != http.StatusOK || !body.WatchLater {
		t.Fatalf("bob watch later ui2 = %d %+v", status, body)
	}

	// The home page no longer renders per-card favorite or cache quick actions,
	// and it no longer loads favorites.js/cache.js. Instead every card carries a
	// watch-later toggle and the public favorite total.
	_, guestIndex := env.request(t, guest, http.MethodGet, "/", "", nil)
	_, aliceIndex := env.request(t, alice, http.MethodGet, "/", "", nil)
	_, bobIndex := env.request(t, bob, http.MethodGet, "/", "", nil)
	_, carolIndex := env.request(t, carol, http.MethodGet, "/", "", nil)
	indexes := map[string]string{"guest": guestIndex, "alice": aliceIndex, "bob": bobIndex, "carol": carolIndex}
	for name, page := range indexes {
		for _, banned := range []string{"card-favorite-btn", "data-favorite-filename=", "data-cache-filename", "/static/favorites.js", "/static/cache.js"} {
			if strings.Contains(page, banned) {
				t.Errorf("%s index should not contain legacy quick action %q", name, banned)
			}
		}
		for _, want := range []string{
			"/static/watch-later.js", `href="/favorites"`,
			`data-watch-later-filename="ui1"`, `data-watch-later-filename="ui2"`,
			`data-favorite-count-filename="ui1"`, `data-favorite-count-filename="ui2"`,
		} {
			if !strings.Contains(page, want) {
				t.Errorf("%s index missing %q", name, want)
			}
		}
		if got := strings.Count(page, `data-watch-later-filename="`); got != 2 {
			t.Errorf("%s index watch-later buttons = %d, want 2", name, got)
		}
		// ui1 was favorited by alice and bob (2 users); ui2 by bob only (1).
		if value, aria := indexFavoriteCountForTest(t, page, "ui1"); value != 2 || aria != "Favorite count: 2" {
			t.Errorf("%s index ui1 favorite count = %d %q, want 2", name, value, aria)
		}
		if value, aria := indexFavoriteCountForTest(t, page, "ui2"); value != 1 || aria != "Favorite count: 1" {
			t.Errorf("%s index ui2 favorite count = %d %q, want 1", name, value, aria)
		}
	}

	// Watch-later buttons reflect only the signed-in viewer's own saves.
	checkWatchLaterButton := func(t *testing.T, page, filename, title string, wantActive bool) {
		t.Helper()
		tag := indexWatchLaterButtonTagForTest(t, page, filename)
		class := tagAttrForTest(t, tag, "class")
		if !strings.Contains(class, "card-watch-later-btn") {
			t.Errorf("watch-later button for %s missing card-watch-later-btn class: %q", filename, class)
		}
		if active := strings.Contains(class, "is-active"); active != wantActive {
			t.Errorf("watch-later button for %s active=%v, want %v (class %q)", filename, active, wantActive, class)
		}
		wantPressed := "false"
		wantAria := "Add " + title + " to Watch later"
		if wantActive {
			wantPressed = "true"
			wantAria = "Remove " + title + " from Watch later"
		}
		if got := tagAttrForTest(t, tag, "aria-pressed"); got != wantPressed {
			t.Errorf("watch-later button for %s aria-pressed = %q, want %q", filename, got, wantPressed)
		}
		if got := tagAttrForTest(t, tag, "aria-label"); got != wantAria {
			t.Errorf("watch-later button for %s aria-label = %q, want %q", filename, got, wantAria)
		}
		if got := tagAttrForTest(t, tag, "data-watch-later-title"); got != title {
			t.Errorf("watch-later button for %s title attr = %q, want %q", filename, got, title)
		}
	}
	checkWatchLaterButton(t, guestIndex, "ui1", "Index Favorite One", false)
	checkWatchLaterButton(t, guestIndex, "ui2", "Index Favorite Two", false)
	checkWatchLaterButton(t, carolIndex, "ui1", "Index Favorite One", false)
	checkWatchLaterButton(t, aliceIndex, "ui1", "Index Favorite One", true)
	checkWatchLaterButton(t, aliceIndex, "ui2", "Index Favorite Two", false)
	checkWatchLaterButton(t, bobIndex, "ui1", "Index Favorite One", false)
	checkWatchLaterButton(t, bobIndex, "ui2", "Index Favorite Two", true)
	for name, want := range map[string]int{"guest": 0, "carol": 0, "alice": 1, "bob": 1} {
		if got := strings.Count(indexes[name], "card-watch-later-btn is-active"); got != want {
			t.Errorf("%s index active watch-later buttons = %d, want %d", name, got, want)
		}
	}

	// The player favorite button is now a folder picker with a library count and
	// embedded folder JSON, rendered for the current viewer.
	_, alicePlayer := env.request(t, alice, http.MethodGet, "/player/ui1", "", nil)
	_, bobPlayer := env.request(t, bob, http.MethodGet, "/player/ui1", "", nil)
	_, guestPlayer := env.request(t, guest, http.MethodGet, "/player/ui1", "", nil)
	_, carolPlayer := env.request(t, carol, http.MethodGet, "/player/ui1", "", nil)
	for name, page := range map[string]string{"alice": alicePlayer, "bob": bobPlayer, "guest": guestPlayer, "carol": carolPlayer} {
		for _, want := range []string{
			`id="favoriteBtn"`, `id="cacheBtn"`, `data-cache-filename="ui1"`,
			`id="favoriteFoldersData"`, `/static/favorites.js`, `/static/cache.js`,
			`class="library-count favorite-count"`, `data-favorite-count-filename="ui1"`,
		} {
			if !strings.Contains(page, want) {
				t.Errorf("%s player missing %q", name, want)
			}
		}
		if value, aria := playerFavoriteCountForTest(t, page, "ui1"); value != 2 || aria != "Favorite count: 2" {
			t.Errorf("%s player ui1 favorite count = %d %q, want 2", name, value, aria)
		}
	}
	aliceBtn := favoriteButtonTagForTest(t, alicePlayer)
	if tagAttrForTest(t, aliceBtn, "data-favorite-picker") != "true" ||
		tagAttrForTest(t, aliceBtn, "data-favorite-folder") != strconv.FormatInt(aliceFolder.ID, 10) ||
		tagAttrForTest(t, aliceBtn, "aria-haspopup") != "menu" ||
		tagAttrForTest(t, aliceBtn, "aria-expanded") != "false" ||
		tagAttrForTest(t, aliceBtn, "aria-pressed") != "true" ||
		tagAttrForTest(t, aliceBtn, "aria-label") != "Favorited: Index Favorite One" ||
		!strings.Contains(tagAttrForTest(t, aliceBtn, "class"), "is-favorited") {
		t.Fatalf("alice player favorite button attributes are wrong: %q", aliceBtn)
	}
	if got := playerFavoriteLabelForTest(t, alicePlayer); got != "Favorited" {
		t.Errorf("alice player favorite label = %q, want Favorited", got)
	}
	bobBtn := favoriteButtonTagForTest(t, bobPlayer)
	if tagAttrForTest(t, bobBtn, "data-favorite-folder") != strconv.FormatInt(bobDefault, 10) ||
		tagAttrForTest(t, bobBtn, "aria-pressed") != "true" ||
		!strings.Contains(tagAttrForTest(t, bobBtn, "class"), "is-favorited") {
		t.Fatalf("bob player favorite button attributes are wrong: %q", bobBtn)
	}
	if got := playerFavoriteLabelForTest(t, bobPlayer); got != "Favorited" {
		t.Errorf("bob player favorite label = %q, want Favorited", got)
	}
	for name, page := range map[string]string{"guest": guestPlayer, "carol": carolPlayer} {
		btn := favoriteButtonTagForTest(t, page)
		if tagAttrForTest(t, btn, "data-favorite-picker") != "true" ||
			tagAttrForTest(t, btn, "data-favorite-folder") != "0" ||
			tagAttrForTest(t, btn, "aria-pressed") != "false" ||
			strings.Contains(tagAttrForTest(t, btn, "class"), "is-favorited") {
			t.Errorf("%s player favorite button should be inactive with folder 0: %q", name, btn)
		}
		if got := playerFavoriteLabelForTest(t, page); got != "Favorite" {
			t.Errorf("%s player favorite label = %q, want Favorite", name, got)
		}
	}

	// The embedded JSON contains exactly the viewer's folders, default localized
	// and listed first. Guests have no folders; Carol's default is created
	// lazily when the player asks for her picker data.
	wantAliceFolders := []favoriteFolderJSONTest{
		{ID: aliceDefault, Name: "Default favorites", IsDefault: true},
		{ID: aliceFolder.ID, Name: "Alice Picks", IsDefault: false},
	}
	if got := favoriteFoldersDataFromPageForTest(t, alicePlayer); !reflect.DeepEqual(got, wantAliceFolders) {
		t.Errorf("alice favoriteFoldersData = %+v, want %+v", got, wantAliceFolders)
	}
	wantBobFolders := []favoriteFolderJSONTest{
		{ID: bobDefault, Name: "Default favorites", IsDefault: true},
		{ID: bobFolder.ID, Name: "Bob Picks", IsDefault: false},
	}
	if got := favoriteFoldersDataFromPageForTest(t, bobPlayer); !reflect.DeepEqual(got, wantBobFolders) {
		t.Errorf("bob favoriteFoldersData = %+v, want %+v", got, wantBobFolders)
	}
	if got := favoriteFoldersDataFromPageForTest(t, guestPlayer); got == nil || len(got) != 0 {
		t.Errorf("guest favoriteFoldersData = %+v, want empty", got)
	}
	wantCarolFolders := []favoriteFolderJSONTest{{ID: carolDefault, Name: "Default favorites", IsDefault: true}}
	if got := favoriteFoldersDataFromPageForTest(t, carolPlayer); !reflect.DeepEqual(got, wantCarolFolders) {
		t.Errorf("carol favoriteFoldersData = %+v, want %+v", got, wantCarolFolders)
	}

	// Moving Bob's favorite updates the picker's selected folder without
	// changing the cross-user count; Alice's folder is untouched.
	if status, body := setFavoriteInFolderForTest(t, env, bob, "ui1", true, &bobFolder.ID); status != http.StatusOK || body.FolderID != bobFolder.ID || body.Count != 2 {
		t.Fatalf("bob move ui1 = %d %+v", status, body)
	}
	_, bobPlayer = env.request(t, bob, http.MethodGet, "/player/ui1", "", nil)
	if got := tagAttrForTest(t, favoriteButtonTagForTest(t, bobPlayer), "data-favorite-folder"); got != strconv.FormatInt(bobFolder.ID, 10) {
		t.Errorf("bob player data-favorite-folder after move = %q, want %d", got, bobFolder.ID)
	}
	if value, _ := playerFavoriteCountForTest(t, bobPlayer, "ui1"); value != 2 {
		t.Errorf("bob ui1 count after move = %d, want 2", value)
	}
	_, alicePlayer = env.request(t, alice, http.MethodGet, "/player/ui1", "", nil)
	if got := tagAttrForTest(t, favoriteButtonTagForTest(t, alicePlayer), "data-favorite-folder"); got != strconv.FormatInt(aliceFolder.ID, 10) {
		t.Errorf("alice player folder changed by bob's move: %q", got)
	}

	// Unfavoriting flips the player button back to inactive and drops the count,
	// while the watch-later state on the home page remains untouched.
	if status, body := setFavoriteInFolderForTest(t, env, alice, "ui1", false, nil); status != http.StatusOK || body.Favorited || body.Count != 1 {
		t.Fatalf("alice unfavorite ui1 = %d %+v", status, body)
	}
	_, alicePlayer = env.request(t, alice, http.MethodGet, "/player/ui1", "", nil)
	aliceBtn = favoriteButtonTagForTest(t, alicePlayer)
	if tagAttrForTest(t, aliceBtn, "aria-pressed") != "false" ||
		tagAttrForTest(t, aliceBtn, "data-favorite-folder") != "0" ||
		strings.Contains(tagAttrForTest(t, aliceBtn, "class"), "is-favorited") {
		t.Fatalf("alice player button should be inactive after unfavorite: %q", aliceBtn)
	}
	if got := playerFavoriteLabelForTest(t, alicePlayer); got != "Favorite" {
		t.Errorf("alice player label after unfavorite = %q, want Favorite", got)
	}
	if value, aria := playerFavoriteCountForTest(t, alicePlayer, "ui1"); value != 1 || aria != "Favorite count: 1" {
		t.Errorf("alice player count after unfavorite = %d %q, want 1", value, aria)
	}
	if got := favoriteFoldersDataFromPageForTest(t, alicePlayer); !reflect.DeepEqual(got, wantAliceFolders) {
		t.Errorf("alice favoriteFoldersData after unfavorite = %+v, want %+v", got, wantAliceFolders)
	}
	_, aliceIndex = env.request(t, alice, http.MethodGet, "/", "", nil)
	if value, aria := indexFavoriteCountForTest(t, aliceIndex, "ui1"); value != 1 || aria != "Favorite count: 1" {
		t.Errorf("alice index ui1 count after unfavorite = %d %q, want 1", value, aria)
	}
	checkWatchLaterButton(t, aliceIndex, "ui1", "Index Favorite One", true)
	checkWatchLaterButton(t, aliceIndex, "ui2", "Index Favorite Two", false)

	// Re-favorite into the custom folder so the Chinese player covers an active
	// picker with localized folder names, labels and count text.
	if status, body := setFavoriteInFolderForTest(t, env, alice, "ui1", true, &aliceFolder.ID); status != http.StatusOK || body.FolderID != aliceFolder.ID || body.Count != 2 {
		t.Fatalf("alice re-favorite ui1 = %d %+v", status, body)
	}
	setClientLangForTest(t, env, alice, "zh")
	resp, aliceZh := env.request(t, alice, http.MethodGet, "/player/ui1", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alice zh player = %d", resp.StatusCode)
	}
	if got := playerFavoriteLabelForTest(t, aliceZh); got != "已收藏" {
		t.Errorf("zh player favorite label = %q, want 已收藏", got)
	}
	zhBtn := favoriteButtonTagForTest(t, aliceZh)
	if got := tagAttrForTest(t, zhBtn, "aria-label"); got != "已收藏：Index Favorite One" {
		t.Errorf("zh player favorite aria-label = %q", got)
	}
	if got := tagAttrForTest(t, zhBtn, "data-favorite-folder"); got != strconv.FormatInt(aliceFolder.ID, 10) {
		t.Errorf("zh player data-favorite-folder = %q, want %d", got, aliceFolder.ID)
	}
	if value, aria := playerFavoriteCountForTest(t, aliceZh, "ui1"); value != 2 || aria != "2 人收藏了此视频" {
		t.Errorf("zh player count = %d %q, want 2 / 2 人收藏了此视频", value, aria)
	}
	wantZhFolders := []favoriteFolderJSONTest{
		{ID: aliceDefault, Name: "默认收藏夹", IsDefault: true},
		{ID: aliceFolder.ID, Name: "Alice Picks", IsDefault: false},
	}
	if got := favoriteFoldersDataFromPageForTest(t, aliceZh); !reflect.DeepEqual(got, wantZhFolders) {
		t.Errorf("zh favoriteFoldersData = %+v, want %+v", got, wantZhFolders)
	}
	setClientLangForTest(t, env, alice, "en")
}
