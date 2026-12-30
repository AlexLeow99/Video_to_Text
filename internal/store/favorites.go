package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// DefaultFavoriteFolderName is the stored name of the folder automatically
// created for every user. The web layer localizes it for display; custom
// folders keep the name the user chose.
const DefaultFavoriteFolderName = "默认收藏夹"

const (
	MaxFavoriteFolders         = 20
	MaxFavoriteFolderNameRunes = 30
)

var (
	ErrFavoriteFolderNotFound     = errors.New("favorite folder not found")
	ErrFavoriteFolderDefault      = errors.New("default favorite folder is locked")
	ErrFavoriteFolderLimit        = errors.New("too many favorite folders")
	ErrFavoriteFolderName         = errors.New("invalid favorite folder name")
	ErrFavoriteFolderExists       = errors.New("favorite folder already exists")
	ErrFavoriteFolderInvalidOrder = errors.New("invalid favorite folder order")
)

// FavoriteFolder is one user-defined favorites folder. IsDefault marks the
// folder that always exists and receives legacy/unassigned favorites.
type FavoriteFolder struct {
	ID          int64
	Username    string
	Name        string
	DisplayName string
	IsDefault   bool
	CreatedAt   string
	// Count is the number of visible favorites in the folder; filled by the
	// web layer when rendering the favorites page.
	Count int
}

func scanFavoriteFolder(row interface{ Scan(...any) error }) (FavoriteFolder, error) {
	var folder FavoriteFolder
	var isDefault int
	if err := row.Scan(&folder.ID, &folder.Username, &folder.Name, &isDefault, &folder.CreatedAt); err != nil {
		return FavoriteFolder{}, err
	}
	folder.IsDefault = isDefault != 0
	folder.DisplayName = folder.Name
	return folder, nil
}

// normalizeFavoriteFolderName trims and validates a custom folder name.
func normalizeFavoriteFolderName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxFavoriteFolderNameRunes {
		return "", ErrFavoriteFolderName
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return "", ErrFavoriteFolderName
		}
	}
	return name, nil
}

// EnsureDefaultFolder returns the user's default favorites folder, creating it
// if needed, and assigns any legacy/unassigned favorite rows to it. It is safe
// to call repeatedly and is invoked lazily by every favorites entry point.
func EnsureDefaultFolder(username string) (FavoriteFolder, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return FavoriteFolder{}, fmt.Errorf("favorite folder requires a username")
	}
	tx, err := db.Begin()
	if err != nil {
		return FavoriteFolder{}, fmt.Errorf("ensure default folder: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	folder, err := scanFavoriteFolder(tx.QueryRow(
		`SELECT id, username, name, is_default, created_at FROM favorite_folders
		 WHERE username = ? AND is_default = 1 ORDER BY id LIMIT 1`, username))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// If a custom folder already uses the reserved default name (from an
		// older/imported row), promote it instead of creating a duplicate.
		folder, err = scanFavoriteFolder(tx.QueryRow(
			`SELECT id, username, name, is_default, created_at FROM favorite_folders
			 WHERE username = ? AND name = ? COLLATE NOCASE ORDER BY id LIMIT 1`,
			username, DefaultFavoriteFolderName))
		if errors.Is(err, sql.ErrNoRows) {
			createdAt := Now()
			result, insertErr := tx.Exec(
				`INSERT INTO favorite_folders (username, name, is_default, created_at) VALUES (?,?,1,?)`,
				username, DefaultFavoriteFolderName, createdAt)
			if insertErr != nil {
				return FavoriteFolder{}, fmt.Errorf("create default favorite folder: %w", insertErr)
			}
			id, _ := result.LastInsertId()
			folder = FavoriteFolder{
				ID: id, Username: username, Name: DefaultFavoriteFolderName,
				DisplayName: DefaultFavoriteFolderName, IsDefault: true, CreatedAt: createdAt,
			}
		} else if err != nil {
			return FavoriteFolder{}, fmt.Errorf("find default favorite folder: %w", err)
		} else {
			folder.IsDefault = true
			folder.DisplayName = folder.Name
			if _, err := tx.Exec(`UPDATE favorite_folders SET is_default = 1 WHERE id = ?`, folder.ID); err != nil {
				return FavoriteFolder{}, fmt.Errorf("promote default favorite folder: %w", err)
			}
		}
	case err != nil:
		return FavoriteFolder{}, fmt.Errorf("load default favorite folder: %w", err)
	default:
		folder.DisplayName = folder.Name
	}

	// Assign legacy rows and rows whose folder disappeared (or belongs to a
	// stale/foreign folder id) to the default folder.
	if _, err := tx.Exec(
		`UPDATE video_favorites SET folder_id = ?
		 WHERE username = ? AND (folder_id = 0 OR folder_id NOT IN (
		   SELECT id FROM favorite_folders WHERE username = ?))`,
		folder.ID, username, username); err != nil {
		return FavoriteFolder{}, fmt.Errorf("migrate favorite folders: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return FavoriteFolder{}, fmt.Errorf("commit default folder: %w", err)
	}
	return folder, nil
}

// ListFavoriteFolders returns the user's folders, default first, custom folders
// in their saved display order after it; the default folder is always present.
// Rows that predate ordering (or otherwise share a sort_order) fall back to
// their creation order.
func ListFavoriteFolders(username string) ([]FavoriteFolder, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return []FavoriteFolder{}, nil
	}
	if _, err := EnsureDefaultFolder(username); err != nil {
		return nil, err
	}
	rows, err := db.Query(
		`SELECT id, username, name, is_default, created_at FROM favorite_folders
		 WHERE username = ? ORDER BY is_default DESC, sort_order ASC, id ASC`, username)
	if err != nil {
		return nil, fmt.Errorf("list favorite folders: %w", err)
	}
	defer rows.Close()
	result := []FavoriteFolder{}
	for rows.Next() {
		folder, err := scanFavoriteFolder(rows)
		if err != nil {
			return nil, fmt.Errorf("scan favorite folder: %w", err)
		}
		result = append(result, folder)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list favorite folders: %w", err)
	}
	return result, nil
}

// CreateFavoriteFolder creates a custom folder for the user.
func CreateFavoriteFolder(username, name string) (FavoriteFolder, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return FavoriteFolder{}, fmt.Errorf("favorite folder requires a username")
	}
	name, err := normalizeFavoriteFolderName(name)
	if err != nil {
		return FavoriteFolder{}, err
	}
	if _, err := EnsureDefaultFolder(username); err != nil {
		return FavoriteFolder{}, err
	}
	tx, err := db.Begin()
	if err != nil {
		return FavoriteFolder{}, fmt.Errorf("create favorite folder: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var total int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM favorite_folders WHERE username = ?`, username).Scan(&total); err != nil {
		return FavoriteFolder{}, fmt.Errorf("count favorite folders: %w", err)
	}
	if total >= MaxFavoriteFolders {
		return FavoriteFolder{}, ErrFavoriteFolderLimit
	}
	var existing int64
	err = tx.QueryRow(
		`SELECT id FROM favorite_folders WHERE username = ? AND name = ? COLLATE NOCASE LIMIT 1`,
		username, name).Scan(&existing)
	if err == nil {
		return FavoriteFolder{}, ErrFavoriteFolderExists
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return FavoriteFolder{}, fmt.Errorf("check favorite folder name: %w", err)
	}
	// New custom folders go to the end of the user's current folder order.
	var sortOrder int
	if err := tx.QueryRow(
		`SELECT COALESCE(MAX(sort_order),0)+1 FROM favorite_folders
		 WHERE username = ? AND is_default = 0`, username).Scan(&sortOrder); err != nil {
		return FavoriteFolder{}, fmt.Errorf("next favorite folder order: %w", err)
	}
	createdAt := Now()
	result, err := tx.Exec(
		`INSERT INTO favorite_folders (username, name, is_default, sort_order, created_at) VALUES (?,?,0,?,?)`,
		username, name, sortOrder, createdAt)
	if err != nil {
		if strings.Contains(strings.ToUpper(err.Error()), "UNIQUE") {
			return FavoriteFolder{}, ErrFavoriteFolderExists
		}
		return FavoriteFolder{}, fmt.Errorf("insert favorite folder: %w", err)
	}
	id, _ := result.LastInsertId()
	if err := tx.Commit(); err != nil {
		return FavoriteFolder{}, fmt.Errorf("commit favorite folder: %w", err)
	}
	return FavoriteFolder{ID: id, Username: username, Name: name, DisplayName: name, CreatedAt: createdAt}, nil
}

// RenameFavoriteFolder renames one custom folder. The default folder name is
// localized by the UI and cannot be renamed.
func RenameFavoriteFolder(username string, folderID int64, name string) error {
	username = strings.TrimSpace(username)
	if username == "" || folderID <= 0 {
		return ErrFavoriteFolderNotFound
	}
	name, err := normalizeFavoriteFolderName(name)
	if err != nil {
		return err
	}
	if _, err := EnsureDefaultFolder(username); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("rename favorite folder: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	folder, err := scanFavoriteFolder(tx.QueryRow(
		`SELECT id, username, name, is_default, created_at FROM favorite_folders WHERE id = ? AND username = ?`,
		folderID, username))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrFavoriteFolderNotFound
	}
	if err != nil {
		return fmt.Errorf("load favorite folder: %w", err)
	}
	if folder.IsDefault {
		return ErrFavoriteFolderDefault
	}
	var duplicate int64
	err = tx.QueryRow(
		`SELECT id FROM favorite_folders WHERE username = ? AND name = ? COLLATE NOCASE AND id != ? LIMIT 1`,
		username, name, folderID).Scan(&duplicate)
	if err == nil {
		return ErrFavoriteFolderExists
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check favorite folder name: %w", err)
	}
	if _, err := tx.Exec(`UPDATE favorite_folders SET name = ? WHERE id = ? AND username = ?`, name, folderID, username); err != nil {
		if strings.Contains(strings.ToUpper(err.Error()), "UNIQUE") {
			return ErrFavoriteFolderExists
		}
		return fmt.Errorf("rename favorite folder: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit favorite folder rename: %w", err)
	}
	return nil
}

// DeleteFavoriteFolder removes a custom folder and moves its favorites to the
// user's default folder. The default folder itself cannot be deleted.
func DeleteFavoriteFolder(username string, folderID int64) error {
	username = strings.TrimSpace(username)
	if username == "" || folderID <= 0 {
		return ErrFavoriteFolderNotFound
	}
	defaultFolder, err := EnsureDefaultFolder(username)
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("delete favorite folder: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	folder, err := scanFavoriteFolder(tx.QueryRow(
		`SELECT id, username, name, is_default, created_at FROM favorite_folders WHERE id = ? AND username = ?`,
		folderID, username))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrFavoriteFolderNotFound
	}
	if err != nil {
		return fmt.Errorf("load favorite folder: %w", err)
	}
	if folder.IsDefault {
		return ErrFavoriteFolderDefault
	}
	if _, err := tx.Exec(
		`UPDATE video_favorites SET folder_id = ? WHERE username = ? AND folder_id = ?`,
		defaultFolder.ID, username, folderID); err != nil {
		return fmt.Errorf("move favorites to default folder: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM favorite_folders WHERE id = ? AND username = ?`, folderID, username); err != nil {
		return fmt.Errorf("delete favorite folder: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit favorite folder delete: %w", err)
	}
	return nil
}

// ReorderFavoriteFolders persists a new display order for the user's custom
// folders. folderIDs must list every custom folder exactly once and must not
// include the default folder, which always stays pinned first. Validation
// happens before any write, so an invalid request leaves the stored order
// untouched; the new sort_order values are then applied in one transaction.
func ReorderFavoriteFolders(username string, folderIDs []int64) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return fmt.Errorf("favorite folder requires a username")
	}
	if _, err := EnsureDefaultFolder(username); err != nil {
		return err
	}
	folders, err := ListFavoriteFolders(username)
	if err != nil {
		return err
	}
	customIDs := make(map[int64]bool, len(folders))
	for _, folder := range folders {
		if !folder.IsDefault {
			customIDs[folder.ID] = true
		}
	}
	// An empty list is never a valid order, even for a user without custom
	// folders: it would otherwise look like a successful no-op.
	if len(folderIDs) == 0 || len(folderIDs) != len(customIDs) {
		return ErrFavoriteFolderInvalidOrder
	}
	seen := make(map[int64]bool, len(folderIDs))
	for _, id := range folderIDs {
		if id <= 0 || !customIDs[id] || seen[id] {
			return ErrFavoriteFolderInvalidOrder
		}
		seen[id] = true
	}
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("reorder favorite folders: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for i, id := range folderIDs {
		result, err := tx.Exec(
			`UPDATE favorite_folders SET sort_order = ? WHERE id = ? AND username = ? AND is_default = 0`,
			i+1, id, username)
		if err != nil {
			return fmt.Errorf("reorder favorite folders: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("reorder favorite folders: %w", err)
		}
		if affected != 1 {
			// Another request removed (or promoted) the folder after
			// validation; report a stale/invalid order so the caller refreshes.
			return fmt.Errorf("reorder favorite folders: folder %d not updated: %w", id, ErrFavoriteFolderInvalidOrder)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit favorite folder order: %w", err)
	}
	return nil
}

// SetFavorite adds or removes a video from a user's favorites, using the
// default folder for new favorites.
func SetFavorite(filename, username string, favorited bool) error {
	return SetFavoriteInFolder(filename, username, favorited, nil)
}

// SetFavoriteInFolder adds/moves/removes a favorite. A nil folderID keeps an
// existing favorite's current folder (or uses the default for a new favorite).
// An explicit folderID must belong to the user.
func SetFavoriteInFolder(filename, username string, favorited bool, folderID *int64) error {
	if filename == "" || username == "" {
		return fmt.Errorf("favorite requires a filename and username")
	}
	// An explicit folder id must exist and belong to the user for writes and
	// removals alike; a rejected request must not delete an existing favorite.
	var explicitFolder int64
	if folderID != nil && *folderID > 0 {
		err := db.QueryRow(
			`SELECT id FROM favorite_folders WHERE id = ? AND username = ?`,
			*folderID, username).Scan(&explicitFolder)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrFavoriteFolderNotFound
		}
		if err != nil {
			return fmt.Errorf("validate favorite folder: %w", err)
		}
	}
	if !favorited {
		_, err := db.Exec(
			`DELETE FROM video_favorites WHERE filename = ? AND username = ?`,
			filename, username)
		return err
	}
	defaultFolder, err := EnsureDefaultFolder(username)
	if err != nil {
		return err
	}
	targetFolder := defaultFolder.ID
	if explicitFolder > 0 {
		targetFolder = explicitFolder
	} else {
		// No explicit folder: keep the current folder when the favorite already
		// exists, so legacy clients / repeated calls are idempotent.
		var current int64
		err := db.QueryRow(
			`SELECT folder_id FROM video_favorites WHERE filename = ? AND username = ?`,
			filename, username).Scan(&current)
		if err == nil && current > 0 {
			var exists int64
			if err := db.QueryRow(
				`SELECT id FROM favorite_folders WHERE id = ? AND username = ?`,
				current, username).Scan(&exists); err == nil {
				targetFolder = exists
			}
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("load current favorite folder: %w", err)
		}
	}
	_, err = db.Exec(
		`INSERT INTO video_favorites (filename, username, created_at, folder_id) VALUES (?,?,?,?)
		 ON CONFLICT(filename, username) DO UPDATE SET folder_id = excluded.folder_id`,
		filename, username, Now(), targetFolder)
	return err
}

// IsFavorite reports whether the user has favorited the video.
func IsFavorite(filename, username string) (bool, error) {
	if filename == "" || username == "" {
		return false, nil
	}
	var one int
	err := db.QueryRow(
		`SELECT 1 FROM video_favorites WHERE filename = ? AND username = ?`,
		filename, username).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("favorite state: %w", err)
	}
	return true, nil
}

// FavoriteFolderIDFor returns the folder containing the user's favorite, or 0
// when the video is not favorited by the user.
func FavoriteFolderIDFor(filename, username string) (int64, error) {
	if filename == "" || username == "" {
		return 0, nil
	}
	defaultFolder, err := EnsureDefaultFolder(username)
	if err != nil {
		return 0, err
	}
	var folderID int64
	err = db.QueryRow(
		`SELECT folder_id FROM video_favorites WHERE filename = ? AND username = ?`,
		filename, username).Scan(&folderID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("favorite folder: %w", err)
	}
	if folderID <= 0 {
		return defaultFolder.ID, nil
	}
	return folderID, nil
}

// ListFavoriteAssignments maps the user's favorite filenames to their folder
// ids. It also ensures legacy rows have been assigned to the default folder.
func ListFavoriteAssignments(username string) (map[string]int64, error) {
	result := map[string]int64{}
	username = strings.TrimSpace(username)
	if username == "" {
		return result, nil
	}
	defaultFolder, err := EnsureDefaultFolder(username)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(
		`SELECT filename, folder_id FROM video_favorites WHERE username = ?`, username)
	if err != nil {
		return nil, fmt.Errorf("list favorite assignments: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var filename string
		var folderID int64
		if err := rows.Scan(&filename, &folderID); err != nil {
			return nil, fmt.Errorf("scan favorite assignment: %w", err)
		}
		if folderID <= 0 {
			folderID = defaultFolder.ID
		}
		result[filename] = folderID
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list favorite assignments: %w", err)
	}
	return result, nil
}

// ListFavoriteFilenames returns a user's favorite video filenames, newest
// first. It intentionally includes rows for videos that may no longer exist so
// clients can keep an accurate "favorited" state for an owner preview; callers
// that render videos should use ListFavorites.
func ListFavoriteFilenames(username string) ([]string, error) {
	result := []string{}
	if username == "" {
		return result, nil
	}
	rows, err := db.Query(
		`SELECT filename FROM video_favorites WHERE username = ?
		 ORDER BY created_at DESC, rowid DESC`, username)
	if err != nil {
		return nil, fmt.Errorf("list favorites: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var filename string
		if err := rows.Scan(&filename); err != nil {
			return nil, fmt.Errorf("scan favorite: %w", err)
		}
		result = append(result, filename)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list favorites: %w", err)
	}
	return result, nil
}

// ListFavorites returns the favorited videos that are still visible to the
// user, newest favorite first. Draft, failed and other users' unpublished
// videos are excluded; an owner's own ready preview remains visible.
func ListFavorites(username string) ([]Upload, error) {
	if username == "" {
		return []Upload{}, nil
	}
	return queryUploads(
		`SELECT `+uploadCols+` FROM uploads
		 WHERE filename IN (SELECT filename FROM video_favorites WHERE username = ?)
		   AND COALESCE(status,'ready') = 'ready'
		   AND (COALESCE(published,1) = 1 OR username = ?)
		 ORDER BY
		   (SELECT f.created_at FROM video_favorites f
		     WHERE f.filename = uploads.filename AND f.username = ?) DESC,
		   (SELECT f.rowid FROM video_favorites f
		     WHERE f.filename = uploads.filename AND f.username = ?) DESC,
		   id DESC`,
		username, username, username, username)
}

// FavoriteCount returns the total number of distinct users who favorited the
// video across every folder.
func FavoriteCount(filename string) (int, error) {
	if filename == "" {
		return 0, nil
	}
	var count int
	if err := db.QueryRow(
		`SELECT COUNT(DISTINCT username) FROM video_favorites WHERE filename = ?`,
		filename).Scan(&count); err != nil {
		return 0, fmt.Errorf("favorite count: %w", err)
	}
	return count, nil
}

// FavoriteCounts returns total-user counts for a batch of videos. Missing
// videos are absent from the map (callers read zero).
func FavoriteCounts(filenames []string) (map[string]int, error) {
	result := map[string]int{}
	seen := map[string]bool{}
	unique := make([]string, 0, len(filenames))
	args := make([]any, 0, len(filenames))
	for _, filename := range filenames {
		if filename == "" || seen[filename] {
			continue
		}
		seen[filename] = true
		unique = append(unique, filename)
		args = append(args, filename)
	}
	if len(unique) == 0 {
		return result, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(unique)), ",")
	rows, err := db.Query(
		`SELECT filename, COUNT(DISTINCT username) FROM video_favorites
		 WHERE filename IN (`+placeholders+`) GROUP BY filename`, args...)
	if err != nil {
		return nil, fmt.Errorf("favorite counts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var filename string
		var count int
		if err := rows.Scan(&filename, &count); err != nil {
			return nil, fmt.Errorf("scan favorite count: %w", err)
		}
		result[filename] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("favorite counts: %w", err)
	}
	return result, nil
}

// DeleteFavoritesFor removes every favorite row that references a deleted
// video. Callers should pair this with DeleteUpload.
func DeleteFavoritesFor(filename string) {
	_, _ = db.Exec(`DELETE FROM video_favorites WHERE filename = ?`, filename)
}
