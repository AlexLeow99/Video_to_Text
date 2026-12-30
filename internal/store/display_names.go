package store

import "strings"

// displayNameMap returns username -> public display name for every account.
// A blank display name always falls back to the immutable username.
func displayNameMap() map[string]string {
	names := make(map[string]string)
	rows, err := db.Query(`SELECT username, COALESCE(display_name, '') FROM users`)
	if err != nil {
		return names
	}
	defer rows.Close()
	for rows.Next() {
		var username, displayName string
		if err := rows.Scan(&username, &displayName); err != nil {
			continue
		}
		names[username] = publicName(username, displayName)
	}
	return names
}

func publicName(username, displayName string) string {
	if name := strings.TrimSpace(displayName); name != "" {
		return name
	}
	return username
}

func displayNameFrom(names map[string]string, username string) string {
	if username == "" {
		return ""
	}
	if name := names[username]; name != "" {
		return name
	}
	return username
}

func fillUploadDisplayNames(list []Upload) {
	names := displayNameMap()
	for i := range list {
		if list[i].Username != "" {
			list[i].DisplayName = displayNameFrom(names, list[i].Username)
		}
	}
}

func fillCommentDisplayNames(list []Comment) {
	names := displayNameMap()
	var walk func([]Comment)
	walk = func(items []Comment) {
		for i := range items {
			if items[i].Username != "" {
				items[i].DisplayName = displayNameFrom(names, items[i].Username)
			}
			if items[i].ReplyTo != "" {
				items[i].ReplyToName = displayNameFrom(names, items[i].ReplyTo)
			}
			if len(items[i].Replies) > 0 {
				walk(items[i].Replies)
			}
		}
	}
	walk(list)
}

// DisplayNameForUsername resolves the public name for one author, falling
// back to the username when the account is missing or has no display name.
func DisplayNameForUsername(username string) string {
	if username == "" {
		return ""
	}
	var displayName string
	if err := db.QueryRow(`SELECT COALESCE(display_name, '') FROM users WHERE username = ?`, username).Scan(&displayName); err != nil {
		return username
	}
	return publicName(username, displayName)
}
