// Package pipeline runs the background video processing job:
// (YouTube download) -> ffmpeg convert -> renditions -> thumbnail, then -
// only when the user opted in - wav -> transcribe -> DeepSeek summary/tags.
// Progress/stage/status are stored via the store package and polled by the
// player page.
package pipeline

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"summavox/internal/ai"
	"summavox/internal/config"
	"summavox/internal/media"
	"summavox/internal/store"
	"summavox/internal/transcribe"
)

// Params describe a job to run.
type Params struct {
	Filename      string
	RawPath       string // already-saved upload (empty for YouTube jobs)
	Title         string
	VideoLanguage string
	Model         string
	SummaryLang   string
	Source        string // "upload" or "youtube"
	SourceURL     string
	// AutoProcess is the explicit upload-time opt-in. When false the job only
	// prepares the video: no audio extraction, transcription or AI calls run.
	AutoProcess bool
	// AISummary and AITags select which AI artifacts the automatic pass fills
	// (both require AutoProcess and are skipped without a timed transcript).
	AISummary bool
	AITags    bool
}

// Start launches the job on a background goroutine.
func Start(p Params) { go run(p) }

func run(p Params) {
	rawPath := p.RawPath
	defer func() {
		if r := recover(); r != nil {
			store.FailUpload(p.Filename, fmt.Sprint("panic: ", r))
			removeIfExists(rawPath)
		}
	}()

	if p.Source == "youtube" && p.SourceURL != "" {
		store.SetJob(p.Filename, 2, "downloading")
		path, err := DownloadYouTube(p.Filename, p.SourceURL)
		if err != nil {
			store.FailUpload(p.Filename, err.Error())
			return
		}
		rawPath = path
	}

	mp4Path := filepath.Join(config.VideosDir, p.Filename+".mp4")
	store.SetJob(p.Filename, 14, "converting")
	if err := media.ConvertToMP4(rawPath, mp4Path); err != nil {
		store.FailUpload(p.Filename, err.Error())
		removeIfExists(rawPath)
		return
	}
	if rawAbs, err := filepath.Abs(rawPath); err == nil {
		if mp4Abs, err := filepath.Abs(mp4Path); err == nil && rawAbs != mp4Abs {
			removeIfExists(rawPath)
		}
	}

	// Build lower-resolution renditions in the background. A rendition failure
	// must not lose an otherwise usable upload; the original stays playable and
	// the page simply shows no quality choices.
	store.SetJob(p.Filename, 20, "renditions")
	var renditionPaths []string
	if _, height, err := media.ProbeVideoSize(mp4Path); err != nil {
		log.Printf("probe video size %s: %v", p.Filename, err)
	} else if heights := media.PlanRenditionHeights(height); len(heights) > 0 {
		outputs, err := media.GenerateRenditions(mp4Path, heights)
		if err != nil {
			log.Printf("generate renditions %s: %v", p.Filename, err)
		} else {
			renditionPaths = outputs
		}
	}

	store.SetJob(p.Filename, 23, "thumb")
	_ = media.ExtractThumbnail(mp4Path, filepath.Join(config.ImagesDir, p.Filename+".png"))
	duration := media.GetDuration(mp4Path)

	wavPath := filepath.Join(config.AudiosDir, p.Filename+".wav")
	vttPath := filepath.Join(config.SubtitlesDir, p.Filename+".vtt")
	summary, aiError := "", ""
	tagList := []string{}

	// Subtitles and AI are optional, explicit opt-in work. Failures here never
	// fail the upload: the video still becomes ready and the error is stored so
	// the edit page can show it and the owner can retry manually.
	if p.AutoProcess {
		store.SetJob(p.Filename, 24, "audio")
		subtitle, err := GenerateSubtitles(p.Filename, p.Model, p.VideoLanguage, func(pct int) {
			store.SetJob(p.Filename, 28+pct*46/100, "transcribing")
		})
		if err != nil {
			log.Printf("generate subtitles %s: %v", p.Filename, err)
			aiError = err.Error()
		} else if ai.HasTranscript(subtitle) && (p.AISummary || p.AITags) {
			store.SetJob(p.Filename, 78, "summarizing")
			var aiErrors []string
			if p.AISummary {
				if s, err := ai.Summarize(subtitle, p.Title, p.SummaryLang); err == nil {
					summary = s
				} else {
					log.Printf("summarize %s: %v", p.Filename, err)
					aiErrors = append(aiErrors, err.Error())
				}
			}
			if p.AITags {
				if generated, err := ai.GenerateTags(subtitle, p.Title, p.SummaryLang); err == nil {
					tagList = generated
				} else {
					log.Printf("generate tags %s: %v", p.Filename, err)
					aiErrors = append(aiErrors, err.Error())
				}
			}
			if len(aiErrors) > 0 {
				aiError = strings.Join(aiErrors, "; ")
			}
		}
	}

	store.SetJob(p.Filename, 96, "finishing")
	store.FinishUpload(p.Filename, p.Title, duration, summary, aiError)
	store.UpdateTags(p.Filename, tagList)

	// the record may have been deleted while the job was running
	if !store.FilenameExists(p.Filename) {
		cleanup := []string{mp4Path,
			filepath.Join(config.ImagesDir, p.Filename+".png"),
			wavPath, vttPath}
		cleanup = append(cleanup, renditionPaths...)
		for _, path := range cleanup {
			removeIfExists(path)
		}
	}
}

// GenerateSubtitles extracts the audio of an already processed upload and
// transcribes it into the video's base WebVTT file. It is shared by the
// automatic upload pipeline and the manual "AI generate subtitles" action.
// progress receives 0..100 while transcribing; callers may pass nil.
func GenerateSubtitles(filename, model, language string, progress func(int)) (string, error) {
	if model == "" {
		model = "small"
	}
	mp4Path := filepath.Join(config.VideosDir, filename+".mp4")
	wavPath := filepath.Join(config.AudiosDir, filename+".wav")
	if err := media.ConvertToWAV(mp4Path, wavPath); err != nil {
		return "", err
	}
	vttPath := filepath.Join(config.SubtitlesDir, filename+".vtt")
	langCode := config.LanguageCode(language)
	if err := transcribe.Generate(wavPath, vttPath, model, langCode, progress); err != nil {
		return "", err
	}
	return readFile(vttPath), nil
}

// LookupYouTubeMeta fetches the video id and title without downloading.
func LookupYouTubeMeta(url string) (string, string, error) {
	output, err := exec.Command("python", "-m", "yt_dlp", "-J",
		"--no-warnings", "--no-playlist", url).Output()
	if err != nil {
		return "", "", fmt.Errorf("YouTube lookup failed: %v", err)
	}
	var meta struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal(output, &meta); err != nil {
		return "", "", fmt.Errorf("YouTube lookup failed: %v", err)
	}
	return meta.ID, meta.Title, nil
}

// DownloadYouTube downloads a video to <filename>_raw.mp4, reporting 2-12%.
func DownloadYouTube(filename, url string) (string, error) {
	pattern := filepath.Join(config.VideosDir, filename+"_raw.%(ext)s")
	cmd := exec.Command("python", "-m", "yt_dlp",
		"-f", "bv*[ext=mp4]+ba[ext=m4a]/b[ext=mp4]/b",
		"-o", pattern, "--no-playlist", "--no-warnings", "--newline",
		"--progress-template", "download:PROGRESS %(progress._percent_str)s",
		"--remux-video", "mp4", url)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return "", err
	}
	last := -1
	var tail []string
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "PROGRESS ") {
			value := strings.TrimSuffix(strings.TrimPrefix(line, "PROGRESS "), "%")
			if percent, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
				pct := 2 + int(percent*10/100)
				if pct > 12 {
					pct = 12
				}
				if pct != last {
					last = pct
					store.SetJob(filename, pct, "downloading")
				}
			}
			continue
		}
		if line != "" {
			tail = append(tail, line)
			if len(tail) > 10 {
				tail = tail[len(tail)-10:]
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		detail := "unknown error"
		if len(tail) > 0 {
			detail = tail[len(tail)-1]
		}
		return "", fmt.Errorf("YouTube download failed: %s", detail)
	}
	matches, _ := filepath.Glob(filepath.Join(config.VideosDir, filename+"_raw.*"))
	if len(matches) == 0 {
		return "", fmt.Errorf("YouTube download failed: downloaded file not found")
	}
	return matches[0], nil
}

func readFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

func removeIfExists(path string) {
	if path == "" {
		return
	}
	if _, err := os.Stat(path); err == nil {
		_ = os.Remove(path)
	}
}
