package sshkeys

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"
)

func blob(typ string) string {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(typ)))
	b = append(b, typ...)
	b = append(b, make([]byte, 32)...)
	return base64.StdEncoding.EncodeToString(b)
}

func TestParse(t *testing.T) {
	ed := "ssh-ed25519 " + blob("ssh-ed25519")
	rsa := "ssh-rsa " + blob("ssh-rsa")
	got, err := Parse("\r\n# mine\n  " + ed + "  me@laptop \n\n" + rsa + "\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != ed+" me@laptop" || got[1] != rsa {
		t.Fatalf("got %q", got)
	}
	if got, err := Parse("  \n"); err != nil || len(got) != 0 {
		t.Fatalf("empty: %q %v", got, err)
	}
	bad := []string{
		"hello",
		"ssh-ed25519",
		"ssh-ed25519 not-base64!",
		"ssh-ed25519 " + blob("ssh-rsa"), // type mismatch
		`command="rm -rf /" ` + ed,       // options
		"ssh-dss " + blob("ssh-dss"),
		strings.Repeat(ed+"\n", MaxKeys+1),
		strings.Repeat("x", MaxBytes+1),
	}
	for _, in := range bad {
		if _, err := Parse(in); err == nil {
			t.Errorf("accepted %.40q", in)
		}
	}
}
