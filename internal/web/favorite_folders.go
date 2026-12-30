package web

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"summavox/internal/store"
)

func writeFavoriteFolderError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrFavoriteFolderNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": T(r, "library.folder_not_found")})
	case errors.Is(err, store.ErrFavoriteFolderDefault):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "library.folder_default_locked")})
	case errors.Is(err, store.ErrFavoriteFolderLimit):
		writeJSON(w, http.StatusConflict, map[string]string{"error": T(r, "library.folder_limit")})
	case errors.Is(err, store.ErrFavoriteFolderName):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "library.folder_invalid_name")})
	case errors.Is(err, store.ErrFavoriteFolderExists):
		writeJSON(w, http.StatusConflict, map[string]string{"error": T(r, "library.folder_exists")})
	case errors.Is(err, store.ErrFavoriteFolderInvalidOrder):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "library.folder_order_invalid")})
	default:
		log.Printf("favorite folder operation failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": T(r, "library.folder_failed")})
	}
}

func favoriteFolderIDFromRequest(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func favoriteFoldersPayload(r *http.Request, user string) ([]store.FavoriteFolder, []map[string]any, int64, error) {
	folders, err := store.ListFavoriteFolders(user)
	if err != nil {
		return nil, nil, 0, err
	}
	defaultID := favoriteFoldersDefaultID(folders)
	return folders, favoriteFolderListJSON(r, folders), defaultID, nil
}

// handleFavoriteFoldersList returns the user's folders (default first, then
// custom folders), with localized names for the current request language.
func (s *server) handleFavoriteFoldersList(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": T(r, "flash.please_login")})
		return
	}
	_, payload, defaultID, err := favoriteFoldersPayload(r, user)
	if err != nil {
		writeFavoriteFolderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": payload, "default_id": defaultID})
}

// handleFavoriteFolderReorder persists the user's custom folder order. The
// default folder stays pinned first and must not appear in folder_ids; the
// response is the refreshed folder list in its new order.
func (s *server) handleFavoriteFolderReorder(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": T(r, "flash.please_login")})
		return
	}
	var body struct {
		FolderIDs []int64 `json:"folder_ids"`
	}
	if !decodeSameOriginJSON(w, r, &body) {
		return
	}
	if err := store.ReorderFavoriteFolders(user, body.FolderIDs); err != nil {
		writeFavoriteFolderError(w, r, err)
		return
	}
	_, payload, defaultID, err := favoriteFoldersPayload(r, user)
	if err != nil {
		writeFavoriteFolderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": payload, "default_id": defaultID})
}

// handleFavoriteFolderCreate creates a custom folder.
func (s *server) handleFavoriteFolderCreate(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": T(r, "flash.please_login")})
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if !decodeSameOriginJSON(w, r, &body) {
		return
	}
	created, err := store.CreateFavoriteFolder(user, body.Name)
	if err != nil {
		writeFavoriteFolderError(w, r, err)
		return
	}
	_, payload, defaultID, err := favoriteFoldersPayload(r, user)
	if err != nil {
		writeFavoriteFolderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"folder":     favoriteFolderJSON(r, created),
		"folders":    payload,
		"default_id": defaultID,
	})
}

// handleFavoriteFolderRename renames a custom folder; the default folder cannot
// be renamed or deleted.
func (s *server) handleFavoriteFolderRename(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": T(r, "flash.please_login")})
		return
	}
	folderID, ok := favoriteFolderIDFromRequest(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if !decodeSameOriginJSON(w, r, &body) {
		return
	}
	if err := store.RenameFavoriteFolder(user, folderID, body.Name); err != nil {
		writeFavoriteFolderError(w, r, err)
		return
	}
	_, payload, defaultID, err := favoriteFoldersPayload(r, user)
	if err != nil {
		writeFavoriteFolderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": payload, "default_id": defaultID})
}

// handleFavoriteFolderDelete removes a custom folder, moving its favorites to
// the user's default folder.
func (s *server) handleFavoriteFolderDelete(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": T(r, "flash.please_login")})
		return
	}
	if !sameOriginRequest(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	folderID, ok := favoriteFolderIDFromRequest(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": T(r, "profile.invalid_request")})
		return
	}
	if err := store.DeleteFavoriteFolder(user, folderID); err != nil {
		writeFavoriteFolderError(w, r, err)
		return
	}
	_, payload, defaultID, err := favoriteFoldersPayload(r, user)
	if err != nil {
		writeFavoriteFolderError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": payload, "default_id": defaultID})
}
