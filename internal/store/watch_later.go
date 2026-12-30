package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// SetWatchLater adds or removes a video from the user's flat "watch later" list.
// Adding twice is idempotent and keeps the original timestamp/list position.
func SetWatchLater(filename, username string, saved bool) error {
	if filename == "" || username == "" {
		return fmt.Errorf("watch later requires a filename and username")
	}
	if !saved {
		_, err := db.Exec(
			`DELETE FROM video_watch_later WHERE filename = ? AND username = ?`,
			filename, username)
		return err
	}
	_, err := db.Exec(
		`INSERT INTO video_watch_later (filename, username, created_at) VALUES (?,?,?)
		 ON CONFLICT(filename, username) DO NOTHING`,
		filename, username, Now())
	return err
}

// IsWatchLater reports whether the user saved the video for later.
func IsWatchLater(filename, username string) (bool, error) {
	if filename == "" || username == "" {
		return false, nil
	}
	var one int
	err := db.QueryRow(
		`SELECT 1 FROM video_watch_later WHERE filename = ? AND username = ?`,
		filename, username).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("watch later state: %w", err)
	}
	return true, nil
}

// ListWatchLaterFilenames returns the user's saved filenames, newest first. It
// includes rows for videos that may no longer be visible so client-side
// toggles keep accurate state; render callers should use ListWatchLater.
func ListWatchLaterFilenames(username string) ([]string, error) {
	result := []string{}
	if username == "" {
		return result, nil
	}
	rows, err := db.Query(
		`SELECT filename FROM video_watch_later WHERE username = ?
		 ORDER BY created_at DESC, rowid DESC`, username)
	if err != nil {
		return nil, fmt.Errorf("list watch later: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var filename string
		if err := rows.Scan(&filename); err != nil {
			return nil, fmt.Errorf("scan watch later: %w", err)
		}
		result = append(result, filename)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list watch later: %w", err)
	}
	return result, nil
}

// ListWatchLater returns the user's visible saved videos, newest first. Draft,
// failed and other users' unpublished videos are excluded; an owner's own
// ready preview remains visible.
func ListWatchLater(username string) ([]Upload, error) {
	if username == "" {
		return []Upload{}, nil
	}
	return queryUploads(
		`SELECT `+uploadCols+` FROM uploads
		 WHERE filename IN (SELECT filename FROM video_watch_later WHERE username = ?)
		   AND COALESCE(status,'ready') = 'ready'
		   AND (COALESCE(published,1) = 1 OR username = ?)
		 ORDER BY
		   (SELECT w.created_at FROM video_watch_later w
		     WHERE w.filename = uploads.filename AND w.username = ?) DESC,
		   (SELECT w.rowid FROM video_watch_later w
		     WHERE w.filename = uploads.filename AND w.username = ?) DESC,
		   id DESC`,
		username, username, username, username)
}

// DeleteWatchLaterFor removes every watch-later row that references a deleted
// video. Callers should pair this with DeleteUpload.
func DeleteWatchLaterFor(filename string) {
	_, _ = db.Exec(`DELETE FROM video_watch_later WHERE filename = ?`, filename)
}
