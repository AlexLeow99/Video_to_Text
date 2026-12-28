// Package transcribe converts an audio file into a WebVTT subtitle.
//
// Two backends:
//   - cloud: any OpenAI-compatible /audio/transcriptions endpoint
//     (TRANSCRIBE_API_KEY + TRANSCRIBE_BASE_URL + TRANSCRIBE_MODEL)
//   - local: converter/transcribe.py (faster-whisper) run as a subprocess
//     with live "PROGRESS n" lines on stdout
package transcribe

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"summavox/internal/config"
)

var cloudClient = &http.Client{Timeout: 15 * time.Minute}

// CloudConfigured reports whether the cloud transcription backend is active.
func CloudConfigured() bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("TRANSCRIBE_PROVIDER")), "local") {
		return false
	}
	return strings.TrimSpace(os.Getenv("TRANSCRIBE_API_KEY")) != ""
}

// Generate transcribes wavPath into outputVTT. progress receives 0..100.
// Uses the cloud API when configured, otherwise the local python helper.
func Generate(wavPath, outputVTT, model, languageCode string, progress func(int)) error {
	if CloudConfigured() {
		if err := transcribeCloud(wavPath, outputVTT, languageCode); err != nil {
			return err
		}
		if progress != nil {
			progress(100)
		}
		if !fileExists(outputVTT) {
			return errors.New("cloud transcription produced no subtitle file")
		}
		return nil
	}
	return transcribeLocal(wavPath, outputVTT, model, languageCode, progress)
}

// transcribeLocal runs converter/transcribe.py and streams its progress.
func transcribeLocal(wavPath, outputVTT, model, languageCode string, progress func(int)) error {
	script := filepath.Join(config.BaseDir, "converter", "transcribe.py")
	if languageCode == "" {
		languageCode = "auto"
	}
	cmd := exec.Command("python", script, wavPath,
		"--model", model, "--language", languageCode,
		"--output_dir", filepath.Dir(outputVTT))
	cmd.Dir = config.BaseDir
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout // merge streams like the python version did
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("could not start the transcription helper: %w", err)
	}
	var tail []string
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "PROGRESS ") {
			var pct int
			if _, err := fmt.Sscanf(line, "PROGRESS %d", &pct); err == nil && progress != nil {
				if pct < 0 {
					pct = 0
				}
				if pct > 100 {
					pct = 100
				}
				progress(pct)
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
		return fmt.Errorf("transcription failed: %s", detail)
	}
	if !fileExists(outputVTT) {
		return errors.New("transcription failed: no subtitle file was produced")
	}
	return nil
}

// ------------------------------------------------------------------ cloud

type cloudAttempt struct {
	format   string
	language string
}

// transcribeCloud posts the wav to the OpenAI-compatible transcription API,
// trying vtt -> srt -> json response formats (and with/without language).
func transcribeCloud(wavPath, outputVTT, languageCode string) error {
	apiKey := strings.TrimSpace(os.Getenv("TRANSCRIBE_API_KEY"))
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("TRANSCRIBE_BASE_URL")), "/")
	model := strings.TrimSpace(os.Getenv("TRANSCRIBE_MODEL"))
	if apiKey == "" || baseURL == "" || model == "" {
		return errors.New("cloud transcription needs TRANSCRIBE_API_KEY, TRANSCRIBE_BASE_URL and TRANSCRIBE_MODEL (see .env.example)")
	}
	url := baseURL + "/audio/transcriptions"

	var attempts []cloudAttempt
	for _, format := range []string{"vtt", "srt", "json"} {
		if languageCode != "" {
			attempts = append(attempts, cloudAttempt{format, languageCode})
		}
		attempts = append(attempts, cloudAttempt{format, ""})
	}
	lastError := ""
	for _, attempt := range attempts {
		status, body, err := postTranscription(url, apiKey, model, wavPath, attempt)
		if err != nil {
			return err
		}
		if status == 200 {
			return writeCloudOutput(outputVTT, attempt.format, body)
		}
		lastError = fmt.Sprintf("%d %.200s", status, body)
		if status != 400 && status != 404 && status != 422 {
			break // auth/server errors: other formats will not help
		}
	}
	return fmt.Errorf("cloud transcription failed: %s", lastError)
}

func postTranscription(url, apiKey, model, wavPath string, attempt cloudAttempt) (int, string, error) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	part, err := writer.CreateFormFile("file", filepath.Base(wavPath))
	if err != nil {
		return 0, "", err
	}
	audio, err := os.Open(wavPath)
	if err != nil {
		return 0, "", err
	}
	defer audio.Close()
	if _, err := io.Copy(part, audio); err != nil {
		return 0, "", err
	}
	_ = writer.WriteField("model", model)
	_ = writer.WriteField("response_format", attempt.format)
	if attempt.language != "" {
		_ = writer.WriteField("language", attempt.language)
	}
	_ = writer.Close()

	request, err := http.NewRequest(http.MethodPost, url, &buffer)
	if err != nil {
		return 0, "", err
	}
	request.Header.Set("Authorization", "Bearer "+apiKey)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response, err := cloudClient.Do(request)
	if err != nil {
		return 0, "", fmt.Errorf("could not reach the transcription API: %w", err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(raw), nil
}

func writeCloudOutput(outputVTT, format, body string) error {
	var content string
	switch format {
	case "vtt":
		content = body
		if !strings.Contains(strings.ToUpper(content[:min(20, len(content))]), "WEBVTT") {
			content = "WEBVTT\n\n" + strings.TrimSpace(content) + "\n"
		}
	case "srt":
		content = srtToVTT(body)
	default: // json without timestamps
		var decoded struct {
			Text string `json:"text"`
		}
		text := strings.TrimSpace(body)
		if json.Unmarshal([]byte(body), &decoded) == nil && decoded.Text != "" {
			text = strings.TrimSpace(decoded.Text)
		}
		content = "WEBVTT\n\n00:00:00.000 --> 99:59:59.000\n" + text + "\n"
	}
	return os.WriteFile(outputVTT, []byte(content), 0o644)
}

func srtToVTT(srt string) string {
	lines := []string{"WEBVTT", ""}
	for _, line := range strings.Split(strings.TrimSpace(srt), "\n") {
		if strings.Contains(line, "-->") {
			line = strings.ReplaceAll(line, ",", ".")
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n") + "\n"
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
