// MikuFans (WebVid2Text) - modular Go rewrite of the Flask app.
//
// Entry point: loads config, opens the SQLite store and starts the HTTP server.
// Module map (see README for details):
//
//	internal/config      environment + paths
//	internal/store       SQLite data layer (+ legacy migration)
//	internal/ai          DeepSeek client (summary / translation / Q&A)
//	internal/media       ffmpeg wrappers
//	internal/transcribe  cloud API or local faster-whisper subprocess
//	internal/pipeline    background job orchestration with live progress
//	internal/i18n        English / 简体中文 dictionaries
//	internal/web         HTTP routes, pages and JSON APIs
package main

import (
	"log"
	"net/http"
	"os"

	"summavox/internal/config"
	"summavox/internal/store"
	"summavox/internal/web"
)

func main() {
	config.Load()
	store.BackupDatabase(config.DBPath) // snapshot before opening (safety net)
	if err := store.Init(config.DBPath); err != nil {
		log.Fatalf("database init failed: %v", err)
	}
	if migrated, failed := web.MigrateLegacyCommentImages(); migrated > 0 || failed > 0 {
		log.Printf("comment image migration: %d converted, %d failed", migrated, failed)
	}
	addr := "127.0.0.1:5000"
	if port := os.Getenv("PORT"); port != "" {
		addr = "127.0.0.1:" + port
	}
	log.Printf("MikuFans is running on http://%s", addr)
	if err := http.ListenAndServe(addr, web.New()); err != nil {
		log.Fatal(err)
	}
}
