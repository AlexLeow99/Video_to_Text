package store

import (
	"database/sql"
	"fmt"
)

// SetFavorite adds or removes a video from a user's favorites. Adding twice is
// idempotent and keeps the original favorite timestamp (and list position).
func SetFavorite(filename, username string, favorited bool) error {
	if filename == "" || username == "" {
		return fmt.Errorf("favorite requires a filename and username")
	}
	if !favorited {
		_, err := db.Exec(
			`DELETE FROM video_favorites WHERE filename = ? AND username = ?`,
			filename, username)
		return err
	}
	_, err := db.Exec(
		`INSERT INTO video_favorites (filename, username, created_at) VALUES (?,?,?)
		 ON CONFLICT(filename, username) DO NOTHING`,
		filename, username, Now())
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

// DeleteFavoritesFor removes every favorite row that references a deleted
// video. Callers should pair this with DeleteUpload.
func DeleteFavoritesFor(filename string) {
	_, _ = db.Exec(`DELETE FROM video_favorites WHERE filename = ?`, filename)
}
