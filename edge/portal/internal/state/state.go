// Package state owns the portal's files on the writable config partition.
//
// Layout under Dir (default /data):
//
//	identity/device_uuid    UUID v4, created once, never rewritten
//	identity/device_token   bearer token from registration, 0600
//	device.json             name, server URLs, MQTT and initial config
//	provisioning/complete   marker; written last, after Wi-Fi is promoted
//	ssh/authorized_keys     owner's SSH public keys from the setup form (admin)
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
	"lcdcr/edge/portal/internal/uuid"
)

const (
	uuidFile     = "identity/device_uuid"
	tokenFile    = "identity/device_token"
	deviceFile   = "device.json"
	completeFile = "provisioning/complete"
	sshKeysFile  = "ssh/authorized_keys"
)

// Device is the non-secret configuration written to device.json.
type Device struct {
	DeviceUUID   string          `json:"device_uuid"`
	DeviceName   string          `json:"device_name"`
	APIBaseURL   string          `json:"api_base_url"`
	MQTT         json.RawMessage `json:"mqtt"`
	Config       json.RawMessage `json:"config"`
	ServerTime   string          `json:"server_time,omitempty"`
	RegisteredAt string          `json:"registered_at"`
}

type Store struct {
	Dir string
}

func (s *Store) path(rel string) string { return filepath.Join(s.Dir, rel) }

func (s *Store) ensureDirs() error {
	if err := os.MkdirAll(s.path("identity"), 0o700); err != nil {
		return err
	}
	return os.MkdirAll(s.path("provisioning"), 0o755)
}

// LoadOrCreateUUID returns the persisted device UUID, creating it on first
// run. A present but malformed file is an error: identity must stay stable,
// so it is never silently regenerated.
func (s *Store) LoadOrCreateUUID() (id string, created bool, err error) {
	b, err := os.ReadFile(s.path(uuidFile))
	switch {
	case err == nil:
		id = strings.TrimSpace(string(b))
		if !uuid.IsV4(id) {
			return "", false, fmt.Errorf("%s is not a lowercase UUID v4", s.path(uuidFile))
		}
		return id, false, nil
	case !errors.Is(err, fs.ErrNotExist):
		return "", false, err
	}
	if err := s.ensureDirs(); err != nil {
		return "", false, err
	}
	id = uuid.NewV4()
	if err := atomicfile.WriteFile(s.path(uuidFile), []byte(id+"\n"), 0o644); err != nil {
		return "", false, err
	}
	return id, true, nil
}

// Complete reports whether commissioning finished.
func (s *Store) Complete() bool {
	_, err := os.Stat(s.path(completeFile))
	return err == nil
}

// SaveRegistration writes the device token and device.json. Call only after
// the server accepted the pairing code.
func (s *Store) SaveRegistration(token string, d Device) error {
	if err := s.ensureDirs(); err != nil {
		return err
	}
	if d.RegisteredAt == "" {
		d.RegisteredAt = time.Now().UTC().Format(time.RFC3339)
	}
	body, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicfile.WriteFile(s.path(tokenFile), []byte(token+"\n"), 0o600); err != nil {
		return fmt.Errorf("write device token: %w", err)
	}
	if err := atomicfile.WriteFile(s.path(deviceFile), append(body, '\n'), 0o644); err != nil {
		return fmt.Errorf("write device.json: %w", err)
	}
	return nil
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

// MarkComplete writes the provisioning marker. Last step of commissioning.
func (s *Store) MarkComplete() error {
	if err := s.ensureDirs(); err != nil {
		return err
	}
	stamp := time.Now().UTC().Format(time.RFC3339) + "\n"
	return atomicfile.WriteFile(s.path(completeFile), []byte(stamp), 0o644)
}
