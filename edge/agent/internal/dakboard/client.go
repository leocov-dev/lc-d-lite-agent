// Package dakboard is a client for the DAKboard device endpoints that DAK OS
// uses: the on-screen link-code flow and the periodic check-in. The protocol
// was captured from DAK OS 4.22 and a real account; see .plan/d-lite.md.
//
// Serial, ID and display URL are device credentials. Never log them, nor the
// link code.
package dakboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// DefaultBaseURL is the DAKboard site.
const DefaultBaseURL = "https://dakboard.com"

// ErrInvalidCredentials is returned by Connect when DAKboard does not know the
// serial/ID pair (HTTP 401). The device should forget them and link again.
var ErrInvalidCredentials = errors.New("dakboard: invalid serial number or ID")

// Identity is what a successful link returns.
type Identity struct {
	Serial     string
	ID         string
	DisplayURL string
}

// Report is the check-in payload. Serial and ID are added by Connect's caller.
type Report struct {
	Serial       string
	ID           string
	IPAddrs      []string // all addresses, IPv4 first; DAKboard lists each one and links "View Device Settings" to the first
	Release      string   // MAJOR.MM (from semver); DAKboard shows it as a two-decimal number
	DeviceModel  string
	MonitorModel string
	WiFiStrength string // dBm, or "N/A" when not associated
	Config       map[string]any
}

// CheckIn is the check-in result.
type CheckIn struct {
	Assigned   bool
	DisplayURL string // set when Assigned
}

// Client talks to DAKboard. The zero value is not usable; use New.
type Client struct {
	BaseURL   string
	UserAgent string
	HTTP      *http.Client
}

// New returns a client with timeouts suited to a slow Wi-Fi link. TLS uses
// the system trust store and is always verified.
func New(baseURL, userAgent string) *Client {
	return &Client{
		BaseURL:   strings.TrimRight(baseURL, "/"),
		UserAgent: userAgent,
		HTTP:      &http.Client{Timeout: 20 * time.Second},
	}
}

var linkCodeRe = regexp.MustCompile(`/api/2/link\?code=([A-Za-z0-9]{4,16})`)

// NewLinkCode fetches the link page, which issues a fresh code. The user
// enters it at dakboard.com (Displays & Devices, Add).
func (c *Client) NewLinkCode(ctx context.Context) (string, error) {
	body, _, err := c.get(ctx, "/link/DAKOS", "text/html")
	if err != nil {
		return "", err
	}
	m := linkCodeRe.FindSubmatch(body)
	if m == nil {
		return "", errors.New("dakboard: no link code in link page")
	}
	return string(m[1]), nil
}

// PollLink checks whether code has been entered in an account. It returns
// nil, nil while the code is still pending.
func (c *Client) PollLink(ctx context.Context, code string) (*Identity, error) {
	body, _, err := c.get(ctx, "/api/2/link?code="+url.QueryEscape(code), "application/json")
	if err != nil {
		return nil, err
	}
	var r struct {
		Result   int    `json:"result"`
		Serial   string `json:"serial"`
		ID       string `json:"id"`
		Location string `json:"location"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("dakboard: link reply: %w", err)
	}
	switch r.Result {
	case 404:
		return nil, nil
	case 200:
		id := &Identity{Serial: r.Serial, ID: r.ID, DisplayURL: r.Location}
		if err := id.Validate(); err != nil {
			return nil, err
		}
		return id, nil
	default:
		return nil, fmt.Errorf("dakboard: link reply result %d", r.Result)
	}
}

// Connect checks in. It returns ErrInvalidCredentials on HTTP 401.
func (c *Client) Connect(ctx context.Context, r Report) (CheckIn, error) {
	cfg, err := json.Marshal(r.Config)
	if err != nil {
		return CheckIn{}, err
	}
	form := url.Values{
		"serial_num":    {r.Serial},
		"id":            {r.ID},
		"ip_addr":       {strings.Join(r.IPAddrs, " ")},
		"release":       {r.Release},
		"device_model":  {r.DeviceModel},
		"monitor_model": {r.MonitorModel},
		"wifi_strength": {r.WiFiStrength},
		"config":        {string(cfg)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/2/devices/connect", strings.NewReader(form.Encode()))
	if err != nil {
		return CheckIn{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
	body, status, err := c.do(req, "application/json")
	if status == http.StatusUnauthorized {
		return CheckIn{}, ErrInvalidCredentials
	}
	if err != nil {
		return CheckIn{}, err
	}
	var resp struct {
		Status  string `json:"status"`
		Message string `json:"message"`
		Data    struct {
			Status     string `json:"status"`
			DisplayURL string `json:"display_url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return CheckIn{}, fmt.Errorf("dakboard: check-in reply: %w", err)
	}
	if resp.Status != "ok" {
		return CheckIn{}, fmt.Errorf("dakboard: check-in status %q: %s", resp.Status, resp.Message)
	}
	switch resp.Data.Status {
	case "assigned":
		if err := ValidateDisplayURL(resp.Data.DisplayURL); err != nil {
			return CheckIn{}, err
		}
		return CheckIn{Assigned: true, DisplayURL: resp.Data.DisplayURL}, nil
	case "unassigned":
		return CheckIn{}, nil
	default:
		return CheckIn{}, fmt.Errorf("dakboard: unknown device status %q", resp.Data.Status)
	}
}

// HTTPError is a non-2xx reply.
type HTTPError struct{ Status int }

func (e *HTTPError) Error() string { return fmt.Sprintf("dakboard: HTTP %d", e.Status) }

func (c *Client) get(ctx context.Context, path, accept string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return nil, 0, err
	}
	return c.do(req, accept)
}

func (c *Client) do(req *http.Request, accept string) ([]byte, int, error) {
	req.Header.Set("Accept", accept)
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return body, resp.StatusCode, &HTTPError{Status: resp.StatusCode}
	}
	return body, resp.StatusCode, nil
}

var hexRe = regexp.MustCompile(`^[0-9A-Fa-f]{1,64}$`)

// Validate checks the shapes DAK OS accepts: hex serial and ID, and a
// display URL on https://dakboard.com or a subdomain.
func (id *Identity) Validate() error {
	if !hexRe.MatchString(id.Serial) {
		return errors.New("dakboard: malformed serial")
	}
	if !hexRe.MatchString(id.ID) {
		return errors.New("dakboard: malformed id")
	}
	return ValidateDisplayURL(id.DisplayURL)
}

// ValidateDisplayURL accepts only https URLs on dakboard.com or a subdomain.
func ValidateDisplayURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return errors.New("dakboard: display URL is not an https URL")
	}
	h := strings.ToLower(u.Hostname())
	if h != "dakboard.com" && !strings.HasSuffix(h, ".dakboard.com") {
		return errors.New("dakboard: display URL is not on dakboard.com")
	}
	return nil
}
