package media

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPlanRenditionHeights(t *testing.T) {
	cases := []struct {
		height int
		want   []int
	}{
		{2160, []int{1080, 720}},
		{1440, []int{1080, 720}},
		{1200, []int{720, 480}},
		{1080, []int{720, 480}},
		{900, []int{720, 480}},
		{720, []int{480}},
		{541, []int{480}},
		{540, []int{360}},
		{480, []int{360}},
		{361, []int{360}},
		{360, nil},
		{240, nil},
	}
	for _, tc := range cases {
		got := PlanRenditionHeights(tc.height)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("PlanRenditionHeights(%d) = %v, want %v", tc.height, got, tc.want)
		}
	}
}

func TestRenditionFilesAndPaths(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "clip.mp4")
	if err := os.WriteFile(input, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	variantDir := filepath.Join(dir, "renditions")
	if err := os.MkdirAll(variantDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"clip_720p.mp4", "clip_1080p.mp4", "clip_360p.mp4", "clip_raw.mp4", "other_1080p.mp4"} {
		if err := os.WriteFile(filepath.Join(variantDir, name), []byte("variant"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// An original whose name looks like a rendition must not be considered one.
	if err := os.WriteFile(filepath.Join(dir, "clip_1080p.mp4"), []byte("another original"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Raw intermediates and other videos' variants are ignored as well.
	if err := os.WriteFile(filepath.Join(dir, "clip_raw.mp4"), []byte("raw"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := RenditionHeights(input), []int{1080, 720, 360}; !reflect.DeepEqual(got, want) {
		t.Fatalf("RenditionHeights = %v, want %v", got, want)
	}
	if got, want := RenditionPath(input, 720), filepath.Join(variantDir, "clip_720p.mp4"); got != want {
		t.Fatalf("RenditionPath = %q, want %q", got, want)
	}
	if got := RenditionFiles(input); len(got) != 3 {
		t.Fatalf("RenditionFiles = %v, want 3 generated files", got)
	}
}

func TestGenerateRenditions(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	dir := t.TempDir()
	input := filepath.Join(dir, "sample.mp4")
	cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=24:duration=1.2",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1.2",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-shortest", input)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg fixture generation unavailable: %v (%s)", err, output)
	}
	heights := []int{240, 180}
	outputs, err := GenerateRenditions(input, heights)
	if err != nil {
		t.Fatalf("GenerateRenditions: %v", err)
	}
	if len(outputs) != 2 {
		t.Fatalf("outputs = %v, want 2 files", outputs)
	}
	gotHeights := RenditionHeights(input)
	if !reflect.DeepEqual(gotHeights, heights) {
		t.Fatalf("generated heights = %v, want %v", gotHeights, heights)
	}
	wantHeights := []int{240, 180}
	for i, out := range outputs {
		_, height, err := ProbeVideoSize(out)
		if err != nil {
			t.Fatalf("probe %s: %v", out, err)
		}
		if height != wantHeights[i] {
			t.Fatalf("%s height = %d, want %d", filepath.Base(out), height, wantHeights[i])
		}
		info, err := os.Stat(out)
		if err != nil || info.Size() == 0 {
			t.Fatalf("%s was not written", out)
		}
	}
	// A failed transcode must not leave partial outputs behind.
	bad := filepath.Join(dir, "bad.mp4")
	if err := os.WriteFile(bad, []byte("not a video"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateRenditions(bad, []int{240}); err == nil {
		t.Fatal("expected invalid source to fail")
	}
	for _, name := range []string{"bad_240p.mp4"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("partial output %s should have been removed", name)
		}
	}
}
