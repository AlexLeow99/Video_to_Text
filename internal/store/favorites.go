package store

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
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
// if needed, assigns any legacy/unassigned favorite rows to it, and backfills
// the multi-folder membership table. It is safe to call repeatedly and is
// invoked lazily by every favorites entry point.
func EnsureDefaultFolder(username string) (FavoriteFolder, error) {
	folder, err := ensureDefaultFolderRow(username)
	if err != nil {
		return FavoriteFolder{}, err
	}
	if err := ensureFavoriteFolderMemberships(username); err != nil {
		return FavoriteFolder{}, err
	}
	return folder, nil
}

// EnsureFavoriteFolderMemberships backfills the video_favorite_folders mapping
// table for username. Every video_favorites row keeps at least one valid
// membership (its legacy folder_id when owned, otherwise the default folder),
// existing multi-folder memberships are preserved, and the legacy
// video_favorites.folder_id column is re-synced to the primary membership
// (the first folder in display order). It is safe to call repeatedly.
func EnsureFavoriteFolderMemberships(username string) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return nil
	}
	if _, err := ensureDefaultFolderRow(username); err != nil {
		return err
	}
	return ensureFavoriteFolderMemberships(username)
}

// ensureDefaultFolderRow finds, creates or promotes the user's default folder
// and assigns stale/missing video_favorites.folder_id rows to it. It is the
// row-level half of EnsureDefaultFolder and does not touch the membership
// table.
func ensureDefaultFolderRow(username string) (FavoriteFolder, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return FavoriteFolder{}, fmt.Errorf("favorite folder requires a username")
	}
	tx, err := db.Begin()
	if err != nil {
		return FavoriteFolder{}, fmt.Errorf("ensure default folder: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	folder, err := ensureDefaultFolderTx(tx, username)
	if err != nil {
		return FavoriteFolder{}, err
	}
	if err := tx.Commit(); err != nil {
		return FavoriteFolder{}, fmt.Errorf("commit default folder: %w", err)
	}
	return folder, nil
}

// ensureDefaultFolderTx is ensureDefaultFolderRow's transactional core. It
// only uses tx so callers can compose it with other writes atomically.
func ensureDefaultFolderTx(tx *sql.Tx, username string) (FavoriteFolder, error) {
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
	return folder, nil
}

// ensureFavoriteFolderMemberships runs the membership backfill in one
// transaction. Callers must already have ensured the default folder exists
// (ensureDefaultFolderRow does that).
func ensureFavoriteFolderMemberships(username string) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("ensure favorite folder memberships: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := backfillFavoriteFolderMembershipsTx(tx, username); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit favorite folder memberships: %w", err)
	}
	return nil
}

// backfillFavoriteFolderMembershipsTx makes video_favorite_folders the source
// of truth for the user's favorites, repairing legacy rows and syncing the
// primary folder back onto video_favorites.folder_id. Existing memberships are
// never removed here except when they point at a folder the user no longer
// owns or have no favorite row left.
func backfillFavoriteFolderMembershipsTx(tx *sql.Tx, username string) error {
	folderRows, err := tx.Query(
		`SELECT id FROM favorite_folders WHERE username = ?
		 ORDER BY is_default DESC, sort_order ASC, id ASC`, username)
	if err != nil {
		return fmt.Errorf("load favorite folders for memberships: %w", err)
	}
	folderOrder := []int64{}
	validFolders := map[int64]bool{}
	for folderRows.Next() {
		var id int64
		if err := folderRows.Scan(&id); err != nil {
			folderRows.Close()
			return fmt.Errorf("scan favorite folder for memberships: %w", err)
		}
		folderOrder = append(folderOrder, id)
		validFolders[id] = true
	}
	if err := folderRows.Err(); err != nil {
		folderRows.Close()
		return fmt.Errorf("load favorite folders for memberships: %w", err)
	}
	folderRows.Close()
	if len(folderOrder) == 0 {
		return fmt.Errorf("favorite folder memberships: no folders for %q", username)
	}
	// The default folder is pinned first by display order; prefer its explicit
	// flag so a corrupted/legacy state still falls back to it.
	defaultID := folderOrder[0]
	var flaggedDefault int64
	err = tx.QueryRow(
		`SELECT id FROM favorite_folders WHERE username = ? AND is_default = 1 ORDER BY id LIMIT 1`,
		username).Scan(&flaggedDefault)
	if err == nil {
		defaultID = flaggedDefault
	} else if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("load default favorite folder for memberships: %w", err)
	}

	// Memberships for folders the user no longer owns are stale; drop them so
	// the favorite row can be repaired below.
	if _, err := tx.Exec(
		`DELETE FROM video_favorite_folders
		 WHERE username = ? AND folder_id NOT IN (
		   SELECT id FROM favorite_folders WHERE username = ?)`,
		username, username); err != nil {
		return fmt.Errorf("remove stale favorite memberships: %w", err)
	}
	// Memberships without a favorite row are orphans (e.g. a row deleted by
	// hand or by an older release); the favorite table is canonical for which
	// videos are favorited.
	if _, err := tx.Exec(
		`DELETE FROM video_favorite_folders
		 WHERE username = ? AND filename NOT IN (
		   SELECT filename FROM video_favorites WHERE username = ?)`,
		username, username); err != nil {
		return fmt.Errorf("remove orphan favorite memberships: %w", err)
	}

	memberRows, err := tx.Query(
		`SELECT filename, folder_id FROM video_favorite_folders WHERE username = ?`, username)
	if err != nil {
		return fmt.Errorf("load favorite memberships: %w", err)
	}
	memberships := map[string]map[int64]bool{}
	for memberRows.Next() {
		var filename string
		var folderID int64
		if err := memberRows.Scan(&filename, &folderID); err != nil {
			memberRows.Close()
			return fmt.Errorf("scan favorite membership: %w", err)
		}
		if memberships[filename] == nil {
			memberships[filename] = map[int64]bool{}
		}
		memberships[filename][folderID] = true
	}
	if err := memberRows.Err(); err != nil {
		memberRows.Close()
		return fmt.Errorf("load favorite memberships: %w", err)
	}
	memberRows.Close()

	favRows, err := tx.Query(
		`SELECT filename, folder_id, created_at FROM video_favorites WHERE username = ?`, username)
	if err != nil {
		return fmt.Errorf("load favorites for memberships: %w", err)
	}
	type favoriteRow struct {
		filename  string
		folderID  int64
		createdAt string
	}
	favorites := []favoriteRow{}
	for favRows.Next() {
		var row favoriteRow
		if err := favRows.Scan(&row.filename, &row.folderID, &row.createdAt); err != nil {
			favRows.Close()
			return fmt.Errorf("scan favorite for memberships: %w", err)
		}
		favorites = append(favorites, row)
	}
	if err := favRows.Err(); err != nil {
		favRows.Close()
		return fmt.Errorf("load favorites for memberships: %w", err)
	}
	favRows.Close()

	for _, favorite := range favorites {
		set := memberships[favorite.filename]
		if len(set) == 0 {
			// Legacy row: use its folder when the user still owns it, otherwise
			// the default folder.
			target := favorite.folderID
			if target <= 0 || !validFolders[target] {
				target = defaultID
			}
			createdAt := favorite.createdAt
			if createdAt == "" {
				createdAt = Now()
			}
			if _, err := tx.Exec(
				`INSERT OR IGNORE INTO video_favorite_folders (filename, username, folder_id, created_at)
				 VALUES (?,?,?,?)`,
				favorite.filename, username, target, createdAt); err != nil {
				return fmt.Errorf("backfill favorite membership: %w", err)
			}
			set = map[int64]bool{target: true}
			memberships[favorite.filename] = set
		}
		// Primary membership = first folder in display order. This keeps the
		// legacy folder_id column meaningful without collapsing other folders.
		primary := int64(0)
		for _, folderID := range folderOrder {
			if set[folderID] {
				primary = folderID
				break
			}
		}
		if primary == 0 {
			// Defensive: the set became invalid after the cleanup above.
			primary = defaultID
			if _, err := tx.Exec(
				`INSERT OR IGNORE INTO video_favorite_folders (filename, username, folder_id, created_at)
				 VALUES (?,?,?,?)`,
				favorite.filename, username, primary, Now()); err != nil {
				return fmt.Errorf("repair favorite membership: %w", err)
			}
		}
		if favorite.folderID != primary {
			if _, err := tx.Exec(
				`UPDATE video_favorites SET folder_id = ? WHERE filename = ? AND username = ?`,
				primary, favorite.filename, username); err != nil {
				return fmt.Errorf("sync primary favorite folder: %w", err)
			}
		}
	}
	return nil
}

// ensureAllFavoriteFolderMemberships backfills every user who has favorites.
// Init runs it once so databases upgraded from older releases already have a
// complete membership table before any lazy entry point is touched.
func ensureAllFavoriteFolderMemberships() error {
	rows, err := db.Query(`SELECT DISTINCT username FROM video_favorites WHERE username != '' ORDER BY username`)
	if err != nil {
		return fmt.Errorf("list favorite owners: %w", err)
	}
	usernames := []string{}
	for rows.Next() {
		var username string
		if err := rows.Scan(&username); err != nil {
			rows.Close()
			return fmt.Errorf("scan favorite owner: %w", err)
		}
		usernames = append(usernames, username)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("list favorite owners: %w", err)
	}
	rows.Close()
	for _, username := range usernames {
		if _, err := EnsureDefaultFolder(username); err != nil {
			return fmt.Errorf("backfill favorite folders for %q: %w", username, err)
		}
	}
	return nil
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

// DeleteFavoriteFolder removes a custom folder and moves every membership in
// it to the user's default folder. Memberships in other folders stay, and
// favorites that are already in the default folder are not duplicated. The
// default folder itself cannot be deleted.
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
	// Move every membership in the deleted folder to the default folder while
	// keeping memberships in other folders. INSERT OR IGNORE avoids duplicates
	// for favorites that already belong to the default folder.
	if _, err := tx.Exec(
		`INSERT OR IGNORE INTO video_favorite_folders (filename, username, folder_id, created_at)
		 SELECT m.filename, m.username, ?, m.created_at
		 FROM video_favorite_folders m
		 WHERE m.username = ? AND m.folder_id = ?`,
		defaultFolder.ID, username, folderID); err != nil {
		return fmt.Errorf("move favorites to default folder: %w", err)
	}
	if _, err := tx.Exec(
		`DELETE FROM video_favorite_folders WHERE username = ? AND folder_id = ?`,
		username, folderID); err != nil {
		return fmt.Errorf("remove deleted favorite folder memberships: %w", err)
	}
	// Re-sync every favorite's legacy folder_id with its deterministic primary
	// membership. Favorites whose primary was the deleted folder now fall back
	// to the default folder; memberships in other folders remain intact.
	if err := syncPrimaryFavoriteFoldersTx(tx, username); err != nil {
		return err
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
	// Reordering can change which custom folder comes first, so the primary
	// (legacy folder_id) of multi-folder favorites changes with it.
	if err := syncPrimaryFavoriteFoldersTx(tx, username); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit favorite folder order: %w", err)
	}
	return nil
}

// SetFavorite adds or removes a video from a user's favorites, using the
// default folder for new favorites and preserving existing memberships.
func SetFavorite(filename, username string, favorited bool) error {
	return SetFavoriteInFolder(filename, username, favorited, nil)
}

// SetFavoriteInFolder adds/moves/removes a favorite while keeping the legacy
// single-folder API. A nil folderID keeps an existing favorite's memberships
// (or uses the default folder for a new favorite). An explicit folderID must
// belong to the user and replaces all memberships with that one folder, matching
// the legacy move semantics. favorited=false removes the favorite everywhere.
func SetFavoriteInFolder(filename, username string, favorited bool, folderID *int64) error {
	username = strings.TrimSpace(username)
	if filename == "" || username == "" {
		return fmt.Errorf("favorite requires a filename and username")
	}
	explicitFolder := int64(0)
	if folderID != nil && *folderID > 0 {
		explicitFolder = *folderID
	}
	if !favorited {
		// An explicit folder id must exist and belong to the user even for
		// removals; a rejected request must not delete an existing favorite.
		if explicitFolder > 0 {
			if err := ensureFavoriteFolderOwned(username, explicitFolder); err != nil {
				return err
			}
		}
		return SetFavoriteInFolders(filename, username, false, nil)
	}
	if explicitFolder > 0 {
		// Legacy move/set semantics: exactly one folder, replacing any previous
		// multi-folder memberships.
		return SetFavoriteInFolders(filename, username, true, []int64{explicitFolder})
	}
	// No explicit folder: keep the current memberships when the favorite already
	// exists, so legacy clients / repeated calls are idempotent. A new favorite
	// goes to the default folder.
	defaultFolder, err := EnsureDefaultFolder(username)
	if err != nil {
		return err
	}
	current, err := FavoriteFolderIDsFor(filename, username)
	if err != nil {
		return err
	}
	if len(current) > 0 {
		return nil
	}
	return SetFavoriteInFolders(filename, username, true, []int64{defaultFolder.ID})
}

// SetFavoriteInFolders sets the exact set of folders containing a favorite.
//
// favorited=false unfavorites the video everywhere: its memberships and its
// video_favorites row are deleted. When folderIDs is non-nil it is still
// validated first (non-empty, positive, owned by username), so an invalid
// request never removes the favorite.
//
// favorited=true requires a non-empty folderIDs list. Every id is validated
// before any write; invalid, non-positive or foreign ids return
// ErrFavoriteFolderNotFound and leave the stored state untouched. Memberships
// are then replaced with exactly the requested list and
// video_favorites.folder_id is set to the primary folder (the first requested
// folder in display order).
func SetFavoriteInFolders(filename, username string, favorited bool, folderIDs []int64) error {
	username = strings.TrimSpace(username)
	if filename == "" || username == "" {
		return fmt.Errorf("favorite requires a filename and username")
	}
	if folderIDs == nil {
		if favorited {
			return ErrFavoriteFolderNotFound
		}
		// Unfavorite everywhere without touching folder state.
		return deleteFavoriteEverywhere(filename, username)
	}
	if len(folderIDs) == 0 {
		if favorited {
			return ErrFavoriteFolderNotFound
		}
		// An empty list on removal carries no folder to validate: unfavorite
		// everywhere. (The HTTP API rejects a present-but-empty folder_ids
		// field with 400 before reaching the store.)
		return deleteFavoriteEverywhere(filename, username)
	}

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("set favorite folders: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Validate every requested folder before writing anything. Non-positive,
	// missing and foreign folder ids are rejected atomically.
	requested := make(map[int64]bool, len(folderIDs))
	if err := validateFavoriteFoldersTx(tx, username, folderIDs, requested); err != nil {
		return err
	}
	if !favorited {
		if _, err := tx.Exec(
			`DELETE FROM video_favorite_folders WHERE filename = ? AND username = ?`,
			filename, username); err != nil {
			return fmt.Errorf("remove favorite memberships: %w", err)
		}
		if _, err := tx.Exec(
			`DELETE FROM video_favorites WHERE filename = ? AND username = ?`,
			filename, username); err != nil {
			return fmt.Errorf("remove favorite: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit favorite removal: %w", err)
		}
		return nil
	}

	// Validation passed. Make sure the default folder exists and legacy rows
	// have consistent memberships before applying the requested set.
	if _, err := ensureDefaultFolderTx(tx, username); err != nil {
		return err
	}
	if err := backfillFavoriteFolderMembershipsTx(tx, username); err != nil {
		return err
	}

	// Re-read the folders in display order: the default folder may have just
	// been created or promoted. The primary is the first requested folder in
	// that order, independent of the order the client sent.
	folders, err := favoriteFoldersTx(tx, username)
	if err != nil {
		return err
	}
	primary := int64(0)
	for _, folder := range folders {
		if requested[folder.ID] {
			primary = folder.ID
			break
		}
	}
	if primary == 0 {
		return ErrFavoriteFolderNotFound
	}

	// Preserve the original favorite timestamp when the row already exists;
	// the upsert only changes the primary folder.
	now := Now()
	if _, err := tx.Exec(
		`INSERT INTO video_favorites (filename, username, created_at, folder_id) VALUES (?,?,?,?)
		 ON CONFLICT(filename, username) DO UPDATE SET folder_id = excluded.folder_id`,
		filename, username, now, primary); err != nil {
		return fmt.Errorf("upsert favorite: %w", err)
	}

	// Keep existing membership rows (and their created_at) for folders that
	// remain requested, add new ones, and delete memberships not requested.
	requestedIDs := sortedInt64Keys(requested)
	placeholders := make([]string, 0, len(requestedIDs))
	deleteArgs := []any{filename, username}
	for _, id := range requestedIDs {
		placeholders = append(placeholders, "?")
		deleteArgs = append(deleteArgs, id)
	}
	if _, err := tx.Exec(
		`DELETE FROM video_favorite_folders
		 WHERE filename = ? AND username = ? AND folder_id NOT IN (`+strings.Join(placeholders, ",")+`)`,
		deleteArgs...); err != nil {
		return fmt.Errorf("prune favorite memberships: %w", err)
	}
	for _, id := range requestedIDs {
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO video_favorite_folders (filename, username, folder_id, created_at)
			 VALUES (?,?,?,?)`,
			filename, username, id, now); err != nil {
			return fmt.Errorf("add favorite membership: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit favorite folders: %w", err)
	}
	return nil
}

// deleteFavoriteEverywhere removes the favorite row and every folder membership.
func deleteFavoriteEverywhere(filename, username string) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("remove favorite: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(
		`DELETE FROM video_favorite_folders WHERE filename = ? AND username = ?`,
		filename, username); err != nil {
		return fmt.Errorf("remove favorite memberships: %w", err)
	}
	if _, err := tx.Exec(
		`DELETE FROM video_favorites WHERE filename = ? AND username = ?`,
		filename, username); err != nil {
		return fmt.Errorf("remove favorite: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit favorite removal: %w", err)
	}
	return nil
}

// ensureFavoriteFolderOwned reports ErrFavoriteFolderNotFound unless folderID
// is a positive folder owned by username.
func ensureFavoriteFolderOwned(username string, folderID int64) error {
	if folderID <= 0 {
		return ErrFavoriteFolderNotFound
	}
	var id int64
	err := db.QueryRow(
		`SELECT id FROM favorite_folders WHERE id = ? AND username = ?`, folderID, username).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrFavoriteFolderNotFound
	}
	if err != nil {
		return fmt.Errorf("validate favorite folder: %w", err)
	}
	return nil
}

// validateFavoriteFoldersTx checks every requested folder id (non-empty,
// positive, owned by username) and fills requested with the deduplicated ids.
func validateFavoriteFoldersTx(tx *sql.Tx, username string, folderIDs []int64, requested map[int64]bool) error {
	if len(folderIDs) == 0 {
		return ErrFavoriteFolderNotFound
	}
	ownedRows, err := tx.Query(`SELECT id FROM favorite_folders WHERE username = ?`, username)
	if err != nil {
		return fmt.Errorf("validate favorite folders: %w", err)
	}
	owned := map[int64]bool{}
	for ownedRows.Next() {
		var id int64
		if err := ownedRows.Scan(&id); err != nil {
			ownedRows.Close()
			return fmt.Errorf("validate favorite folders: %w", err)
		}
		owned[id] = true
	}
	if err := ownedRows.Err(); err != nil {
		ownedRows.Close()
		return fmt.Errorf("validate favorite folders: %w", err)
	}
	ownedRows.Close()
	for _, id := range folderIDs {
		if id <= 0 || !owned[id] {
			return ErrFavoriteFolderNotFound
		}
		requested[id] = true
	}
	return nil
}

// favoriteFoldersTx loads the user's folders in display order.
func favoriteFoldersTx(tx *sql.Tx, username string) ([]FavoriteFolder, error) {
	rows, err := tx.Query(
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

func sortedInt64Keys(values map[int64]bool) []int64 {
	keys := make([]int64, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

// syncPrimaryFavoriteFoldersTx re-syncs every favorite's legacy folder_id to
// its deterministic primary membership: the first folder (default first, then
// saved order, then id) that still contains the favorite.
func syncPrimaryFavoriteFoldersTx(tx *sql.Tx, username string) error {
	if _, err := tx.Exec(
		`UPDATE video_favorites SET folder_id = COALESCE((
		   SELECT f.id FROM video_favorite_folders m
		   JOIN favorite_folders f ON f.id = m.folder_id AND f.username = m.username
		   WHERE m.filename = video_favorites.filename AND m.username = video_favorites.username
		   ORDER BY f.is_default DESC, f.sort_order ASC, f.id ASC LIMIT 1), 0)
		 WHERE username = ?`, username); err != nil {
		return fmt.Errorf("sync primary favorite folders: %w", err)
	}
	return nil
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

// FavoriteFolderIDsFor returns every valid folder containing the user's
// favorite, sorted by folder display order (default first, then saved folder
// order and id). It returns an empty, non-nil slice when the video is not
// favorited. Legacy rows are backfilled lazily before reading.
func FavoriteFolderIDsFor(filename, username string) ([]int64, error) {
	result := []int64{}
	if filename == "" {
		return result, nil
	}
	username = strings.TrimSpace(username)
	if username == "" {
		return result, nil
	}
	if _, err := EnsureDefaultFolder(username); err != nil {
		return nil, err
	}
	var favorited int
	err := db.QueryRow(
		`SELECT 1 FROM video_favorites WHERE filename = ? AND username = ?`,
		filename, username).Scan(&favorited)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return nil, fmt.Errorf("favorite folder memberships: %w", err)
	}
	rows, err := db.Query(
		`SELECT m.folder_id FROM video_favorite_folders m
		 JOIN favorite_folders f ON f.id = m.folder_id AND f.username = m.username
		 WHERE m.filename = ? AND m.username = ?
		 ORDER BY f.is_default DESC, f.sort_order ASC, f.id ASC`, filename, username)
	if err != nil {
		return nil, fmt.Errorf("favorite folder memberships: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var folderID int64
		if err := rows.Scan(&folderID); err != nil {
			return nil, fmt.Errorf("scan favorite membership: %w", err)
		}
		result = append(result, folderID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("favorite folder memberships: %w", err)
	}
	return result, nil
}

// FavoriteFolderIDFor returns the primary folder containing the user's
// favorite (the first folder in display order), or 0 when the video is not
// favorited. It preserves the legacy single-folder API on top of the
// multi-folder memberships.
func FavoriteFolderIDFor(filename, username string) (int64, error) {
	folderIDs, err := FavoriteFolderIDsFor(filename, username)
	if err != nil {
		return 0, err
	}
	if len(folderIDs) == 0 {
		return 0, nil
	}
	return folderIDs[0], nil
}

// ListFavoriteFolderAssignments maps every favorite filename of the user to
// all of its folder ids, sorted by folder display order. The map is non-nil
// and legacy rows are backfilled lazily.
func ListFavoriteFolderAssignments(username string) (map[string][]int64, error) {
	result := map[string][]int64{}
	username = strings.TrimSpace(username)
	if username == "" {
		return result, nil
	}
	if _, err := EnsureDefaultFolder(username); err != nil {
		return nil, err
	}
	favRows, err := db.Query(
		`SELECT filename FROM video_favorites WHERE username = ? ORDER BY created_at DESC, rowid DESC`, username)
	if err != nil {
		return nil, fmt.Errorf("list favorite memberships: %w", err)
	}
	filenames := []string{}
	for favRows.Next() {
		var filename string
		if err := favRows.Scan(&filename); err != nil {
			favRows.Close()
			return nil, fmt.Errorf("scan favorite membership: %w", err)
		}
		filenames = append(filenames, filename)
	}
	if err := favRows.Err(); err != nil {
		favRows.Close()
		return nil, fmt.Errorf("list favorite memberships: %w", err)
	}
	favRows.Close()
	if len(filenames) == 0 {
		return result, nil
	}
	for _, filename := range filenames {
		result[filename] = []int64{}
	}
	memberRows, err := db.Query(
		`SELECT m.filename, m.folder_id FROM video_favorite_folders m
		 JOIN favorite_folders f ON f.id = m.folder_id AND f.username = m.username
		 WHERE m.username = ?
		 ORDER BY f.is_default DESC, f.sort_order ASC, f.id ASC`, username)
	if err != nil {
		return nil, fmt.Errorf("list favorite memberships: %w", err)
	}
	for memberRows.Next() {
		var filename string
		var folderID int64
		if err := memberRows.Scan(&filename, &folderID); err != nil {
			memberRows.Close()
			return nil, fmt.Errorf("scan favorite membership: %w", err)
		}
		if _, ok := result[filename]; ok {
			result[filename] = append(result[filename], folderID)
		}
	}
	if err := memberRows.Err(); err != nil {
		memberRows.Close()
		return nil, fmt.Errorf("list favorite memberships: %w", err)
	}
	memberRows.Close()
	// Defensive fallback: the backfill above guarantees at least one
	// membership, but a favorite left without any mapping should still behave
	// like a default-folder favorite.
	fallbackID := int64(0)
	if err := db.QueryRow(
		`SELECT id FROM favorite_folders WHERE username = ? ORDER BY is_default DESC, sort_order ASC, id ASC LIMIT 1`,
		username).Scan(&fallbackID); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("load default folder for memberships: %w", err)
	}
	for filename, ids := range result {
		if len(ids) == 0 && fallbackID > 0 {
			result[filename] = []int64{fallbackID}
		}
	}
	return result, nil
}

// ListFavoriteAssignments maps the user's favorite filenames to their primary
// folder id, preserving the legacy single-folder API. Legacy rows are
// backfilled lazily.
func ListFavoriteAssignments(username string) (map[string]int64, error) {
	result := map[string]int64{}
	memberships, err := ListFavoriteFolderAssignments(username)
	if err != nil {
		return nil, err
	}
	for filename, folderIDs := range memberships {
		if len(folderIDs) > 0 {
			result[filename] = folderIDs[0]
		}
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

// DeleteFavoritesFor removes every favorite row and folder membership that
// references a deleted video. Callers should pair this with DeleteUpload.
func DeleteFavoritesFor(filename string) {
	tx, err := db.Begin()
	if err != nil {
		_, _ = db.Exec(`DELETE FROM video_favorite_folders WHERE filename = ?`, filename)
		_, _ = db.Exec(`DELETE FROM video_favorites WHERE filename = ?`, filename)
		return
	}
	defer func() { _ = tx.Rollback() }()
	_, _ = tx.Exec(`DELETE FROM video_favorite_folders WHERE filename = ?`, filename)
	_, _ = tx.Exec(`DELETE FROM video_favorites WHERE filename = ?`, filename)
	_ = tx.Commit()
}
