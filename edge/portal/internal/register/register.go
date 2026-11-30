// Package register talks to the management server during commissioning:
// a reachability probe and POST /api/v1/devices/register.
//
// Never put the pairing code or token in errors or logs. Errors here carry
// only status codes, protocol error codes, and server messages (the server
// never echoes request bodies).
package register

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type Capabilities struct {
	DisplayWidth  int  `json:"display_width"`
	DisplayHeight int  `json:"display_height"`
	WiFi          bool `json:"wifi"`
}

type Request struct {
	DeviceUUID      string       `json:"device_uuid"`
	DeviceName      string       `json:"device_name"`
	HardwareModel   string       `json:"hardware_model"`
	SoftwareVersion string       `json:"software_version"`
	Capabilities    Capabilities `json:"capabilities"`
	PairingCode     string       `json:"pairing_code"`
}

type Response struct {
	DeviceUUID  string          `json:"device_uuid"`
	DeviceToken string          `json:"device_token"`
	APIBaseURL  string          `json:"api_base_url"`
	MQTT        json.RawMessage `json:"mqtt"`
	Config      json.RawMessage `json:"config"`
	ServerTime  string          `json:"server_time"`
}

// APIError is a protocol error response (error.schema.json).
type APIError struct {
	Status      int
	Code        string
	Message     string
	RetryAfterS int
}

func (e *APIError) Error() string {
	return fmt.Sprintf("server returned %d %s", e.Status, e.Code)
}

// NetKind classifies transport failures for the installer.
type NetKind int

const (
	NetOther NetKind = iota
	NetDNS
	NetConnect
	NetTimeout
	NetClock       // certificate not yet valid: device clock is behind
	NetCertExpired // certificate expired (or device clock far ahead)
	NetCertUntrusted
	NetCertName
	NetNotTLS // server answered without TLS on an https URL
)

type NetError struct {
	Kind NetKind
	Err  error
}

func (e *NetError) Error() string { return e.Err.Error() }
func (e *NetError) Unwrap() error { return e.Err }

// Classify maps a transport error to a NetError.
func Classify(err error) *NetError {
	var (
		dnsErr  *net.DNSError
		certErr x509.CertificateInvalidError
		authErr x509.UnknownAuthorityError
		hostErr x509.HostnameError
		recErr  tls.RecordHeaderError
		netErr  net.Error
		kind    = NetOther
	)
	switch {
	case errors.As(err, &dnsErr):
		kind = NetDNS
	case errors.As(err, &certErr) && certErr.Reason == x509.Expired:
		kind = NetCertExpired
		if strings.Contains(certErr.Detail, "is before") {
			kind = NetClock
		}
	case errors.As(err, &authErr):
		kind = NetCertUntrusted
	case errors.As(err, &hostErr):
		kind = NetCertName
	case errors.As(err, &recErr), strings.Contains(err.Error(), "HTTP response to HTTPS client"):
		kind = NetNotTLS
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		kind = NetConnect
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		kind = NetTimeout
	}
	return &NetError{Kind: kind, Err: err}
}

// NormalizeBaseURL turns what the installer typed into the server base URL
// (scheme://host[:port][/prefix], no trailing slash, no /api/v1). Both
// https:// and http:// are accepted; a bare host defaults to https://.
func NormalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("enter the server address")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("server address is not a valid URL")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("server address must start with https:// or http://")
	}
	p := strings.TrimRight(u.Path, "/")
	p = strings.TrimSuffix(p, "/api/v1")
	return u.Scheme + "://" + u.Host + p, nil
}

type Client struct {
	HTTP *http.Client
}

func NewClient() *Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	return &Client{HTTP: &http.Client{Transport: tr, Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// RedirectError is a redirect the portal does not follow on its own (another
// host, or a downgrade). The installer should enter the target instead.
type RedirectError struct{ Location string }

func (e *RedirectError) Error() string { return "server redirects to " + e.Location }

// Probe checks the server answers HTTP(S) at base and returns the base URL to
// use from now on. Any HTTP response counts as reachable, except redirects:
// http:// to https:// on the same host upgrades the base (so the pairing code
// is never sent over plain HTTP to a server that wants HTTPS); any other
// redirect is a *RedirectError.
func (c *Client) Probe(ctx context.Context, base string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/", nil)
	if err != nil {
		return base, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return base, Classify(err)
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		return base, nil
	}
	loc, err := resp.Location()
	if err != nil {
		return base, &RedirectError{Location: "(missing Location)"}
	}
	if req.URL.Scheme == "http" && loc.Scheme == "https" && strings.EqualFold(loc.Hostname(), req.URL.Hostname()) {
		return "https://" + loc.Host + strings.TrimSuffix(req.URL.Path, "/"), nil
	}
	loc.RawQuery, loc.Fragment = "", ""
	return base, &RedirectError{Location: loc.String()}
}

var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{32,256}$`)

// Register submits the pairing code. Returns *APIError for protocol errors,
// *NetError for transport errors.
func (c *Client) Register(ctx context.Context, base string, r Request) (*Response, error) {
	body, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/devices/register", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, Classify(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, Classify(err)
	}
	if resp.StatusCode != http.StatusCreated {
		return nil, parseAPIError(resp, data)
	}
	var out Response
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("register: response is not valid JSON")
	}
	switch {
	case out.DeviceUUID != r.DeviceUUID:
		return nil, errors.New("register: response is for a different device")
	case !tokenPattern.MatchString(out.DeviceToken):
		return nil, errors.New("register: response has no valid device token")
	case !strings.HasPrefix(out.APIBaseURL, "https://") && !strings.HasPrefix(out.APIBaseURL, "http://"):
		return nil, errors.New("register: response has no api_base_url")
	case len(out.MQTT) == 0 || len(out.Config) == 0:
		return nil, errors.New("register: response is missing mqtt or config")
	}
	return &out, nil
}

func parseAPIError(resp *http.Response, data []byte) error {
	var e struct {
		Error struct {
			Code        string `json:"code"`
			Message     string `json:"message"`
			RetryAfterS int    `json:"retry_after_s"`
		} `json:"error"`
	}
	ae := &APIError{Status: resp.StatusCode}
	if json.Unmarshal(data, &e) == nil && e.Error.Code != "" {
		ae.Code, ae.Message, ae.RetryAfterS = e.Error.Code, e.Error.Message, e.Error.RetryAfterS
	} else {
		ae.Code = "http_" + strconv.Itoa(resp.StatusCode)
	}
	if ae.RetryAfterS == 0 {
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			ae.RetryAfterS = s
		}
	}
	if len(ae.Message) > 300 {
		ae.Message = ae.Message[:300]
	}
	return ae
}
