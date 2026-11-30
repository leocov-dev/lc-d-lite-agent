package register

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const devUUID = "3f2b8c1e-9a4d-4e7b-8c2a-1d5e6f7a8b9c"

func req() Request {
	return Request{DeviceUUID: devUUID, DeviceName: "Lobby", HardwareModel: "raspberry-pi-zero-2-w",
		SoftwareVersion: "0.1.0", Capabilities: Capabilities{1920, 1080, true}, PairingCode: "ABCD-1234"}
}

func TestNormalizeBaseURL(t *testing.T) {
	ok := map[string]string{
		"kiosk.example.com":                 "https://kiosk.example.com",
		"https://kiosk.example.com/":        "https://kiosk.example.com",
		"https://kiosk.example.com/api/v1/": "https://kiosk.example.com",
		"https://h:8443/prefix/api/v1":      "https://h:8443/prefix",
		" https://kiosk.example.com ":       "https://kiosk.example.com",
	}
	for in, want := range ok {
		got, err := NormalizeBaseURL(in)
		if err != nil || got != want {
			t.Errorf("%q: got %q %v want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "ftp://h", "https://u:p@h", "https://h?x=1"} {
		if _, err := NormalizeBaseURL(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
	if got, err := NormalizeBaseURL("http://192.168.1.5:8080"); err != nil || got != "http://192.168.1.5:8080" {
		t.Errorf("http: %q %v", got, err)
	}
}

func TestRegisterSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/devices/register" || r.Method != http.MethodPost {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		var body Request
		json.NewDecoder(r.Body).Decode(&body)
		if body.PairingCode != "ABCD-1234" || body.DeviceUUID != devUUID {
			t.Errorf("body %+v", body)
		}
		w.WriteHeader(201)
		json.NewEncoder(w).Encode(map[string]any{
			"device_uuid": devUUID, "device_token": "dt_" + strings.Repeat("x", 43),
			"api_base_url": "https://k/api/v1", "mqtt": map[string]any{"url": "mqtts://k"},
			"config": map[string]any{"config_version": 1}, "server_time": "2026-11-28T00:00:00.000Z",
		})
	}))
	defer srv.Close()
	resp, err := NewClient().Register(context.Background(), srv.URL, req())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(resp.DeviceToken, "dt_") || string(resp.Config) == "" {
		t.Errorf("resp %+v", resp)
	}
}

func TestRegisterAPIErrors(t *testing.T) {
	cases := []struct {
		status int
		code   string
		retry  int
	}{{403, "pairing_code_invalid", 0}, {410, "pairing_code_expired", 0}, {409, "pairing_code_used", 0}, {429, "rate_limited", 42}}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			e := map[string]any{"code": c.code, "message": "m"}
			if c.retry > 0 {
				e["retry_after_s"] = c.retry
			}
			json.NewEncoder(w).Encode(map[string]any{"error": e})
		}))
		_, err := NewClient().Register(context.Background(), srv.URL, req())
		srv.Close()
		var ae *APIError
		if !errors.As(err, &ae) || ae.Status != c.status || ae.Code != c.code || ae.RetryAfterS != c.retry {
			t.Errorf("%d: got %#v", c.status, err)
		}
		if strings.Contains(err.Error(), "ABCD") {
			t.Error("pairing code in error")
		}
	}
}

func TestRegisterRejectsWrongDevice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(201)
		w.Write([]byte(`{"device_uuid":"00000000-0000-4000-8000-000000000000","device_token":"` + strings.Repeat("x", 40) + `","api_base_url":"https://k/api/v1","mqtt":{},"config":{}}`))
	}))
	defer srv.Close()
	if _, err := NewClient().Register(context.Background(), srv.URL, req()); err == nil {
		t.Fatal("accepted response for another device")
	}
}

func TestProbeRedirects(t *testing.T) {
	c := NewClient()
	ctx := context.Background()
	redirect := func(code int, to string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, to, code)
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}

	// Same host, http -> https (Traefik answers 308): upgrade, keep the path prefix.
	base := redirect(http.StatusPermanentRedirect, "https://127.0.0.1/kiosk/")
	host := strings.TrimPrefix(base, "http://")
	got, err := c.Probe(ctx, "http://"+host+"/kiosk")
	if err != nil || got != "https://127.0.0.1/kiosk" {
		t.Fatalf("upgrade: %q %v", got, err)
	}
	// Port in Location is kept.
	base = redirect(http.StatusMovedPermanently, "https://127.0.0.1:8443/")
	if got, err := c.Probe(ctx, base); err != nil || got != "https://127.0.0.1:8443" {
		t.Fatalf("upgrade with port: %q %v", got, err)
	}
	// Another host: not followed.
	base = redirect(http.StatusFound, "https://evil.example/")
	var re *RedirectError
	if _, err := c.Probe(ctx, base); !errors.As(err, &re) || re.Location != "https://evil.example/" {
		t.Fatalf("cross-host: %v", err)
	}
	// Same host, still http: not followed.
	base = redirect(http.StatusFound, "/elsewhere")
	if _, err := c.Probe(ctx, base); !errors.As(err, &re) {
		t.Fatalf("same-scheme: %v", err)
	}
}

func TestClassifyTransport(t *testing.T) {
	c := NewClient()
	ctx := context.Background()

	// Connection refused: listen then close to get a free port.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	if _, err := c.Probe(ctx, "http://"+addr); kindOf(err) != NetConnect {
		t.Errorf("refused: %v", err)
	}

	// Untrusted cert.
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	if _, err := c.Probe(ctx, srv.URL); kindOf(err) != NetCertUntrusted {
		t.Errorf("untrusted: %v", err)
	}
	srv.Close()

	// Plain HTTP on an https URL.
	plain := httptest.NewServer(http.NotFoundHandler())
	if _, err := c.Probe(ctx, strings.Replace(plain.URL, "http://", "https://", 1)); kindOf(err) != NetNotTLS {
		t.Errorf("not tls: %v", err)
	}
	// Any HTTP answer counts as reachable.
	if _, err := c.Probe(ctx, plain.URL); err != nil {
		t.Errorf("probe 404: %v", err)
	}
	plain.Close()

	// Certificate not yet valid -> clock problem, not a credential problem.
	cert, pool := selfSigned(t, time.Now().Add(time.Hour), time.Now().Add(48*time.Hour))
	future := httptest.NewUnstartedServer(http.NotFoundHandler())
	future.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	future.StartTLS()
	defer future.Close()
	c.HTTP.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: pool}
	if _, err := c.Probe(ctx, future.URL); kindOf(err) != NetClock {
		t.Errorf("not yet valid: %v", err)
	}
}

func kindOf(err error) NetKind {
	var ne *NetError
	if errors.As(err, &ne) {
		return ne.Kind
	}
	return -1
}

func selfSigned(t *testing.T, notBefore, notAfter time.Time) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: notBefore, NotAfter: notAfter, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, IsCA: true, BasicConstraintsValid: true,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}
