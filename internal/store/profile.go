package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// ProfileStats aggregates the numbers shown in the account center.
type ProfileStats struct {
	Videos          int
	Ready           int
	Processing      int
	Failed          int
	Comments        int
	Danmaku         int
	DurationSeconds float64
}

// ProfileStatsFor returns a user's upload, comment and danmaku totals.
func ProfileStatsFor(username string) (ProfileStats, error) {
	var s ProfileStats
	err := db.QueryRow(
		`SELECT COUNT(*),
		        COALESCE(SUM(COALESCE(duration, 0)), 0),
		        COALESCE(SUM(CASE WHEN COALESCE(status, 'ready') = 'ready' THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN status = 'processing' THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END), 0)
		 FROM uploads WHERE username = ?`, username).
		Scan(&s.Videos, &s.DurationSeconds, &s.Ready, &s.Processing, &s.Failed)
	if err != nil {
		return s, fmt.Errorf("upload stats: %w", err)
	}
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM comments c JOIN uploads u ON u.filename = c.filename WHERE c.username = ?`,
		username).Scan(&s.Comments); err != nil {
		return s, fmt.Errorf("comment stats: %w", err)
	}
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM danmaku d JOIN uploads u ON u.filename = d.filename WHERE d.username = ?`,
		username).Scan(&s.Danmaku); err != nil {
		return s, fmt.Errorf("danmaku stats: %w", err)
	}
	return s, nil
}

// RecentUploadsByUser lists a user's newest uploads, limited to n.
func RecentUploadsByUser(username string, n int) ([]Upload, error) {
	if n <= 0 {
		return []Upload{}, nil
	}
	return queryUploads(
		`SELECT `+uploadCols+` FROM uploads WHERE username = ? ORDER BY id DESC LIMIT ?`,
		username, n)
}

// UpdateUserProfile changes the editable account fields. The username remains
// the immutable identity used by uploads, comments and danmaku.
func UpdateUserProfile(username, email, displayName, bio string) error {
	result, err := db.Exec(
		`UPDATE users SET email = ?, display_name = ?, bio = ? WHERE username = ?`,
		email, displayName, bio, username)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// UpdatePasswordHash replaces the stored password hash for a user.
func UpdatePasswordHash(username, passwordHash string) error {
	result, err := db.Exec(`UPDATE users SET password_hash = ? WHERE username = ?`, passwordHash, username)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// IsNoRows reports whether err means that no user row matched an update.
func IsNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }
