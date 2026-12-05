// Package identity stores the DAKboard device identity on the writable
// config partition: <Dir>/dakboard/identity.json, 0600, written atomically.
// It holds device credentials: never log its contents.
package identity

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"lcdcr/edge/agent/internal/atomicfile"
	"lcdcr/edge/agent/internal/dakboard"
)

const file = "dakboard/identity.json"

type record struct {
	Serial     string    `json:"serial"`
	ID         string    `json:"id"`
	DisplayURL string    `json:"display_url"`
	LinkedAt   time.Time `json:"linked_at"`
}

// Store reads and writes the identity file under Dir (normally /data).
type Store struct{ Dir string }

func (s *Store) path() string { return filepath.Join(s.Dir, file) }

// Load returns the stored identity, or nil, nil if there is none.
func (s *Store) Load() (*dakboard.Identity, error) {
	b, err := os.ReadFile(s.path())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r record
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("identity: %w", err)
	}
	id := &dakboard.Identity{Serial: r.Serial, ID: r.ID, DisplayURL: r.DisplayURL}
	if err := id.Validate(); err != nil {
		return nil, fmt.Errorf("identity: %w", err)
	}
	return id, nil
}

// Save replaces the stored identity.
func (s *Store) Save(id *dakboard.Identity) error {
	if err := id.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path()), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(record{Serial: id.Serial, ID: id.ID, DisplayURL: id.DisplayURL, LinkedAt: time.Now().UTC()}, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.WriteFile(s.path(), append(b, '\n'), 0o600)
}

// Clear forgets the identity (device removed from the account).
func (s *Store) Clear() error { return atomicfile.Remove(s.path()) }
