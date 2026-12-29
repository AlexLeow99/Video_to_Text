package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"summavox/internal/config"
	"summavox/internal/store"
)

func testJPEG(t *testing.T, width, height int, quality int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x*255)/width + (x*y)%31),
				G: uint8((y * 255) / height),
				B: uint8((x + y) % 251),
				A: 255,
			})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func testTransparentPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := height / 4; y < height*3/4; y++ {
		for x := width / 4; x < width*3/4; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 240, G: 100, B: 150, A: 255})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestDeriveCommentImageCompressesAndPreservesAlpha(t *testing.T) {
	original := testJPEG(t, 2400, 1600, 92)
	derived, err := deriveCommentImage(original)
	if err != nil {
		t.Fatalf("derive JPEG: %v", err)
	}
	if derived.ext != ".jpg" || derived.thumbExt != ".jpg" || derived.previewExt != ".jpg" {
		t.Fatalf("unexpected formats: ext=%s thumb=%s preview=%s", derived.ext, derived.thumbExt, derived.previewExt)
	}
	if derived.width != 2400 || derived.height != 1600 || derived.animated {
		t.Fatalf("unexpected metadata: %+v", derived)
	}
	thumbCfg, thumbFormat, err := image.DecodeConfig(bytes.NewReader(derived.thumb))
	if err != nil {
		t.Fatalf("decode thumbnail config: %v", err)
	}
	previewCfg, previewFormat, err := image.DecodeConfig(bytes.NewReader(derived.preview))
	if err != nil {
		t.Fatalf("decode preview config: %v", err)
	}
	if thumbCfg.Width > config.CommentThumbMaxSide || thumbCfg.Height > config.CommentThumbMaxSide {
		t.Fatalf("thumbnail is larger than its cap: %dx%d", thumbCfg.Width, thumbCfg.Height)
	}
	if previewCfg.Width != config.CommentPreviewMaxSide || previewCfg.Height != 1067 {
		t.Fatalf("preview dimensions = %dx%d, want 1600x1067", previewCfg.Width, previewCfg.Height)
	}
	if thumbFormat != "jpeg" || previewFormat != "jpeg" {
		t.Fatalf("opaque images should become JPEG, got %s / %s", thumbFormat, previewFormat)
	}
	// The compressed preview is meant to be much lighter than the original.
	if len(derived.preview) >= len(original) {
		t.Fatalf("preview (%d bytes) should be smaller than original (%d bytes)", len(derived.preview), len(original))
	}

	alpha := testTransparentPNG(t, 600, 400)
	alphaDerived, err := deriveCommentImage(alpha)
	if err != nil {
		t.Fatalf("derive PNG: %v", err)
	}
	if alphaDerived.thumbExt != ".png" || alphaDerived.previewExt != ".png" {
		t.Fatalf("transparent PNG should keep PNG derivatives, got %s / %s", alphaDerived.thumbExt, alphaDerived.previewExt)
	}
	preview, err := png.Decode(bytes.NewReader(alphaDerived.preview))
	if err != nil {
		t.Fatalf("decode transparent preview: %v", err)
	}
	_, _, _, cornerAlpha := preview.At(0, 0).RGBA()
	_, _, _, centerAlpha := preview.At(preview.Bounds().Dx()/2, preview.Bounds().Dy()/2).RGBA()
	if cornerAlpha != 0 || centerAlpha != 0xffff {
		t.Fatalf("alpha should be preserved: corner=%d center=%d", cornerAlpha, centerAlpha)
	}
}

func TestDeriveCommentImageRejectsUnsafeUploads(t *testing.T) {
	if _, err := deriveCommentImage([]byte("not an image")); !errors.Is(err, errCommentImageInvalid) {
		t.Fatalf("invalid bytes error = %v", err)
	}
	oversize := make([]byte, config.MaxCommentImageBytes+1)
	copy(oversize, testJPEG(t, 10, 10, 80))
	if _, err := deriveCommentImage(oversize); !errors.Is(err, errCommentImageTooBig) {
		t.Fatalf("oversize error = %v", err)
	}
	// A valid header with too many pixels is rejected before a full decode.
	big := image.NewGray(image.Rect(0, 0, 6000, 4500))
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&buf, big); err != nil {
		t.Fatal(err)
	}
	if buf.Len() > config.MaxCommentImageBytes {
		t.Fatalf("fixture unexpectedly exceeds byte cap: %d", buf.Len())
	}
	if _, err := deriveCommentImage(buf.Bytes()); !errors.Is(err, errCommentImageTooManyPixels) {
		t.Fatalf("pixel cap error = %v", err)
	}
}

func jpegWithOrientation(t *testing.T, encoded []byte, orientation uint16) []byte {
	t.Helper()
	tiff := []byte{
		'I', 'I', 0x2a, 0x00, 0x08, 0x00, 0x00, 0x00,
		0x01, 0x00,
		0x12, 0x01, 0x03, 0x00, 0x01, 0x00, 0x00, 0x00,
		byte(orientation), byte(orientation >> 8), 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00,
	}
	payload := append([]byte("Exif\x00\x00"), tiff...)
	segLen := len(payload) + 2
	out := []byte{0xFF, 0xD8, 0xFF, 0xE1, byte(segLen >> 8), byte(segLen)}
	out = append(out, payload...)
	out = append(out, encoded[2:]...)
	return out
}

func TestDeriveCommentImageAppliesEXIFOrientation(t *testing.T) {
	// Left half red, right half blue. With orientation 6 (rotate 90° CW), the
	// displayed image is portrait and the red side becomes the top half.
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			if x < 100 {
				img.SetRGBA(x, y, color.RGBA{R: 240, G: 20, B: 20, A: 255})
			} else {
				img.SetRGBA(x, y, color.RGBA{R: 20, G: 20, B: 240, A: 255})
			}
		}
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	withEXIF := jpegWithOrientation(t, encoded.Bytes(), 6)
	if got := jpegEXIFOrientation(withEXIF); got != 6 {
		t.Fatalf("parsed orientation = %d, want 6", got)
	}
	derived, err := deriveCommentImage(withEXIF)
	if err != nil {
		t.Fatalf("derive oriented JPEG: %v", err)
	}
	if derived.width != 100 || derived.height != 200 {
		t.Fatalf("displayed metadata = %dx%d, want 100x200", derived.width, derived.height)
	}
	preview, err := jpeg.Decode(bytes.NewReader(derived.preview))
	if err != nil {
		t.Fatalf("decode oriented preview: %v", err)
	}
	if preview.Bounds().Dx() != 100 || preview.Bounds().Dy() != 200 {
		t.Fatalf("preview dimensions = %dx%d, want 100x200", preview.Bounds().Dx(), preview.Bounds().Dy())
	}
	topR, _, topB, _ := preview.At(50, 10).RGBA()
	bottomR, _, bottomB, _ := preview.At(50, 190).RGBA()
	if topR < 0x8000 || topB > 0x4000 || bottomB < 0x8000 || bottomR > 0x4000 {
		t.Fatalf("orientation was not applied: top r=%d b=%d, bottom r=%d b=%d", topR, topB, bottomR, bottomB)
	}
}

type commentUpload struct {
	field string
	name  string
	data  []byte
}

func postCommentMultipart(t *testing.T, env *favoritesTestEnv, client *http.Client, filename string, fields map[string]string, uploads []commentUpload) (*http.Response, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	for _, upload := range uploads {
		part, err := writer.CreateFormFile(upload.field, upload.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(upload.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, env.server.URL+"/api/comments/"+filename, &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("multipart post: %v", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(data)
}

func commentImageFiles(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(config.CommentsDir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return names
}

func TestCommentMultiImageUploadLimitsAndCleanup(t *testing.T) {
	env := newFavoritesTestEnv(t)
	seedFavoriteUpload(t, "pic-video", "Picture Video", "owner", true, true)
	alice := env.newClient(t)
	env.register(t, alice, "alice")
	photo := testJPEG(t, 400, 300, 88)

	// Nine images in one comment: each upload is stored as original + two
	// compressed variants, while the API lists all three URLs.
	uploads := make([]commentUpload, 0, 9)
	for i := 0; i < 9; i++ {
		uploads = append(uploads, commentUpload{field: "images", name: fmt.Sprintf("photo-%d.jpg", i+1), data: photo})
	}
	resp, body := postCommentMultipart(t, env, alice, "pic-video", map[string]string{"content": "nine pictures"}, uploads)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post nine images = %d %s", resp.StatusCode, body)
	}
	var posted struct {
		ID     int64                `json:"id"`
		Image  string               `json:"image"`
		Images []store.CommentImage `json:"images"`
	}
	if err := json.Unmarshal([]byte(body), &posted); err != nil {
		t.Fatalf("decode response %q: %v", body, err)
	}
	if len(posted.Images) != 9 || posted.Image != posted.Images[0].Original {
		t.Fatalf("posted images = %+v image=%q", posted.Images, posted.Image)
	}
	files := commentImageFiles(t)
	if len(files) != 27 {
		t.Fatalf("expected 27 comment image files (9 originals + 9 thumbs + 9 previews), got %d", len(files))
	}
	first := posted.Images[0]
	if first.Width != 400 || first.Height != 300 {
		t.Fatalf("first image metadata = %+v", first)
	}
	originalBytes, err := os.ReadFile(filepath.Join(config.CommentsDir, filepath.Base(first.Original)))
	if err != nil || !bytes.Equal(originalBytes, photo) {
		t.Fatalf("original was not preserved byte-for-byte: err=%v len=%d", err, len(originalBytes))
	}
	thumbData, err := os.ReadFile(filepath.Join(config.CommentsDir, filepath.Base(first.Thumb)))
	if err != nil {
		t.Fatal(err)
	}
	previewData, err := os.ReadFile(filepath.Join(config.CommentsDir, filepath.Base(first.Preview)))
	if err != nil {
		t.Fatal(err)
	}
	thumbCfg, _, err := image.DecodeConfig(bytes.NewReader(thumbData))
	if err != nil || thumbCfg.Width != 400 || thumbCfg.Height != 300 {
		t.Fatalf("small source thumbnail = %+v err=%v", thumbCfg, err)
	}
	previewCfg, _, err := image.DecodeConfig(bytes.NewReader(previewData))
	if err != nil || previewCfg.Width != 400 || previewCfg.Height != 300 {
		t.Fatalf("small source preview = %+v err=%v", previewCfg, err)
	}

	// GET reflects the same images for the comment list.
	getResp, getBody := env.request(t, env.newClient(t), http.MethodGet, "/api/comments/pic-video", "", nil)
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("get comments = %d %s", getResp.StatusCode, getBody)
	}
	var listed []store.Comment
	if err := json.Unmarshal([]byte(getBody), &listed); err != nil {
		t.Fatalf("decode comments: %v", err)
	}
	if len(listed) != 1 || len(listed[0].Images) != 9 {
		t.Fatalf("listed comments = %+v", listed)
	}

	// Ten images are rejected before processing, leaving no new files.
	ten := make([]commentUpload, 0, 10)
	for i := 0; i < 10; i++ {
		ten = append(ten, commentUpload{field: "images", name: fmt.Sprintf("many-%d.jpg", i+1), data: photo})
	}
	resp, body = postCommentMultipart(t, env, alice, "pic-video", map[string]string{"content": "too many"}, ten)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, "9") {
		t.Fatalf("ten images = %d %s, want 400 mentioning the limit", resp.StatusCode, body)
	}
	if got := len(commentImageFiles(t)); got != 27 {
		t.Fatalf("rejected comment should not add files; got %d", got)
	}

	// Per-image byte cap is enforced independently of the request cap.
	huge := make([]byte, config.MaxCommentImageBytes+1)
	copy(huge, photo)
	resp, body = postCommentMultipart(t, env, alice, "pic-video", map[string]string{"content": "huge"}, []commentUpload{{field: "images", name: "huge.jpg", data: huge}})
	if resp.StatusCode != http.StatusRequestEntityTooLarge || !strings.Contains(body, "5 MB") {
		t.Fatalf("oversized image = %d %s, want 413 about 5 MB", resp.StatusCode, body)
	}
	// Invalid content is rejected even if the filename claims an image type.
	resp, body = postCommentMultipart(t, env, alice, "pic-video", map[string]string{"content": "fake"}, []commentUpload{{field: "images", name: "fake.png", data: []byte("not an image at all")}})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, "PNG") {
		t.Fatalf("invalid image = %d %s, want 400", resp.StatusCode, body)
	}
	if got := len(commentImageFiles(t)); got != 27 {
		t.Fatalf("rejected uploads should not add files; got %d", got)
	}

	// Deleting the comment removes all three files for every attached image.
	delResp, delBody := env.request(t, alice, http.MethodPost, fmt.Sprintf("/api/comments/pic-video/%d/delete", posted.ID), "", nil)
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("delete comment = %d %s", delResp.StatusCode, delBody)
	}
	if got := len(commentImageFiles(t)); got != 0 {
		t.Fatalf("comment delete left %d generated files behind", got)
	}
	if store.CountComments("pic-video") != 0 {
		t.Fatal("comment row still exists after delete")
	}
}

func TestMigrateLegacyCommentImages(t *testing.T) {
	newFavoritesTestEnv(t)
	legacyRel := "uploads/comments/legacy-photo.jpg"
	original := testJPEG(t, 1800, 1200, 90)
	if err := os.WriteFile(filepath.Join(config.CommentsDir, "legacy-photo.jpg"), original, 0o644); err != nil {
		t.Fatal(err)
	}
	comment := &store.Comment{
		Filename: "legacy-video", Username: "alice", Content: "old image comment",
		Image: legacyRel, CreatedAt: store.Now(),
	}
	if err := store.InsertComment(comment); err != nil {
		t.Fatal(err)
	}
	if got := len(commentImageFiles(t)); got != 1 {
		t.Fatalf("before migration files = %d, want 1", got)
	}
	migrated, failed := MigrateLegacyCommentImages()
	if migrated != 1 || failed != 0 {
		t.Fatalf("migration = %d migrated, %d failed", migrated, failed)
	}
	rows, err := store.ListCommentsFor("legacy-video", "")
	if err != nil || len(rows) != 1 {
		t.Fatalf("load comments: %v %+v", err, rows)
	}
	got := rows[0]
	if got.Image != legacyRel || len(got.Images) != 1 {
		t.Fatalf("migrated comment = %+v", got)
	}
	img := got.Images[0]
	if img.Original != legacyRel || img.Width != 1800 || img.Height != 1200 {
		t.Fatalf("migrated image = %+v", img)
	}
	if img.Thumb == legacyRel || img.Preview == legacyRel || img.Thumb == "" || img.Preview == "" {
		t.Fatalf("expected distinct generated variants: %+v", img)
	}
	afterOriginal, err := os.ReadFile(filepath.Join(config.CommentsDir, "legacy-photo.jpg"))
	if err != nil || !bytes.Equal(afterOriginal, original) {
		t.Fatalf("legacy original changed during migration: err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(config.CommentsDir, filepath.Base(img.Thumb))); err != nil {
		t.Fatalf("thumbnail missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(config.CommentsDir, filepath.Base(img.Preview))); err != nil {
		t.Fatalf("preview missing: %v", err)
	}
	if got := len(commentImageFiles(t)); got != 3 {
		t.Fatalf("after migration files = %d, want 3", got)
	}
	// Idempotent: a second startup must not touch or duplicate anything.
	if again, failed := MigrateLegacyCommentImages(); again != 0 || failed != 0 {
		t.Fatalf("second migration = %d migrated, %d failed", again, failed)
	}
	if got := len(commentImageFiles(t)); got != 3 {
		t.Fatalf("second migration changed file count to %d", got)
	}
}
