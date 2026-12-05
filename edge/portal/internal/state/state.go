// Package state owns the portal's files on the writable config partition.
//
// Layout under Dir (default /data):
//
//	provisioning/complete   marker; written last, after Wi-Fi is promoted
//	ssh/authorized_keys     owner's SSH public keys from the setup form (admin)
//	admin/password-hash     admin password, SHA-512 crypt ($6$), 0600
//	d-lite/settings.json     device settings owned by d-lite-agent; the portal
//	                        only sets "timezone", keeping the other keys
//
// The Wi-Fi password is not stored here; it lives in the NetworkManager keyfile.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lcdcr/edge/portal/internal/atomicfile"
)

const (
	completeFile = "provisioning/complete"
	sshKeysFile  = "ssh/authorized_keys"
	hashFile     = "admin/password-hash"
	settingsFile = "d-lite/settings.json"
)

type Store struct {
	Dir string
}

func (s *Store) path(rel string) string { return filepath.Join(s.Dir, rel) }

// Complete reports whether commissioning finished.
func (s *Store) Complete() bool {
	_, err := os.Stat(s.path(completeFile))
	return err == nil
}

// SaveSSHKeys writes the owner's public keys for the admin login. sshd reads
// the file as root, so it is root-owned and world-readable (public keys).
func (s *Store) SaveSSHKeys(keys []string) error {
	if err := os.MkdirAll(s.path("ssh"), 0o755); err != nil {
		return err
	}
	body := strings.Join(keys, "\n") + "\n"
	if err := atomicfile.WriteFile(s.path(sshKeysFile), []byte(body), 0o644); err != nil {
		return fmt.Errorf("write SSH keys: %w", err)
	}
	return nil
}

// SaveAdminPasswordHash writes the admin password hash (crypt(3) format).
func (s *Store) SaveAdminPasswordHash(hash string) error {
	if !strings.HasPrefix(hash, "$") || strings.ContainsAny(hash, "\n\r") {
		return errors.New("not a crypt hash")
	}
	if err := os.MkdirAll(s.path("admin"), 0o700); err != nil {
		return err
	}
	if err := atomicfile.WriteFile(s.path(hashFile), []byte(hash+"\n"), 0o600); err != nil {
		return fmt.Errorf("write admin password: %w", err)
	}
	return nil
}

// SaveTimezone sets "timezone" in the agent's settings file, keeping every
// other key. An unreadable file is replaced (the agent treats it as defaults).
func (s *Store) SaveTimezone(tz string) error {
	m := map[string]json.RawMessage{}
	b, err := os.ReadFile(s.path(settingsFile))
	switch {
	case err == nil:
		if json.Unmarshal(b, &m) != nil {
			m = map[string]json.RawMessage{}
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	v, _ := json.Marshal(tz)
	m["timezone"] = v
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path(settingsFile)), 0o755); err != nil {
		return err
	}
	return atomicfile.WriteFile(s.path(settingsFile), append(out, '\n'), 0o644)
}

// MarkComplete writes the provisioning marker. Last step of commissioning.
func (s *Store) MarkComplete() error {
	if err := os.MkdirAll(s.path("provisioning"), 0o755); err != nil {
		return err
	}
	stamp := time.Now().UTC().Format(time.RFC3339) + "\n"
	return atomicfile.WriteFile(s.path(completeFile), []byte(stamp), 0o644)
}
