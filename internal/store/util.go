package store

import "time"

// Now returns the timestamp format used across the app ("2026-01-01 10:00").
func Now() string {
	return time.Now().Format("2006-01-02 15:04")
}

func nowStamp() string { return Now() }
