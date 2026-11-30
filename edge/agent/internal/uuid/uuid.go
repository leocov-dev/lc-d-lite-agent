// Copy of edge/portal/internal/uuid. Keep in sync.
// Package uuid generates lowercase UUID v4 strings.
package uuid

import (
	"crypto/rand"
	"fmt"
	"regexp"
)

var v4Pattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// NewV4 returns a random lowercase UUID v4.
func NewV4() string {
	var b [16]byte
	rand.Read(b[:]) // never returns an error (crypto/rand panics on failure)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// IsV4 reports whether s is a lowercase UUID v4, as the protocol requires.
func IsV4(s string) bool { return v4Pattern.MatchString(s) }
