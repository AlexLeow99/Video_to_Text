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

// favoriteAssignmentsPayloads returns the legacy primary-folder map and the
// multi-folder membership map for every favorite the user owns. It is shared
// by get /api/favorites and the favorite-folder mutation responses so clients
// can resync after a folder delete moves memberships to the default folder.
func favoriteAssignmentsPayloads(user string) (map[string]int64, map[string][]int64, error) {
	memberships, err := store.ListFavoriteFolderAssignments(user)
	if err != nil {
		return nil, nil, err
	}
	primary := make(map[string]int64, len(memberships))
	for filename, folderIDs := range memberships {
		if len(folderIDs) > 0 {
			primary[filename] = folderIDs[0]
		}
	}
	return primary, memberships, nil
}

// applyFavoriteFolderMemberships decorates visible favorites with their primary
// folder and full, display-ordered membership list. It returns per-folder counts
// (one per membership, so a video in two folders counts once in each) and the
// primary/multi assignment maps embedded in the page. Favorites without a
// usable membership fall back to the default folder, mirroring the store.
func applyFavoriteFolderMemberships(favorites []store.Upload, folders []store.FavoriteFolder, memberships map[string][]int64, defaultID int64) (map[int64]int, map[string]int64, map[string][]int64) {
	known := make(map[int64]bool, len(folders))
	for _, folder := range folders {
		known[folder.ID] = true
	}
	folderCounts := map[int64]int{}
	assignments := map[string]int64{}
	folderAssignments := map[string][]int64{}
	for i := range favorites {
		ids := make([]int64, 0, len(memberships[favorites[i].Filename]))
		for _, id := range memberships[favorites[i].Filename] {
			if known[id] {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 && known[defaultID] {
			ids = []int64{defaultID}
		}
		favorites[i].FavoriteFolderID = 0
		favorites[i].FavoriteFolderIDs = []int64{}
		if len(ids) == 0 {
			continue
		}
		favorites[i].FavoriteFolderID = ids[0]
		favorites[i].FavoriteFolderIDs = ids
		assignments[favorites[i].Filename] = ids[0]
		folderAssignments[favorites[i].Filename] = append([]int64(nil), ids...)
		for _, id := range ids {
			folderCounts[id]++
		}
	}
	return folderCounts, assignments, folderAssignments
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
	memberships, err := store.ListFavoriteFolderAssignments(user)
	if err != nil {
		log.Printf("list favorite folder memberships for %s: %v", user, err)
		memberships = map[string][]int64{}
	}
	defaultID := favoriteFoldersDefaultID(folders)
	folderCounts, assignments, favoriteFolderIDs := applyFavoriteFolderMemberships(favorites, folders, memberships, defaultID)
	applyFavoriteCounts(favorites)
	displayFolders := localizedFavoriteFolders(r, folders)
	for i := range displayFolders {
		displayFolders[i].Count = folderCounts[displayFolders[i].ID]
	}
	renderPage(w, r, "favorites", T(r, "library.title"), data{
		"favorites":               favorites,
		"favoriteCount":           len(favorites),
		"folders":                 displayFolders,
		"favoriteFoldersData":     favoriteFolderListJSON(r, folders),
		"defaultFolderID":         defaultID,
		"favoriteAssignmentsData": assignments,
		"favoriteFolderIDs":       favoriteFolderIDs,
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
	memberships, err := store.ListFavoriteFolderAssignments(user)
	if err != nil {
		log.Printf("list favorite folder memberships for %s: %v", user, err)
		memberships = map[string][]int64{}
	}
	filenames := make([]string, 0, len(favorites))
	visibleAssignments := map[string]int64{}
	visibleFolderAssignments := map[string][]int64{}
	defaultID := favoriteFoldersDefaultID(folders)
	for _, favorite := range favorites {
		filenames = append(filenames, favorite.Filename)
		ids := memberships[favorite.Filename]
		if len(ids) == 0 && defaultID > 0 {
			ids = []int64{defaultID}
		}
		if len(ids) == 0 {
			continue
		}
		visibleAssignments[favorite.Filename] = ids[0]
		visibleFolderAssignments[favorite.Filename] = append([]int64(nil), ids...)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"favorites":          filenames,
		"count":              len(filenames),
		"folders":            favoriteFolderListJSON(r, folders),
		"assignments":        visibleAssignments,
		"folder_assignments": visibleFolderAssignments,
		"default_id":         defaultID,
	})
}

// favoriteFolderNameForID resolves the localized display name for folderID.
func favoriteFolderNameForID(r *http.Request, user string, folderID int64) string {
	if folderID <= 0 {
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

// favoriteFolderNameFor loads the localized folder name for a favorite's
// primary folder. It returns an empty string when the folder cannot be
// resolved.
func favoriteFolderNameFor(r *http.Request, user, filename string) string {
	folderID, err := store.FavoriteFolderIDFor(filename, user)
	if err != nil || folderID <= 0 {
		return ""
	}
	return favoriteFolderNameForID(r, user, folderID)
}

// favoriteJSONPayload builds the favorite state body shared by GET and POST.
// folderIDs is sorted in folder display order (primary first) and is rendered
// as [] when the viewer has not favorited the video.
func favoriteJSONPayload(r *http.Request, filename, user string, favorited bool, folderIDs []int64) map[string]any {
	if folderIDs == nil {
		folderIDs = []int64{}
	}
	folderID := int64(0)
	folderName := ""
	if favorited && len(folderIDs) > 0 {
		folderID = folderIDs[0]
		folderName = favoriteFolderNameForID(r, user, folderID)
	}
	count, _ := store.FavoriteCount(filename)
	return map[string]any{
		"filename": filename, "favorited": favorited,
		"folder_id": folderID, "folder_name": folderName,
		"folder_ids": folderIDs, "count": count,
	}
}

// handleFavorite reads or updates one video's favorite state. It mirrors the
// reaction API: login is required, the video must be visible to the caller, and
// writes must be same-origin JSON. Writes accept either the multi-folder
// folder_ids list (an explicit membership set) or the legacy single folder_id
// (omitting it keeps an existing favorite's folders, or uses the default for a
// new favorite). favorited=false removes the favorite everywhere; explicit
// folder ids are still validated first.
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
		folderIDs := []int64{}
		if favorited {
			ids, err := store.FavoriteFolderIDsFor(filename, user)
			if err != nil {
				log.Printf("favorite folders %s for %s: %v", filename, user, err)
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "library.favorite_failed")})
				return
			}
			folderIDs = ids
		}
		writeJSON(w, http.StatusOK, favoriteJSONPayload(r, filename, user, favorited, folderIDs))
		return
	}
	var body struct {
		Favorited *bool   `json:"favorited"`
		FolderID  *int64  `json:"folder_id"`
		FolderIDs []int64 `json:"folder_ids"`
	}
	if !decodeSameOriginJSON(w, r, &body) {
		return
	}
	if body.Favorited == nil || (body.FolderID != nil && *body.FolderID < 0) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	// A present-but-empty folder_ids list is never a valid membership set; the
	// legacy request omits the field entirely.
	if body.FolderIDs != nil && len(body.FolderIDs) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	var setErr error
	if body.FolderIDs != nil {
		// Multi-folder membership set (takes precedence over the legacy field).
		setErr = store.SetFavoriteInFolders(filename, user, *body.Favorited, body.FolderIDs)
	} else {
		setErr = store.SetFavoriteInFolder(filename, user, *body.Favorited, body.FolderID)
	}
	if setErr != nil {
		if errors.Is(setErr, store.ErrFavoriteFolderNotFound) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "library.folder_not_found")})
			return
		}
		log.Printf("set favorite %s for %s: %v", filename, user, setErr)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "library.favorite_failed")})
		return
	}
	favorited, _ := store.IsFavorite(filename, user)
	folderIDs := []int64{}
	if favorited {
		ids, err := store.FavoriteFolderIDsFor(filename, user)
		if err != nil {
			log.Printf("favorite folders %s for %s: %v", filename, user, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "library.favorite_failed")})
			return
		}
		folderIDs = ids
	}
	writeJSON(w, http.StatusOK, favoriteJSONPayload(r, filename, user, favorited, folderIDs))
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
