// Package sshkeys validates SSH public keys pasted into a form (setup or management portal), so
// the owner can log in to the device afterwards (authorized_keys format).
package sshkeys

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

const (
	MaxBytes = 16 << 10
	MaxKeys  = 20
)

var types = map[string]bool{
	"ssh-ed25519":                        true,
	"ssh-rsa":                            true,
	"ecdsa-sha2-nistp256":                true,
	"ecdsa-sha2-nistp384":                true,
	"ecdsa-sha2-nistp521":                true,
	"sk-ssh-ed25519@openssh.com":         true,
	"sk-ecdsa-sha2-nistp256@openssh.com": true,
}

// Parse returns one normalized "type base64 [comment]" line per key. Blank
// lines and # comments are skipped. Key options (command=..., from=...) are
// rejected: only plain keys are accepted from the form.
func Parse(text string) ([]string, error) {
	if len(text) > MaxBytes {
		return nil, errors.New("SSH keys are too long")
	}
	var out []string
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 2 || !types[f[0]] {
			return nil, fmt.Errorf("SSH key on line %d is not a public key (expected ssh-ed25519, ssh-rsa or ecdsa-sha2-...)", i+1)
		}
		blob, err := base64.StdEncoding.DecodeString(f[1])
		if err != nil || embeddedType(blob) != f[0] {
			return nil, fmt.Errorf("SSH key on line %d is damaged", i+1)
		}
		key := f[0] + " " + f[1]
		if len(f) > 2 {
			key += " " + strings.Join(f[2:], " ")
		}
		out = append(out, key)
		if len(out) > MaxKeys {
			return nil, fmt.Errorf("at most %d SSH keys", MaxKeys)
		}
	}
	return out, nil
}

// embeddedType reads the key type string the wire-format blob starts with.
func embeddedType(blob []byte) string {
	if len(blob) < 4 {
		return ""
	}
	n := binary.BigEndian.Uint32(blob)
	if n > 64 || int(n) > len(blob)-4 {
		return ""
	}
	return string(blob[4 : 4+n])
}
