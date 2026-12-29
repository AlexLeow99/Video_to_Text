package web

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"log"
	"math"
	"mime/multipart"
	"os"
	"path"
	"path/filepath"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"summavox/internal/config"
	"summavox/internal/store"
)

var (
	errCommentImageTooBig        = errors.New("comment image: file is too large")
	errCommentImageTooManyPixels = errors.New("comment image: too many pixels")
	errCommentImageInvalid       = errors.New("comment image: invalid image")
)

// commentImageDerivatives holds the compressed files generated from one
// uploaded image. The original bytes are stored separately and untouched.
type commentImageDerivatives struct {
	ext        string
	thumbExt   string
	previewExt string
	thumb      []byte
	preview    []byte
	width      int
	height     int
	animated   bool
}

// deriveCommentImage validates an upload and creates two browser-friendly
// variants: a small thumbnail for the comment list and a larger, still
// compressed preview for the image viewer. The original is never modified.
func deriveCommentImage(blob []byte) (*commentImageDerivatives, error) {
	if len(blob) == 0 {
		return nil, errCommentImageInvalid
	}
	if len(blob) > config.MaxCommentImageBytes {
		return nil, errCommentImageTooBig
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(blob))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return nil, errCommentImageInvalid
	}
	ext := ""
	switch format {
	case "png":
		ext = ".png"
	case "jpeg":
		ext = ".jpg"
	case "gif":
		ext = ".gif"
	case "webp":
		ext = ".webp"
	default:
		return nil, errCommentImageInvalid
	}
	if int64(cfg.Width)*int64(cfg.Height) > config.MaxCommentImagePixels {
		return nil, errCommentImageTooManyPixels
	}
	orientation := 1
	if format == "jpeg" {
		orientation = jpegEXIFOrientation(blob)
	}
	src, _, err := image.Decode(bytes.NewReader(blob))
	if err != nil {
		return nil, errCommentImageInvalid
	}
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width < 1 || height < 1 {
		return nil, errCommentImageInvalid
	}
	if int64(width)*int64(height) > config.MaxCommentImagePixels {
		return nil, errCommentImageTooManyPixels
	}
	displayW, displayH := width, height
	if orientation >= 5 {
		displayW, displayH = height, width
	}
	thumbW, thumbH := fitWithin(displayW, displayH, config.CommentThumbMaxSide)
	previewW, previewH := fitWithin(displayW, displayH, config.CommentPreviewMaxSide)
	thumbData, thumbExt, err := encodeCommentVariant(orientedCommentImage(src, orientation, thumbW, thumbH, false), config.CommentThumbQuality)
	if err != nil {
		return nil, fmt.Errorf("encode thumbnail: %w", err)
	}
	previewData, previewExt, err := encodeCommentVariant(orientedCommentImage(src, orientation, previewW, previewH, true), config.CommentPreviewQuality)
	if err != nil {
		return nil, fmt.Errorf("encode preview: %w", err)
	}
	return &commentImageDerivatives{
		ext: ext, thumbExt: thumbExt, previewExt: previewExt,
		thumb: thumbData, preview: previewData,
		width: displayW, height: displayH, animated: format == "gif",
	}, nil
}

func fitWithin(width, height, maxSide int) (int, int) {
	if width <= maxSide && height <= maxSide {
		return width, height
	}
	longest := width
	if height > longest {
		longest = height
	}
	scale := float64(maxSide) / float64(longest)
	outW := int(math.Round(float64(width) * scale))
	outH := int(math.Round(float64(height) * scale))
	if outW < 1 {
		outW = 1
	}
	if outH < 1 {
		outH = 1
	}
	return outW, outH
}

func scaleCommentImage(src image.Image, width, height int, highQuality bool) image.Image {
	bounds := src.Bounds()
	if bounds.Dx() == width && bounds.Dy() == height {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	scaler := xdraw.BiLinear
	if highQuality {
		scaler = xdraw.CatmullRom
	}
	scaler.Scale(dst, dst.Bounds(), src, bounds, xdraw.Src, nil)
	return dst
}

// jpegEXIFOrientation reads the EXIF orientation tag from a JPEG. Browsers
// auto-rotate the original when it is displayed directly, so derivatives must
// apply the same transform; otherwise phone photos would appear sideways in
// thumbnails and previews and snap upright only when the original is loaded.
func jpegEXIFOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			i++
			continue
		}
		for i < len(data) && data[i] == 0xFF {
			i++
		}
		if i >= len(data) {
			break
		}
		marker := data[i]
		i++
		if marker == 0xD8 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if marker == 0xD9 || marker == 0xDA {
			break
		}
		if i+2 > len(data) {
			break
		}
		segLen := int(data[i])<<8 | int(data[i+1])
		if segLen < 2 || i+segLen > len(data) {
			break
		}
		payload := data[i+2 : i+segLen]
		if marker == 0xE1 && len(payload) > 6 && string(payload[:6]) == "Exif\x00\x00" {
			if orientation := parseTIFFOrientation(payload[6:]); orientation >= 1 && orientation <= 8 {
				return orientation
			}
		}
		i += segLen
	}
	return 1
}

func parseTIFFOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	if order.Uint16(tiff[2:4]) != 42 {
		return 1
	}
	ifdOffset := int(order.Uint32(tiff[4:8]))
	if ifdOffset < 8 || ifdOffset+2 > len(tiff) {
		return 1
	}
	count := int(order.Uint16(tiff[ifdOffset : ifdOffset+2]))
	pos := ifdOffset + 2
	for entry := 0; entry < count && pos+12 <= len(tiff); entry++ {
		tag := order.Uint16(tiff[pos : pos+2])
		typ := order.Uint16(tiff[pos+2 : pos+4])
		n := order.Uint32(tiff[pos+4 : pos+8])
		if tag == 0x0112 && typ == 3 && n >= 1 {
			return int(order.Uint16(tiff[pos+8 : pos+10]))
		}
		pos += 12
	}
	return 1
}

// orientedCommentImage scales to the displayed size first and then rotates or
// flips the much smaller derivative, avoiding a full-resolution RGBA copy of a
// 24-megapixel phone photo.
func orientedCommentImage(src image.Image, orientation, targetW, targetH int, highQuality bool) image.Image {
	interW, interH := targetW, targetH
	if orientation >= 5 {
		interW, interH = targetH, targetW
	}
	scaled := scaleCommentImage(src, interW, interH, highQuality)
	if orientation <= 1 || orientation > 8 {
		return scaled
	}
	bounds := scaled.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	outW, outH := srcW, srcH
	if orientation >= 5 {
		outW, outH = srcH, srcW
	}
	dst := image.NewNRGBA(image.Rect(0, 0, outW, outH))
	for y := 0; y < outH; y++ {
		for x := 0; x < outW; x++ {
			var sx, sy int
			switch orientation {
			case 2:
				sx, sy = srcW-1-x, y
			case 3:
				sx, sy = srcW-1-x, srcH-1-y
			case 4:
				sx, sy = x, srcH-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, srcH-1-x
			case 7:
				sx, sy = srcW-1-y, srcH-1-x
			case 8:
				sx, sy = srcW-1-y, x
			default:
				sx, sy = x, y
			}
			dst.Set(x, y, scaled.At(bounds.Min.X+sx, bounds.Min.Y+sy))
		}
	}
	return dst
}

// hasTransparency checks whether an image needs PNG instead of JPEG. Opaque
// photos (the overwhelming majority) become much smaller JPEGs.
func hasTransparency(img image.Image) bool {
	switch src := img.(type) {
	case *image.RGBA:
		for i := 3; i < len(src.Pix); i += 4 {
			if src.Pix[i] != 0xff {
				return true
			}
		}
		return false
	case *image.NRGBA:
		for i := 3; i < len(src.Pix); i += 4 {
			if src.Pix[i] != 0xff {
				return true
			}
		}
		return false
	case *image.Paletted:
		for _, c := range src.Palette {
			if _, _, _, a := c.RGBA(); a != 0xffff {
				return true
			}
		}
		return false
	case *image.Gray, *image.Gray16, *image.YCbCr, *image.CMYK:
		return false
	}
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0xffff {
				return true
			}
		}
	}
	return false
}

func encodeCommentVariant(img image.Image, jpegQuality int) ([]byte, string, error) {
	var out bytes.Buffer
	if hasTransparency(img) {
		encoder := png.Encoder{CompressionLevel: png.DefaultCompression}
		if err := encoder.Encode(&out, img); err != nil {
			return nil, "", err
		}
		return out.Bytes(), ".png", nil
	}
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, "", err
	}
	return out.Bytes(), ".jpg", nil
}

// writeCommentImageFile writes to a same-directory temp file and renames it,
// so readers never observe a half-written image.
func writeCommentImageFile(target string, data []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".comment-image-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	closed, committed := false, false
	defer func() {
		if !closed {
			_ = tmp.Close()
		}
		if !committed {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	closed = true
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	committed = true
	return nil
}

func removeFiles(paths []string) {
	for _, p := range paths {
		if p != "" {
			_ = os.Remove(p)
		}
	}
}

// removeCommentImagePaths unlinks comment image files returned by the store.
// Paths under uploads/comments resolve through CommentsDir so the same code
// works in production (<StaticDir>/uploads/comments) and isolated test setups.
func removeCommentImagePaths(paths []string) {
	for _, raw := range paths {
		rel := strings.TrimPrefix(strings.TrimSpace(raw), "/static/")
		rel = path.Clean(strings.ReplaceAll(rel, "\\", "/"))
		if rel == "" || rel == "." || strings.HasPrefix(rel, "../") || rel == ".." {
			continue
		}
		full := filepath.Join(config.StaticDir, filepath.FromSlash(rel))
		if strings.HasPrefix(rel, "uploads/comments/") && path.Dir(rel) == "uploads/comments" {
			full = filepath.Join(config.CommentsDir, filepath.FromSlash(path.Base(rel)))
		}
		_ = os.Remove(full)
	}
}

// saveCommentImageUploads reads every uploaded image with a hard byte limit,
// generates the compressed variants and writes all files. On any failure the
// files written so far are removed, so callers can safely abort the comment.
func saveCommentImageUploads(files []*multipart.FileHeader) ([]store.CommentImage, []string, error) {
	images := make([]store.CommentImage, 0, len(files))
	written := make([]string, 0, len(files)*3)
	fail := func(err error) ([]store.CommentImage, []string, error) {
		removeFiles(written)
		return nil, nil, err
	}
	for _, header := range files {
		if header == nil {
			continue
		}
		file, err := header.Open()
		if err != nil {
			return fail(fmt.Errorf("open comment image: %w", err))
		}
		blob, readErr := io.ReadAll(io.LimitReader(file, config.MaxCommentImageBytes+1))
		_ = file.Close()
		if readErr != nil {
			return fail(fmt.Errorf("%w: %v", errCommentImageInvalid, readErr))
		}
		if len(blob) > config.MaxCommentImageBytes {
			return fail(errCommentImageTooBig)
		}
		derived, err := deriveCommentImage(blob)
		if err != nil {
			return fail(err)
		}
		base := randomHex(16)
		originalName := base + derived.ext
		thumbName := base + "_thumb" + derived.thumbExt
		previewName := base + "_preview" + derived.previewExt
		originalPath := filepath.Join(config.CommentsDir, originalName)
		thumbPath := filepath.Join(config.CommentsDir, thumbName)
		previewPath := filepath.Join(config.CommentsDir, previewName)
		if err := writeCommentImageFile(originalPath, blob); err != nil {
			return fail(fmt.Errorf("write comment image: %w", err))
		}
		written = append(written, originalPath)
		if err := writeCommentImageFile(thumbPath, derived.thumb); err != nil {
			return fail(fmt.Errorf("write comment thumbnail: %w", err))
		}
		written = append(written, thumbPath)
		if err := writeCommentImageFile(previewPath, derived.preview); err != nil {
			return fail(fmt.Errorf("write comment preview: %w", err))
		}
		written = append(written, previewPath)
		images = append(images, store.CommentImage{
			Thumb:    path.Join("uploads", "comments", thumbName),
			Preview:  path.Join("uploads", "comments", previewName),
			Original: path.Join("uploads", "comments", originalName),
			Width:    derived.width,
			Height:   derived.height,
			Animated: derived.animated,
		})
	}
	return images, written, nil
}

// MigrateLegacyCommentImages derives thumbnails and previews for comments that
// predate multi-image support, then records the three paths in the new JSON
// column. Original files and the legacy image column are left untouched. The
// migration is idempotent and only processes rows whose images column is empty.
func MigrateLegacyCommentImages() (migrated, failed int) {
	legacy, err := store.ListLegacyCommentImages()
	if err != nil {
		log.Printf("comment image migration: list legacy rows: %v", err)
		return 0, 0
	}
	for _, row := range legacy {
		rel := strings.TrimPrefix(strings.TrimSpace(row.Image), "/static/")
		rel = path.Clean(strings.ReplaceAll(rel, "\\", "/"))
		if !strings.HasPrefix(rel, "uploads/comments/") || path.Dir(rel) != "uploads/comments" {
			log.Printf("comment image migration: skip comment %d with unexpected path %q", row.ID, row.Image)
			failed++
			continue
		}
		// Resolve through CommentsDir, which is the same directory as
		// <StaticDir>/uploads/comments in production but also keeps tests and
		// custom layouts isolated.
		originalPath := filepath.Join(config.CommentsDir, filepath.FromSlash(strings.TrimPrefix(rel, "uploads/comments/")))
		blob, err := os.ReadFile(originalPath)
		if err != nil {
			log.Printf("comment image migration: read comment %d image: %v", row.ID, err)
			failed++
			continue
		}
		derived, err := deriveCommentImage(blob)
		if err != nil {
			log.Printf("comment image migration: process comment %d image: %v", row.ID, err)
			failed++
			continue
		}
		base := strings.TrimSuffix(rel, path.Ext(rel))
		thumbRel := base + "_thumb" + derived.thumbExt
		previewRel := base + "_preview" + derived.previewExt
		thumbPath := filepath.Join(config.CommentsDir, filepath.FromSlash(strings.TrimPrefix(thumbRel, "uploads/comments/")))
		previewPath := filepath.Join(config.CommentsDir, filepath.FromSlash(strings.TrimPrefix(previewRel, "uploads/comments/")))
		if err := writeCommentImageFile(thumbPath, derived.thumb); err != nil {
			log.Printf("comment image migration: write comment %d thumbnail: %v", row.ID, err)
			failed++
			continue
		}
		if err := writeCommentImageFile(previewPath, derived.preview); err != nil {
			_ = os.Remove(thumbPath)
			log.Printf("comment image migration: write comment %d preview: %v", row.ID, err)
			failed++
			continue
		}
		images := []store.CommentImage{{
			Thumb: thumbRel, Preview: previewRel, Original: rel,
			Width: derived.width, Height: derived.height, Animated: derived.animated,
		}}
		if err := store.UpdateCommentImages(row.ID, images); err != nil {
			_ = os.Remove(thumbPath)
			_ = os.Remove(previewPath)
			log.Printf("comment image migration: save comment %d variants: %v", row.ID, err)
			failed++
			continue
		}
		migrated++
	}
	return migrated, failed
}
