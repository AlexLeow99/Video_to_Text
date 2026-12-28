package store

import (
	"database/sql"
	"fmt"
)

// ReactionSummary is the public rating plus the logged-in viewer's selection.
type ReactionSummary struct {
	Likes        int `json:"likes"`
	Dislikes     int `json:"dislikes"`
	UserReaction int `json:"user_reaction"` // 1 = like, -1 = dislike, 0 = none
}

// ReactionSummaryFor aggregates reactions for a video. username may be empty
// for a visitor, in which case UserReaction is always zero.
func ReactionSummaryFor(filename, username string) (ReactionSummary, error) {
	var s ReactionSummary
	if err := db.QueryRow(
		`SELECT COALESCE(SUM(CASE WHEN value = 1 THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN value = -1 THEN 1 ELSE 0 END), 0)
		 FROM video_reactions WHERE filename = ?`, filename).
		Scan(&s.Likes, &s.Dislikes); err != nil {
		return s, fmt.Errorf("reaction summary: %w", err)
	}
	if username != "" {
		var value int
		err := db.QueryRow(
			`SELECT value FROM video_reactions WHERE filename = ? AND username = ?`,
			filename, username).Scan(&value)
		if err != nil && err != sql.ErrNoRows {
			return s, fmt.Errorf("user reaction: %w", err)
		}
		if err == nil {
			s.UserReaction = value
		}
	}
	return s, nil
}

// SetReaction sets one viewer's reaction to like (1), dislike (-1) or none (0).
// A viewer can hold at most one reaction per video.
func SetReaction(filename, username string, value int) error {
	if value != 1 && value != -1 && value != 0 {
		return fmt.Errorf("invalid reaction value %d", value)
	}
	if value == 0 {
		_, err := db.Exec(`DELETE FROM video_reactions WHERE filename = ? AND username = ?`, filename, username)
		return err
	}
	_, err := db.Exec(
		`INSERT INTO video_reactions (filename, username, value, created_at) VALUES (?,?,?,?)
		 ON CONFLICT(filename, username) DO UPDATE SET value = excluded.value, created_at = excluded.created_at`,
		filename, username, value, Now())
	return err
}

// DeleteReactionsFor removes all rating rows belonging to a deleted video.
func DeleteReactionsFor(filename string) {
	_, _ = db.Exec(`DELETE FROM video_reactions WHERE filename = ?`, filename)
}

// SetPublished updates whether a video is publicly listed.
func SetPublished(filename string, published bool) error {
	value := 0
	if published {
		value = 1
	}
	result, err := db.Exec(`UPDATE uploads SET published = ? WHERE filename = ?`, value, filename)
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

// IncrementViews atomically adds one view and returns the new total.
func IncrementViews(filename string) (int, error) {
	result, err := db.Exec(`UPDATE uploads SET views = COALESCE(views, 0) + 1 WHERE filename = ?`, filename)
	if err != nil {
		return 0, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if affected == 0 {
		return 0, sql.ErrNoRows
	}
	var views int
	if err := db.QueryRow(`SELECT COALESCE(views, 0) FROM uploads WHERE filename = ?`, filename).Scan(&views); err != nil {
		return 0, err
	}
	return views, nil
}
