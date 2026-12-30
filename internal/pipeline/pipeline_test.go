package pipeline

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"summavox/internal/config"
	"summavox/internal/store"
)

// tinyFixture writes a two-second H.264/AAC mp4 used as an upload input. It
// must be longer than one second because the thumbnail grabber first seeks to
// 1.0s and treats ffmpeg's zero exit as success.
func tinyFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	path := filepath.Join(t.TempDir(), "fixture.mp4")
	cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=160x90:rate=10:duration=2",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-shortest", path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg fixture generation unavailable: %v (%s)", err, output)
	}
	return path
}

// usePipelineTestEnv isolates the pipeline's media folders and database.
func usePipelineTestEnv(t *testing.T) {
	t.Helper()
	old := struct{ base, videos, audios, subs, images string }{
		config.BaseDir, config.VideosDir, config.AudiosDir, config.SubtitlesDir, config.ImagesDir,
	}
	t.Cleanup(func() {
		config.BaseDir = old.base
		config.VideosDir = old.videos
		config.AudiosDir = old.audios
		config.SubtitlesDir = old.subs
		config.ImagesDir = old.images
	})
	root := t.TempDir()
	config.BaseDir = root
	config.VideosDir = filepath.Join(root, "videos")
	config.AudiosDir = filepath.Join(root, "audios")
	config.SubtitlesDir = filepath.Join(root, "subtitles")
	config.ImagesDir = filepath.Join(root, "images")
	for _, dir := range []string{config.VideosDir, config.AudiosDir, config.SubtitlesDir, config.ImagesDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Init(filepath.Join(root, "pipeline-test.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
}

func seedPipelineUpload(t *testing.T, autoFeatures bool) {
	t.Helper()
	if err := store.InsertUpload(&store.Upload{
		Filename: "prep", Title: "Prepare Only", Username: "owner", Date: store.Now(),
		Model: "small", Language: "English", SummaryLang: "English",
		Status: "processing", Progress: 0, Stage: "queued", Published: true,
		FeatureSubtitles: true, FeatureAISummary: autoFeatures,
		FeatureAITags: autoFeatures, FeatureAIAsk: autoFeatures,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRunWithoutAutoProcessPreparesVideoOnly(t *testing.T) {
	input := tinyFixture(t)
	usePipelineTestEnv(t)
	seedPipelineUpload(t, true) // features enabled, but automatic processing is not opted in

	run(Params{
		Filename: "prep", RawPath: input, Title: "Prepare Only",
		VideoLanguage: "English", Model: "small", SummaryLang: "English",
		Source: "upload", // AutoProcess/AISummary/AITags deliberately false
	})

	record, err := store.UploadByFilename("prep")
	if err != nil || record == nil {
		t.Fatalf("load upload: %v", err)
	}
	if record.Status != "ready" || record.Progress != 100 || record.Stage != "done" {
		t.Fatalf("job state = %s/%d/%s, want ready/100/done", record.Status, record.Progress, record.Stage)
	}
	if record.Error != "" || record.Summarize != "" || len(record.Tags) != 0 {
		t.Fatalf("no-auto job stored AI output: error=%q summary=%q tags=%v", record.Error, record.Summarize, record.Tags)
	}
	if record.Published {
		t.Fatal("processed uploads must finish unpublished for the owner to publish")
	}
	if _, err := os.Stat(filepath.Join(config.VideosDir, "prep.mp4")); err != nil {
		t.Fatalf("converted video missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(config.ImagesDir, "prep.png")); err != nil {
		t.Fatalf("thumbnail missing: %v", err)
	}
	for _, notWanted := range []string{
		filepath.Join(config.AudiosDir, "prep.wav"),
		filepath.Join(config.SubtitlesDir, "prep.vtt"),
	} {
		if _, err := os.Stat(notWanted); !os.IsNotExist(err) {
			t.Errorf("%s must not be created when AutoProcess is off (err=%v)", notWanted, err)
		}
	}
	// The job must not change the owner's feature switches.
	if !record.FeatureSubtitles || !record.FeatureAISummary || !record.FeatureAITags || !record.FeatureAIAsk {
		t.Fatalf("feature flags changed during the job: %+v", record)
	}
}

func TestRunAutoProcessSubtitleFailureStillFinishesReady(t *testing.T) {
	input := tinyFixture(t)
	usePipelineTestEnv(t)
	seedPipelineUpload(t, true)

	// Force the local transcription path and remove python from PATH so the
	// optional subtitle step fails deterministically without any real
	// transcription or network/AI call.
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	t.Setenv("TRANSCRIBE_PROVIDER", "local")
	t.Setenv("PATH", filepath.Dir(ffmpegPath))
	// config.BaseDir is a fresh temp dir with no converter/transcribe.py.

	run(Params{
		Filename: "prep", RawPath: input, Title: "Prepare Only",
		VideoLanguage: "English", Model: "small", SummaryLang: "English",
		Source: "upload", AutoProcess: true, AISummary: true, AITags: true,
	})

	record, err := store.UploadByFilename("prep")
	if err != nil || record == nil {
		t.Fatalf("load upload: %v", err)
	}
	if record.Status != "ready" || record.Progress != 100 || record.Stage != "done" {
		t.Fatalf("job state = %s/%d/%s, want ready/100/done even when subtitles fail",
			record.Status, record.Progress, record.Stage)
	}
	if record.Error == "" {
		t.Fatal("the optional subtitle failure must be stored on the ready row for the edit page warning")
	}
	if record.Summarize != "" || len(record.Tags) != 0 {
		t.Fatalf("AI ran without a transcript: summary=%q tags=%v", record.Summarize, record.Tags)
	}
	if _, err := os.Stat(filepath.Join(config.VideosDir, "prep.mp4")); err != nil {
		t.Fatalf("converted video missing after optional AI failure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(config.SubtitlesDir, "prep.vtt")); !os.IsNotExist(err) {
		t.Errorf("failed transcription must not leave a subtitle file (err=%v)", err)
	}
}
