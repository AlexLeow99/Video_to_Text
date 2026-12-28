// Package media wraps the ffmpeg / ffprobe command line tools.
package media

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// ErrFFmpegMissing is returned when ffmpeg/ffprobe are not on PATH.
var ErrFFmpegMissing = errors.New("ffmpeg/ffprobe not found. Install ffmpeg and make sure it is on PATH")

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		lines := strings.Split(strings.TrimSpace(string(output)), "\n")
		detail := "unknown error"
		if len(lines) > 0 && lines[len(lines)-1] != "" {
			detail = lines[len(lines)-1]
		}
		return fmt.Errorf("%s failed: %s", name, detail)
	}
	return nil
}

// ConvertToMP4 transcodes almost any video into a browser friendly H.264/AAC mp4.
func ConvertToMP4(input, output string) error {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return ErrFFmpegMissing
	}
	return run("ffmpeg", "-y", "-i", input,
		"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "160k", "-movflags", "+faststart", output)
}

// ConvertToWAV extracts a 16 kHz mono wav - the ideal input for speech recognition.
func ConvertToWAV(input, output string) error {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return ErrFFmpegMissing
	}
	return run("ffmpeg", "-y", "-i", input, "-vn", "-ac", "1", "-ar", "16000", output)
}

// ExtractThumbnail grabs a poster frame as PNG (retries from 0s on failure).
func ExtractThumbnail(video, outputPNG string) error {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return ErrFFmpegMissing
	}
	var lastErr error
	for _, seek := range []string{"1.0", "0.0"} {
		err := run("ffmpeg", "-y", "-ss", seek, "-i", video,
			"-frames:v", "1", "-vf", "scale=640:-2", outputPNG)
		if err == nil {
			return nil
		}
		lastErr = err
	}
	return lastErr
}

// GetDuration returns the container duration in seconds (0 when unknown).
func GetDuration(video string) float64 {
	output, err := exec.Command("ffprobe", "-v", "error",
		"-show_entries", "format=duration", "-of", "json", video).Output()
	if err != nil {
		return 0
	}
	var body struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if json.Unmarshal(output, &body) != nil {
		return 0
	}
	seconds, _ := strconv.ParseFloat(body.Format.Duration, 64)
	return seconds
}
