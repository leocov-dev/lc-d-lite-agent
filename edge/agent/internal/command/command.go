// Package command applies the protocol/mqtt.md command rules: ignore
// malformed, expired or already handled commands; reject unknown types.
package command

import (
	"encoding/json"
	"slices"
	"time"
)

type Type string

const (
	Restart    Type = "restart"
	Refresh    Type = "refresh"
	Reregister Type = "reregister"
	Identify   Type = "identify"
)

type Kind int

const (
	Execute Kind = iota
	Reject       // unknown type: ack "rejected"
	Ignore       // malformed or expired: no ack
)

type Decision struct {
	Kind   Kind
	ID     string // empty if missing
	Type   Type
	Reason string // safe to log
}

type message struct {
	CommandID string `json:"command_id"`
	Type      string `json:"type"`
	ExpiresAt string `json:"expires_at"`
}

// Evaluate decides what to do with a kiosk/{uuid}/commands payload.
func Evaluate(payload []byte, now time.Time) Decision {
	var m message
	if err := json.Unmarshal(payload, &m); err != nil {
		return Decision{Kind: Ignore, Reason: "not a JSON object"}
	}
	if m.CommandID == "" || m.Type == "" {
		return Decision{Kind: Ignore, Reason: "missing command_id or type"}
	}
	exp, err := time.Parse(time.RFC3339Nano, m.ExpiresAt)
	if err != nil {
		return Decision{Kind: Ignore, ID: m.CommandID, Reason: "missing or invalid expires_at"}
	}
	if !exp.After(now) {
		return Decision{Kind: Ignore, ID: m.CommandID, Reason: "expired"}
	}
	switch t := Type(m.Type); t {
	case Restart, Refresh, Reregister, Identify:
		return Decision{Kind: Execute, ID: m.CommandID, Type: t}
	}
	return Decision{Kind: Reject, ID: m.CommandID, Reason: "unknown command type"}
}

// Seen remembers recent command IDs so QoS 1 redeliveries run once.
type Seen struct {
	Cap int
	ids []string
}

// Add reports whether id is new, and records it.
func (s *Seen) Add(id string) bool {
	if slices.Contains(s.ids, id) {
		return false
	}
	s.ids = append(s.ids, id)
	if len(s.ids) > s.Cap {
		s.ids = s.ids[len(s.ids)-s.Cap:]
	}
	return true
}
