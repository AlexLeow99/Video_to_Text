package web

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"
)

// commentRevisions tracks an in-memory version for comment responses. A mutation
// bumps only the affected video; a display-name change bumps every video. The
// counters let GET /api/comments answer unchanged requests with 304 before any
// database read or JSON encoding.
type commentRevisions struct {
	mu       sync.Mutex
	instance string
	epoch    uint64
	videos   map[string]uint64
}

func newCommentRevisions() *commentRevisions {
	nonce := make([]byte, 16)
	instance := ""
	if _, err := rand.Read(nonce); err == nil {
		instance = hex.EncodeToString(nonce)
	} else {
		// A process-unique fallback is enough to avoid cross-restart 304s.
		instance = fmt.Sprintf("t%d", time.Now().UnixNano())
	}
	return &commentRevisions{instance: instance, videos: make(map[string]uint64)}
}

func (c *commentRevisions) bump(filename string) {
	c.mu.Lock()
	c.videos[filename]++
	c.mu.Unlock()
}

func (c *commentRevisions) bumpAll() {
	c.mu.Lock()
	c.epoch++
	c.mu.Unlock()
}

func (c *commentRevisions) snapshot(filename string) (epoch, version uint64) {
	c.mu.Lock()
	epoch, version = c.epoch, c.videos[filename]
	c.mu.Unlock()
	return epoch, version
}

// formatCommentETag builds an opaque, viewer-specific validator. Including the
// viewer keeps permission flags and reactions correct across in-place login and
// logout; epoch/version invalidate the cache whenever any rendered field changes.
// The per-process instance also invalidates old validators after a restart,
// because in-memory counters restart from zero while persisted comments may have
// changed in the meantime (or a deployment may alter decorated fields).
func formatCommentETag(instance string, epoch, version uint64, filename, viewer string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d\x00%s\x00%s", instance, epoch, version, filename, viewer)))
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

func (s *server) commentETag(filename, viewer string) string {
	epoch, version := s.commentRevs.snapshot(filename)
	return formatCommentETag(s.commentRevs.instance, epoch, version, filename, viewer)
}

// etagMatches applies the weak comparison required for If-None-Match on GET.
func etagMatches(header, etag string) bool {
	if header == "" || etag == "" {
		return false
	}
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == "*" || candidate == etag {
			return true
		}
	}
	return false
}
