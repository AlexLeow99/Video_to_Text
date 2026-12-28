package web

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"summavox/internal/config"
)

func testLandscapePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 800, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 800; x++ {
			c := color.NRGBA{R: 230, G: 40, B: 50, A: 255} // left half: red
			if x >= 400 {
				c = color.NRGBA{R: 30, G: 90, B: 230, A: 255} // right half: blue
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sampleRGBA(t *testing.T, img image.Image, x, y int) color.RGBA {
	t.Helper()
	return color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
}

func TestNormalizeAvatarCenterCropsAndScales(t *testing.T) {
	out, err := normalizeAvatar(testLandscapePNG(t))
	if err != nil {
		t.Fatalf("normalizeAvatar: %v", err)
	}
	decoded, format, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if format != "png" {
		t.Fatalf("output format = %q, want png", format)
	}
	if got := decoded.Bounds().Size(); got != (image.Point{X: avatarSize, Y: avatarSize}) {
		t.Fatalf("output size = %v, want %dx%d", got, avatarSize, avatarSize)
	}
	left := sampleRGBA(t, decoded, 80, 256)
	right := sampleRGBA(t, decoded, 432, 256)
	if left.R < 210 || left.G > 70 || left.B > 80 {
		t.Fatalf("left side was not center-cropped from the red half: %+v", left)
	}
	if right.B < 210 || right.R > 70 || right.G > 120 {
		t.Fatalf("right side was not center-cropped from the blue half: %+v", right)
	}
}

func TestNormalizeAvatarAcceptsCommonRasterFormats(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 140, 100))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	var jpg, gifBytes bytes.Buffer
	if err := jpeg.Encode(&jpg, img, &jpeg.Options{Quality: 82}); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&gifBytes, img, nil); err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string][]byte{"jpeg": jpg.Bytes(), "gif": gifBytes.Bytes()} {
		out, err := normalizeAvatar(raw)
		if err != nil {
			t.Errorf("%s: normalizeAvatar: %v", name, err)
			continue
		}
		decoded, format, err := image.Decode(bytes.NewReader(out))
		if err != nil || format != "png" || decoded.Bounds().Dx() != avatarSize || decoded.Bounds().Dy() != avatarSize {
			t.Errorf("%s: unexpected normalized image format=%q size=%v err=%v", name, format, decoded.Bounds(), err)
		}
	}
}

func TestNormalizeAvatarRejectsInvalidAndOversizedInput(t *testing.T) {
	for _, raw := range [][]byte{nil, []byte("not an image"), {0x89, 'P', 'N', 'G'}} {
		if _, err := normalizeAvatar(raw); !errors.Is(err, errAvatarInvalid) {
			t.Errorf("invalid input: got %v, want errAvatarInvalid", err)
		}
	}
	tooBig := make([]byte, maxAvatarUploadBytes+1)
	if _, err := normalizeAvatar(tooBig); !errors.Is(err, errAvatarTooLarge) {
		t.Fatalf("oversized input: got %v, want errAvatarTooLarge", err)
	}
	if _, err := normalizeAvatar(oversizedPNGHeader(6000, 6000)); !errors.Is(err, errAvatarTooManyPx) {
		t.Fatalf("pixel bomb: got %v, want errAvatarTooManyPx", err)
	}
}

func oversizedPNGHeader(width, height uint32) []byte {
	var data bytes.Buffer
	_ = binary.Write(&data, binary.BigEndian, width)
	_ = binary.Write(&data, binary.BigEndian, height)
	data.Write([]byte{8, 2, 0, 0, 0}) // 8-bit RGB, deflate, no filter, no interlace
	var out bytes.Buffer
	out.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	_ = binary.Write(&out, binary.BigEndian, uint32(data.Len()))
	out.WriteString("IHDR")
	out.Write(data.Bytes())
	_ = binary.Write(&out, binary.BigEndian, crc32.ChecksumIEEE(append([]byte("IHDR"), data.Bytes()...)))
	return out.Bytes()
}

func TestSaveNormalizedAvatarReplacesAtomicallyAndArchiveKeepsCopy(t *testing.T) {
	oldDir := config.UserDir
	config.UserDir = t.TempDir()
	t.Cleanup(func() { config.UserDir = oldDir })

	first, err := normalizeAvatar(testLandscapePNG(t))
	if err != nil {
		t.Fatal(err)
	}
	const aliceID int64 = 7
	if err := saveNormalizedAvatar(aliceID, "alice", first); err != nil {
		t.Fatalf("first save: %v", err)
	}
	if !hasCustomAvatar(aliceID, "alice") {
		t.Fatal("custom avatar should exist after save")
	}
	readAvatar := func() []byte {
		t.Helper()
		data, err := os.ReadFile(avatarPath(aliceID))
		if err != nil {
			t.Fatalf("read avatar: %v", err)
		}
		return data
	}
	if !bytes.Equal(readAvatar(), first) {
		t.Fatal("saved avatar differs from normalized bytes")
	}

	square := image.NewRGBA(image.Rect(0, 0, avatarSize, avatarSize))
	for i := range square.Pix {
		square.Pix[i] = 0xc0
	}
	var second bytes.Buffer
	if err := png.Encode(&second, square); err != nil {
		t.Fatal(err)
	}
	normalizedSecond, err := normalizeAvatar(second.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if err := saveNormalizedAvatar(aliceID, "alice", normalizedSecond); err != nil {
		t.Fatalf("second save: %v", err)
	}
	if !bytes.Equal(readAvatar(), normalizedSecond) {
		t.Fatal("second avatar did not replace the first")
	}
	entries, _ := os.ReadDir(config.UserDir)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".avatar-") {
			t.Errorf("temporary file left behind: %s", entry.Name())
		}
	}

	if err := archiveAvatar(aliceID, "alice"); err != nil {
		t.Fatalf("archiveAvatar: %v", err)
	}
	if hasCustomAvatar(aliceID, "alice") {
		t.Fatal("archived avatar should fall back to the default")
	}
	entries, _ = os.ReadDir(config.UserDir)
	archived := ""
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".removed-@u7-") && strings.HasSuffix(entry.Name(), ".png") {
			archived = filepath.Join(config.UserDir, entry.Name())
		}
	}
	if archived == "" {
		t.Fatal("archive copy was not kept")
	}
	kept, err := os.ReadFile(archived)
	if err != nil || !bytes.Equal(kept, normalizedSecond) {
		t.Fatalf("archive copy mismatch: %v", err)
	}
	if err := archiveAvatar(aliceID, "alice"); err != nil {
		t.Fatalf("removing an absent avatar should be idempotent: %v", err)
	}
}

func TestAvatarStorageUsesUserIDAndFallsBackToLegacyFile(t *testing.T) {
	oldDir := config.UserDir
	config.UserDir = t.TempDir()
	t.Cleanup(func() { config.UserDir = oldDir })

	// A legacy username.png is still served and recognized.
	legacy := legacyAvatarPath("Alice")
	if err := os.WriteFile(legacy, []byte("legacy-avatar"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasCustomAvatar(1, "Alice") || resolveAvatarPath(1, "Alice") != legacy {
		t.Fatal("legacy username.png should be recognized when no ID-addressed file exists")
	}
	// Two accounts differing only by case get distinct ID-addressed files.
	if err := saveNormalizedAvatar(1, "Alice", []byte("lower-account")); err != nil {
		t.Fatal(err)
	}
	if err := saveNormalizedAvatar(2, "alice", []byte("upper-account")); err != nil {
		t.Fatal(err)
	}
	got1, _ := os.ReadFile(resolveAvatarPath(1, "Alice"))
	got2, _ := os.ReadFile(resolveAvatarPath(2, "alice"))
	if string(got1) != "lower-account" || string(got2) != "upper-account" {
		t.Fatalf("case-variant accounts shared avatar bytes: %q / %q", got1, got2)
	}
	entries, _ := os.ReadDir(config.UserDir)
	legacyArchived := false
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".removed-Alice-") {
			legacyArchived = true
		}
	}
	if !legacyArchived {
		t.Fatal("legacy username.png should be archived after the account gets an ID-addressed avatar")
	}
	if err := archiveAvatar(2, "alice"); err != nil {
		t.Fatal(err)
	}
	if hasCustomAvatar(2, "alice") {
		t.Fatal("account 2 avatar should be removed")
	}
	if !hasCustomAvatar(1, "Alice") {
		t.Fatal("removing account 2 must never remove account 1's avatar")
	}
}
