package store

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/pbkdf2"
)

const pbkdf2Iterations = 310000

// HashPassword hashes a password in werkzeug-compatible format:
// pbkdf2:sha256:<iterations>$<salt>$<hex digest>
func HashPassword(password string) string {
	salt := randomHex(8) // 16 hex chars, same shape werkzeug uses
	digest := pbkdf2.Key([]byte(password), []byte(salt), pbkdf2Iterations, 32, sha256.New)
	return fmt.Sprintf("pbkdf2:sha256:%d$%s$%s", pbkdf2Iterations, salt, hex.EncodeToString(digest))
}

// CheckPassword verifies a password against a stored hash.
func CheckPassword(stored, password string) bool {
	parts := strings.SplitN(stored, "$", 3)
	if len(parts) != 3 {
		return false
	}
	method := parts[0] // pbkdf2:sha256:<iterations>
	salt, digestHex := parts[1], parts[2]
	fields := strings.Split(method, ":")
	if len(fields) != 3 || fields[0] != "pbkdf2" || fields[1] != "sha256" {
		return false
	}
	iterations, err := strconv.Atoi(fields[2])
	if err != nil || iterations <= 0 {
		return false
	}
	expected, err := hex.DecodeString(digestHex)
	if err != nil {
		return false
	}
	actual := pbkdf2.Key([]byte(password), []byte(salt), iterations, len(expected), sha256.New)
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func randomHex(bytes int) string {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		return "fallbacksalt0000"
	}
	return hex.EncodeToString(buf)
}
