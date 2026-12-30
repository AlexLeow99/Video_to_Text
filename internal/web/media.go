package web

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"summavox/internal/config"
	"summavox/internal/store"
)

var ytIDRe = regexp.MustCompile(`[^\w-]`)

// handleUpload shows the upload form (GET) or stores the video and starts
// the background pipeline (POST) - the redirect happens immediately.
func (s *server) handleUpload(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		renderPage(w, r, "upload", T(r, "upload.title"), data{
			"videoLanguages":   config.VideoLanguages,
			"modelList":        config.ModelList,
			"summaryLanguages": languagesList(),
		})
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		addFlash(w, r, "error", T(r, "flash.save_failed"))
		http.Redirect(w, r, "/upload", http.StatusSeeOther)
		return
	}
	file, header, err := r.FormFile("video")
	if err != nil {
		addFlash(w, r, "error", T(r, "flash.choose_file"))
		http.Redirect(w, r, "/upload", http.StatusSeeOther)
		return
	}
	defer file.Close()
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if !config.AllowedVideoExts[ext] {
		addFlash(w, r, "error", T(r, "flash.bad_format", "ext", ext))
		http.Redirect(w, r, "/upload", http.StatusSeeOther)
		return
	}
	stem := strings.TrimSuffix(filepath.Base(header.Filename), filepath.Ext(header.Filename))
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = stem
	}
	videoLanguage := r.FormValue("videoLanguage")
	if !config.ValidVideoLanguage(videoLanguage) {
		videoLanguage = "Auto-Detect"
	}
	model := r.FormValue("model")
	if !validModel(model) {
		model = "small"
	}
	summaryLang := r.FormValue("summaryLanguage")
	if summaryLang == "" {
		summaryLang = "English"
	}
	features, _ := readVideoFeatures(r)
	autoProcess := postFlag(r, "autoProcess")
	if autoProcess {
		features.Subtitles = true
		features.normalize()
	}

	filename := uniqueFilename(stem)
	rawPath := filepath.Join(config.VideosDir, filename+"_raw"+ext)
	dst, err := os.Create(rawPath)
	if err != nil {
		addFlash(w, r, "error", T(r, "flash.save_failed"))
		http.Redirect(w, r, "/upload", http.StatusSeeOther)
		return
	}
	if _, err := io.Copy(dst, file); err != nil {
		dst.Close()
		_ = os.Remove(rawPath)
		addFlash(w, r, "error", T(r, "flash.save_failed"))
		http.Redirect(w, r, "/upload", http.StatusSeeOther)
		return
	}
	dst.Close()

	record := &store.Upload{
		Filename: filename, Title: title, Username: user, Date: store.Now(),
		Model: model, Language: videoLanguage, SummaryLang: summaryLang,
		Source: "upload", Status: "processing", Progress: 0, Stage: "queued",
		Published:        false, // keep new uploads private until the owner publishes
		FeatureSubtitles: features.Subtitles, FeatureAISummary: features.AISummary,
		FeatureAITags: features.AITags, FeatureAIAsk: features.AIAsk,
	}
	if err := store.InsertUpload(record); err != nil {
		_ = os.Remove(rawPath)
		addFlash(w, r, "error", err.Error())
		http.Redirect(w, r, "/upload", http.StatusSeeOther)
		return
	}
	startPipeline(pipelineParams{
		Filename: filename, RawPath: rawPath, Title: title,
		VideoLanguage: videoLanguage, Model: model, SummaryLang: summaryLang,
		Source: "upload", AutoProcess: autoProcess,
		AISummary: features.AISummary, AITags: features.AITags,
	})
	http.Redirect(w, r, "/player/"+filename, http.StatusSeeOther)
}

// handleYouTube imports a video from a YouTube URL (background download).
func (s *server) handleYouTube(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		renderPage(w, r, "youtube", T(r, "youtube.title"), data{
			"videoLanguages":   config.VideoLanguages,
			"modelList":        config.ModelList,
			"summaryLanguages": languagesList(),
		})
		return
	}
	url := strings.TrimSpace(r.FormValue("url"))
	if url == "" {
		addFlash(w, r, "error", T(r, "flash.yt_need_url"))
		http.Redirect(w, r, "/youtube", http.StatusSeeOther)
		return
	}
	videoLanguage := r.FormValue("videoLanguage")
	if !config.ValidVideoLanguage(videoLanguage) {
		videoLanguage = "Auto-Detect"
	}
	model := r.FormValue("model")
	if !validModel(model) {
		model = "small"
	}
	summaryLang := r.FormValue("summaryLanguage")
	if summaryLang == "" {
		summaryLang = "English"
	}
	_ = r.ParseForm()
	features, _ := readVideoFeatures(r)
	autoProcess := postFlag(r, "autoProcess")
	if autoProcess {
		features.Subtitles = true
		features.normalize()
	}

	videoID, ytTitle, err := lookupYouTube(url)
	if err != nil {
		addFlash(w, r, "error", T(r, "flash.yt_lookup_failed", "error", err.Error()))
		http.Redirect(w, r, "/youtube", http.StatusSeeOther)
		return
	}
	videoID = ytIDRe.ReplaceAllString(videoID, "")
	if videoID == "" {
		videoID = randomHex(4)
	}
	filename := uniqueFilename("yt-" + videoID)
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = ytTitle
	}
	if title == "" {
		title = filename
	}
	record := &store.Upload{
		Filename: filename, Title: title, Username: user, Date: store.Now(),
		Model: model, Language: videoLanguage, SummaryLang: summaryLang,
		Source: "youtube", SourceURL: url, Status: "processing",
		Progress: 0, Stage: "queued", Published: false,
		FeatureSubtitles: features.Subtitles, FeatureAISummary: features.AISummary,
		FeatureAITags: features.AITags, FeatureAIAsk: features.AIAsk,
	}
	if err := store.InsertUpload(record); err != nil {
		addFlash(w, r, "error", err.Error())
		http.Redirect(w, r, "/youtube", http.StatusSeeOther)
		return
	}
	startPipeline(pipelineParams{
		Filename: filename, Title: title, VideoLanguage: videoLanguage,
		Model: model, SummaryLang: summaryLang, Source: "youtube", SourceURL: url,
		AutoProcess: autoProcess, AISummary: features.AISummary, AITags: features.AITags,
	})
	http.Redirect(w, r, "/player/"+filename, http.StatusSeeOther)
}

// handleDelete removes a video and everything attached to it.
func (s *server) handleDelete(w http.ResponseWriter, r *http.Request) {
	user, ok := requireLogin(w, r)
	if !ok {
		return
	}
	filename := r.FormValue("filename")
	if _, owned := ownedUpload(w, r, user, filename); !owned {
		return
	}
	store.DeleteUpload(filename)
	removeUploadFiles(filename)
	removeCommentImagePaths(store.DeleteCommentsFor(filename))
	store.DeleteDanmakuFor(filename)
	store.DeleteReactionsFor(filename)
	store.DeleteFavoritesFor(filename)
	store.DeleteWatchLaterFor(filename)
	addFlash(w, r, "message", T(r, "flash.video_deleted"))
	http.Redirect(w, r, "/manageVideo", http.StatusSeeOther)
}

func validModel(model string) bool {
	for _, m := range config.ModelList {
		if m == model {
			return true
		}
	}
	return false
}
