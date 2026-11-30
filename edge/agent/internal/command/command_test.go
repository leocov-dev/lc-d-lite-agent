package command

import (
	"encoding/json"
	"testing"
	"time"
)

const id = "0b0e3f5a-3b1e-4c1e-9c1e-1b2c3d4e5f60"

func cmd(typ string, ttl time.Duration) []byte {
	now := time.Now().UTC()
	b, _ := json.Marshal(map[string]string{
		"command_id": id, "type": typ,
		"issued_at":  now.Format(time.RFC3339Nano),
		"expires_at": now.Add(ttl).Format("2006-01-02T15:04:05.000Z"),
	})
	return b
}

func TestEvaluate(t *testing.T) {
	now := time.Now()
	for _, typ := range []Type{Restart, Refresh, Reregister, Identify} {
		if d := Evaluate(cmd(string(typ), time.Minute), now); d.Kind != Execute || d.Type != typ || d.ID != id {
			t.Errorf("%s: %+v", typ, d)
		}
	}
	if d := Evaluate(cmd("selfdestruct", time.Minute), now); d.Kind != Reject || d.ID != id {
		t.Errorf("unknown: %+v", d)
	}
	if d := Evaluate(cmd("restart", -time.Second), now); d.Kind != Ignore || d.Reason != "expired" {
		t.Errorf("expired: %+v", d)
	}
	for _, bad := range []string{`[]`, `{"type":"restart"}`, `{"command_id":"x","type":"restart"}`, `not json`} {
		if d := Evaluate([]byte(bad), now); d.Kind != Ignore {
			t.Errorf("%s: %+v", bad, d)
		}
	}
}

func TestSeen(t *testing.T) {
	s := Seen{Cap: 2}
	steps := []struct {
		id   string
		want bool
	}{{"a", true}, {"a", false}, {"b", true}, {"c", true}, {"a", true}}
	for _, st := range steps {
		if got := s.Add(st.id); got != st.want {
			t.Fatalf("Add(%s) = %v", st.id, got)
		}
	}
}
