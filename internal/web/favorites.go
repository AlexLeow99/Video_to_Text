package web

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"

	"summavox/internal/store"
)

// applyFavoriteFlags decorates upload cards with the signed-in viewer's
// favorite state in one query, avoiding a per-card lookup.
func applyFavoriteFlags(records []store.Upload, user string) {
	if user == "" || len(records) == 0 {
		return
	}
	filenames, err := store.ListFavoriteFilenames(user)
	if err != nil {
		log.Printf("load favorite flags for %s: %v", user, err)
		return
	}
	favorited := make(map[string]bool, len(filenames))
	for _, filename := range filenames {
		favorited[filename] = true
	}
	for i := range records {
		records[i].Favorited = favorited[records[i].Filename]
	}
}

// applyFavoriteCounts fills each upload with the total number of distinct users
// who favorited it (across all folders).
func applyFavoriteCounts(records []store.Upload) {
	if len(records) == 0 {
		return
	}
	names := make([]string, 0, len(records))
	for _, record := range records {
		names = append(names, record.Filename)
	}
	counts, err := store.FavoriteCounts(names)
	if err != nil {
		log.Printf("load favorite counts: %v", err)
		return
	}
	for i := range records {
		records[i].FavoriteCount = counts[records[i].Filename]
	}
}

// applyWatchLaterFlags decorates upload cards with the viewer's watch-later
// state in one query.
func applyWatchLaterFlags(records []store.Upload, user string) {
	if user == "" || len(records) == 0 {
		return
	}
	filenames, err := store.ListWatchLaterFilenames(user)
	if err != nil {
		log.Printf("load watch later flags for %s: %v", user, err)
		return
	}
	saved := make(map[string]bool, len(filenames))
	for _, filename := range filenames {
		saved[filename] = true
	}
	for i := range records {
		records[i].WatchLater = saved[records[i].Filename]
	}
}

// localizedFavoriteFolders returns a copy of folders with the default folder's
// name localized for the current request. Counts are left as provided.
func localizedFavoriteFolders(r *http.Request, folders []store.FavoriteFolder) []store.FavoriteFolder {
	out := make([]store.FavoriteFolder, len(folders))
	copy(out, folders)
	for i := range out {
		if out[i].IsDefault {
			out[i].DisplayName = T(r, "library.favorite_default_folder")
		} else {
			out[i].DisplayName = out[i].Name
		}
	}
	return out
}

func favoriteFolderJSON(r *http.Request, folder store.FavoriteFolder) map[string]any {
	name := folder.Name
	if folder.IsDefault {
		name = T(r, "library.favorite_default_folder")
	}
	return map[string]any{
		"id":         folder.ID,
		"name":       name,
		"is_default": folder.IsDefault,
	}
}

func favoriteFolderListJSON(r *http.Request, folders []store.FavoriteFolder) []map[string]any {
	out := make([]map[string]any, 0, len(folders))
	for _, folder := range folders {
		out = append(out, favoriteFolderJSON(r, folder))
	}
	return out
}

func favoriteFolderName(r *http.Request, folder store.FavoriteFolder) string {
	if folder.IsDefault {
		return T(r, "library.favorite_default_folder")
	}
	return folder.Name
}

// favoriteFoldersDefaultID returns the default folder's id from a folder list.
// The store pins the default folder first, but scanning for the flag keeps
// default_id correct even if a caller supplies folders in another order.
func favoriteFoldersDefaultID(folders []store.FavoriteFolder) int64 {
	for _, folder := range folders {
		if folder.IsDefault {
			return folder.ID
		}
	}
	if len(folders) > 0 {
		return folders[0].ID
	}
	return 0
}

// handleFavorites renders the signed-in user's account favorites (grouped by
// their custom folders) and the browser-local offline cache manager (rendered
// by cache.js).
func (s *server) handleFavorites(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	folders, err := store.ListFavoriteFolders(user)
	if err != nil {
		log.Printf("list favorite folders for %s: %v", user, err)
		http.Error(w, "Could not load favorites.", http.StatusInternalServerError)
		return
	}
	favorites, err := store.ListFavorites(user)
	if err != nil {
		log.Printf("list favorites for %s: %v", user, err)
		http.Error(w, "Could not load favorites.", http.StatusInternalServerError)
		return
	}
	assignments, err := store.ListFavoriteAssignments(user)
	if err != nil {
		log.Printf("list favorite assignments for %s: %v", user, err)
	}
	defaultID := favoriteFoldersDefaultID(folders)
	folderCounts := map[int64]int{}
	for i := range favorites {
		folderID := assignments[favorites[i].Filename]
		if folderID <= 0 {
			folderID = defaultID
		}
		favorites[i].FavoriteFolderID = folderID
		folderCounts[folderID]++
	}
	applyFavoriteCounts(favorites)
	displayFolders := localizedFavoriteFolders(r, folders)
	for i := range displayFolders {
		displayFolders[i].Count = folderCounts[displayFolders[i].ID]
	}
	renderPage(w, r, "favorites", T(r, "library.title"), data{
		"favorites":           favorites,
		"favoriteCount":       len(favorites),
		"folders":             displayFolders,
		"favoriteFoldersData": favoriteFolderListJSON(r, folders),
		"defaultFolderID":     defaultID,
	})
}

// handleFavoritesList returns the viewer's visible favorited filenames, folder
// metadata and assignments so client-side buttons can resync after an in-place
// login or a bfcache restore.
func (s *server) handleFavoritesList(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": T(r, "flash.please_login")})
		return
	}
	folders, err := store.ListFavoriteFolders(user)
	if err != nil {
		log.Printf("list favorite folders for %s: %v", user, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "library.load_failed")})
		return
	}
	favorites, err := store.ListFavorites(user)
	if err != nil {
		log.Printf("list favorites for %s: %v", user, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "library.load_failed")})
		return
	}
	assignments, err := store.ListFavoriteAssignments(user)
	if err != nil {
		log.Printf("list favorite assignments for %s: %v", user, err)
	}
	filenames := make([]string, 0, len(favorites))
	visibleAssignments := map[string]int64{}
	for _, favorite := range favorites {
		filenames = append(filenames, favorite.Filename)
		if folderID := assignments[favorite.Filename]; folderID > 0 {
			visibleAssignments[favorite.Filename] = folderID
		}
	}
	defaultID := favoriteFoldersDefaultID(folders)
	writeJSON(w, http.StatusOK, map[string]any{
		"favorites":   filenames,
		"count":       len(filenames),
		"folders":     favoriteFolderListJSON(r, folders),
		"assignments": visibleAssignments,
		"default_id":  defaultID,
	})
}

// favoriteFolderNameFor loads the localized folder name for a favorite. It
// returns an empty string when the folder cannot be resolved.
func favoriteFolderNameFor(r *http.Request, user, filename string) string {
	folderID, err := store.FavoriteFolderIDFor(filename, user)
	if err != nil || folderID <= 0 {
		return ""
	}
	folders, err := store.ListFavoriteFolders(user)
	if err != nil {
		return ""
	}
	for _, folder := range folders {
		if folder.ID == folderID {
			return favoriteFolderName(r, folder)
		}
	}
	return ""
}

// handleFavorite reads or updates one video's favorite state. It mirrors the
// reaction API: login is required, the video must be visible to the caller, and
// writes must be same-origin JSON. An optional folder_id chooses/moves the
// favorite folder; omitting it keeps an existing folder or uses the default.
func (s *server) handleFavorite(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": T(r, "flash.please_login")})
		return
	}
	filename := r.PathValue("filename")
	record, ok := visibleUploadForAPI(w, r, filename)
	if !ok {
		return
	}
	if record.Status != "ready" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": T(r, "library.favorite_not_ready")})
		return
	}
	if r.Method == http.MethodGet {
		favorited, err := store.IsFavorite(filename, user)
		if err != nil {
			log.Printf("favorite state %s for %s: %v", filename, user, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "library.favorite_failed")})
			return
		}
		folderID := int64(0)
		folderName := ""
		if favorited {
			folderID, _ = store.FavoriteFolderIDFor(filename, user)
			folderName = favoriteFolderNameFor(r, user, filename)
		}
		count, _ := store.FavoriteCount(filename)
		writeJSON(w, http.StatusOK, map[string]any{
			"filename": filename, "favorited": favorited,
			"folder_id": folderID, "folder_name": folderName, "count": count,
		})
		return
	}
	var body struct {
		Favorited *bool  `json:"favorited"`
		FolderID  *int64 `json:"folder_id"`
	}
	if !decodeSameOriginJSON(w, r, &body) {
		return
	}
	if body.Favorited == nil || (body.FolderID != nil && *body.FolderID < 0) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	if err := store.SetFavoriteInFolder(filename, user, *body.Favorited, body.FolderID); err != nil {
		if errors.Is(err, store.ErrFavoriteFolderNotFound) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "library.folder_not_found")})
			return
		}
		log.Printf("set favorite %s for %s: %v", filename, user, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "library.favorite_failed")})
		return
	}
	favorited, _ := store.IsFavorite(filename, user)
	folderID := int64(0)
	folderName := ""
	if favorited {
		folderID, _ = store.FavoriteFolderIDFor(filename, user)
		folderName = favoriteFolderNameFor(r, user, filename)
	}
	count, _ := store.FavoriteCount(filename)
	writeJSON(w, http.StatusOK, map[string]any{
		"filename": filename, "favorited": favorited,
		"folder_id": folderID, "folder_name": folderName, "count": count,
	})
}

// decodeSameOriginJSON validates a same-origin JSON request body with strict
// unknown-field rejection and a small size cap. It writes the appropriate error
// response itself and returns false on failure.
func decodeSameOriginJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if !sameOriginRequest(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": T(r, "profile.invalid_request")})
		return false
	}
	if ct := strings.ToLower(r.Header.Get("Content-Type")); !strings.HasPrefix(ct, "application/json") {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": T(r, "profile.invalid_request")})
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return false
	}
	return true
}
