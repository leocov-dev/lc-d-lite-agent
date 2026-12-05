package nm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseScan(t *testing.T) {
	out := strings.Join([]string{
		`HomeNet:70:WPA2`,
		`HomeNet:85:WPA2`,
		`:90:WPA2`,
		`d-lite-setup-AB12:99:`,
		`Cafe\:Guest:40:`,
		`Corp:60:WPA2 802.1X`,
		`New:50:WPA3`,
		`Mixed:30:WPA2 WPA3`,
	}, "\n")
	got := ParseScan(out)
	want := []Network{
		{"HomeNet", 85, SecWPAPSK},
		{"Corp", 60, SecUnsupported},
		{"New", 50, SecSAE},
		{"Cafe:Guest", 40, SecOpen},
		{"Mixed", 30, SecWPAPSK},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] got %+v want %+v", i, got[i], want[i])
		}
	}
}

func TestKeyfile(t *testing.T) {
	kf, err := Keyfile("d-lite-wifi-new", "u", "wlan0", Credentials{SSID: "Home Net", Password: `p\ss word`, KeyMgmt: SecWPAPSK})
	if err != nil {
		t.Fatal(err)
	}
	s := string(kf)
	for _, want := range []string{"id=d-lite-wifi-new\n", "ssid=Home Net\n", "key-mgmt=wpa-psk\n", `psk=p\\ss word` + "\n", "autoconnect=false\n"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	kf, _ = Keyfile("x", "u", "wlan0", Credentials{SSID: "a;b", KeyMgmt: SecOpen})
	if !strings.Contains(string(kf), "ssid=97;59;98;\n") || strings.Contains(string(kf), "wifi-security") {
		t.Errorf("open/byte-list ssid:\n%s", kf)
	}
}

func TestValidateCredentials(t *testing.T) {
	bad := []Credentials{
		{SSID: "", KeyMgmt: SecOpen},
		{SSID: strings.Repeat("x", 33), KeyMgmt: SecOpen},
		{SSID: "a", Password: "short", KeyMgmt: SecWPAPSK},
		{SSID: "a", Password: "x", KeyMgmt: SecOpen},
		{SSID: "a", Password: "longenough", KeyMgmt: SecUnsupported},
	}
	for _, c := range bad {
		if ValidateCredentials(c) == nil {
			t.Errorf("accepted %+v", c)
		}
	}
	if err := ValidateCredentials(Credentials{SSID: "a", Password: strings.Repeat("aB", 32), KeyMgmt: SecSAE}); err != nil {
		t.Error(err)
	}
}

type fakeRunner struct {
	calls [][]string
	fail  map[string]string // first matching arg substring -> output
}

func (f *fakeRunner) run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	line := strings.Join(args, " ")
	for k, out := range f.fail {
		if strings.Contains(line, k) {
			return []byte(out), errors.New("exit status 10")
		}
	}
	return nil, nil
}

func TestConnectCandidateKeepsPasswordOffCommandLine(t *testing.T) {
	dir := t.TempDir()
	r := &fakeRunner{}
	n := &NMCLI{Iface: "wlan0", KeyfileDir: dir, Run: r.run}
	pw := "secret-pass-123"
	if err := n.ConnectCandidate(context.Background(), Credentials{SSID: "Home", Password: pw, KeyMgmt: SecWPAPSK}, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	for _, c := range r.calls {
		if strings.Contains(strings.Join(c, " "), pw) {
			t.Fatalf("password on command line: %v", c)
		}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "d-lite-wifi-*.nmconnection"))
	if len(files) != 1 {
		t.Fatalf("keyfiles: %v", files)
	}
	st, _ := os.Stat(files[0])
	if st.Mode().Perm() != 0o600 {
		t.Errorf("keyfile perm %v", st.Mode().Perm())
	}
	last := strings.Join(r.calls[len(r.calls)-1], " ")
	if last != "nmcli -w 30 connection up id d-lite-wifi-new" {
		t.Errorf("last call %q", last)
	}
}

func TestConnectCandidateClassifiesErrors(t *testing.T) {
	cases := map[string]error{
		"Error: Connection activation failed: No network with SSID 'x' found.":           ErrNetworkNotFound,
		"Error: Connection activation failed: Secrets were required, but not provided.":  ErrAuthFailed,
		"Error: Connection activation failed: (7) The Wi-Fi network could not be found.": ErrNetworkNotFound,
	}
	for out, want := range cases {
		r := &fakeRunner{fail: map[string]string{"connection up": out}}
		n := &NMCLI{Iface: "wlan0", KeyfileDir: t.TempDir(), Run: r.run}
		err := n.ConnectCandidate(context.Background(), Credentials{SSID: "x", KeyMgmt: SecOpen}, time.Second)
		if !errors.Is(err, want) {
			t.Errorf("%q: got %v want %v", out, err, want)
		}
	}
}

func TestDeleteMissingIsNotAnError(t *testing.T) {
	r := &fakeRunner{fail: map[string]string{"delete": "Error: unknown connection 'd-lite-wifi-new'."}}
	n := &NMCLI{Iface: "wlan0", Run: r.run}
	if err := n.DeleteCandidate(context.Background()); err != nil {
		t.Fatal(err)
	}
}
