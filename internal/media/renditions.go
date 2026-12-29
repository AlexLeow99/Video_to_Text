package media

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var renditionNameRe = regexp.MustCompile(`_(\d+)p\.mp4$`)

// PlanRenditionHeights chooses at most two lower resolutions for a source
// video. The original stays available as the highest quality; these targets
// give viewers a meaningful lighter choice without transcoding the whole
// ladder for every upload.
func PlanRenditionHeights(height int) []int {
	switch {
	case height >= 1440:
		return []int{1080, 720}
	case height >= 1080:
		return []int{720, 480}
	case height > 720:
		return []int{720, 480}
	case height > 540:
		return []int{480}
	case height > 360:
		return []int{360}
	default:
		return nil
	}
}

// ProbeVideoSize returns the first video stream's display dimensions.
func ProbeVideoSize(video string) (int, int, error) {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		return 0, 0, ErrFFmpegMissing
	}
	output, err := exec.Command("ffprobe", "-v", "error",
		"-select_streams", "v:0", "-show_entries", "stream=width,height",
		"-of", "json", video).Output()
	if err != nil {
		return 0, 0, fmt.Errorf("ffprobe video size failed: %w", err)
	}
	var body struct {
		Streams []struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(output, &body); err != nil || len(body.Streams) == 0 {
		return 0, 0, fmt.Errorf("ffprobe video size: no video stream")
	}
	width, height := body.Streams[0].Width, body.Streams[0].Height
	if width < 1 || height < 1 {
		return 0, 0, fmt.Errorf("ffprobe video size: invalid dimensions %dx%d", width, height)
	}
	return width, height, nil
}

// renditionDir keeps generated files away from originals so a video named
// "foo_1080p" can never collide with a rendition of "foo".
func renditionDir(input string) string {
	return filepath.Join(filepath.Dir(input), "renditions")
}

// RenditionPath is the file that holds the lower-resolution variant with the
// given vertical resolution (for example "renditions/<name>_1080p.mp4").
func RenditionPath(input string, height int) string {
	base := strings.TrimSuffix(filepath.Base(input), filepath.Ext(input))
	return filepath.Join(renditionDir(input), base+"_"+strconv.Itoa(height)+"p.mp4")
}

// RenditionFiles lists existing variant files for a source video, sorted by
// resolution. Only files in the dedicated renditions folder following the
// generated "<name>_<height>p.mp4" naming pattern are returned, so unrelated
// uploads can never be mistaken for renditions.
func RenditionFiles(input string) []string {
	dir := renditionDir(input)
	base := strings.TrimSuffix(filepath.Base(input), filepath.Ext(input))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	type item struct {
		height int
		path   string
	}
	var found []item
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), base+"_") {
			continue
		}
		match := renditionNameRe.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		height, err := strconv.Atoi(match[1])
		if err != nil || height < 1 {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := entry.Info()
		if err != nil || info.IsDir() || info.Size() == 0 {
			continue
		}
		found = append(found, item{height: height, path: path})
	}
	sort.Slice(found, func(i, j int) bool { return found[i].height > found[j].height })
	paths := make([]string, 0, len(found))
	for _, f := range found {
		paths = append(paths, f.path)
	}
	return paths
}

// RenditionHeights returns the heights of existing variant files, highest first.
func RenditionHeights(input string) []int {
	files := RenditionFiles(input)
	heights := make([]int, 0, len(files))
	for _, file := range files {
		match := renditionNameRe.FindStringSubmatch(file)
		if match == nil {
			continue
		}
		if height, err := strconv.Atoi(match[1]); err == nil && height > 0 {
			heights = append(heights, height)
		}
	}
	return heights
}

func renditionEncodingArgs(height int) []string {
	crf, maxrate, bufsize := 26, "2400k", "4800k"
	switch height {
	case 1080:
		crf, maxrate, bufsize = 25, "4200k", "8400k"
	case 720:
		crf, maxrate, bufsize = 26, "2400k", "4800k"
	case 480:
		crf, maxrate, bufsize = 27, "1200k", "2400k"
	case 360:
		crf, maxrate, bufsize = 28, "750k", "1500k"
	}
	return []string{
		"-c:v", "libx264", "-preset", "veryfast", "-crf", strconv.Itoa(crf),
		"-maxrate", maxrate, "-bufsize", bufsize, "-pix_fmt", "yuv420p",
		"-c:a", "copy", "-movflags", "+faststart",
	}
}

// GenerateRenditions transcodes the requested lower resolutions from one
// input file. With multiple targets ffmpeg decodes the source once and splits
// the filter graph; audio is copied without loss. Outputs use RenditionPath,
// and partial files are removed on failure.
func GenerateRenditions(input string, heights []int) ([]string, error) {
	if len(heights) == 0 {
		return nil, nil
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil, ErrFFmpegMissing
	}
	seen := map[int]bool{}
	unique := make([]int, 0, len(heights))
	for _, h := range heights {
		if h > 0 && !seen[h] {
			seen[h] = true
			unique = append(unique, h)
		}
	}
	if len(unique) == 0 {
		return nil, nil
	}
	sort.Sort(sort.Reverse(sort.IntSlice(unique)))
	if err := os.MkdirAll(renditionDir(input), 0o755); err != nil {
		return nil, err
	}
	outputs := make([]string, len(unique))
	for i, h := range unique {
		outputs[i] = RenditionPath(input, h)
	}
	args := []string{"-y", "-hide_banner", "-loglevel", "error", "-i", input}
	if len(unique) == 1 {
		args = append(args,
			"-map", "0:v:0", "-map", "0:a:0?",
			"-vf", fmt.Sprintf("scale=-2:%d", unique[0]),
		)
		args = append(args, renditionEncodingArgs(unique[0])...)
		args = append(args, outputs[0])
	} else {
		inputs := make([]string, len(unique))
		for i := range unique {
			inputs[i] = fmt.Sprintf("[s%d]", i)
		}
		filters := []string{fmt.Sprintf("[0:v:0]split=%d%s", len(unique), strings.Join(inputs, ""))}
		for i, h := range unique {
			filters = append(filters, fmt.Sprintf("[s%d]scale=-2:%d[o%d]", i, h, i))
		}
		args = append(args, "-filter_complex", strings.Join(filters, ";"))
		for i, h := range unique {
			args = append(args, "-map", fmt.Sprintf("[o%d]", i), "-map", "0:a:0?")
			args = append(args, renditionEncodingArgs(h)...)
			args = append(args, outputs[i])
		}
	}
	if err := run("ffmpeg", args...); err != nil {
		for _, out := range outputs {
			_ = os.Remove(out)
		}
		return nil, err
	}
	for _, out := range outputs {
		info, err := os.Stat(out)
		if err != nil || info.IsDir() || info.Size() == 0 {
			for _, path := range outputs {
				_ = os.Remove(path)
			}
			return nil, fmt.Errorf("ffmpeg did not produce %s", filepath.Base(out))
		}
	}
	return outputs, nil
}
