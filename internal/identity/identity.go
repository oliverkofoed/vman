package identity

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

var Hostname = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func Domain(d string) bool {
	if len(d) > 253 || !strings.Contains(d, ".") {
		return false
	}
	for _, part := range strings.Split(d, ".") {
		if !Hostname.MatchString(part) {
			return false
		}
	}
	return true
}

func NewID() string            { b := make([]byte, 6); rand.Read(b); return fmt.Sprintf("%x", b) }
func NewSecret() string        { b := make([]byte, 32); rand.Read(b); return hex.EncodeToString(b) }
func Digest(key string) string { s := sha256.Sum256([]byte(key)); return fmt.Sprintf("%x", s[:]) }

var HexDigest = regexp.MustCompile("^[0-9a-f]{64}$")
