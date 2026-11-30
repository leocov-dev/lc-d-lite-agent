// Package api is the device side of the REST API. It sends the device token
// as a bearer header and never logs it or request bodies.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Client struct {
	Base  string // .../api/v1
	token string
	http  *http.Client
}

func New(base, token string) *Client {
	// Default transport: OS trust store, HTTPS_PROXY honoured.
	return &Client{Base: base, token: token, http: &http.Client{Timeout: 30 * time.Second}}
}

// StatusError is a non-2xx response. Code is the protocol error code, if any.
type StatusError struct {
	Status int
	Code   string
}

func (e *StatusError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("HTTP %d", e.Status)
	}
	return fmt.Sprintf("HTTP %d %s", e.Status, e.Code)
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err // *url.Error: method, URL and cause; no headers
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		var e struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		return &StatusError{Status: res.StatusCode, Code: e.Error.Code}
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

// ConfigResponse is GET /devices/config. Config stays a raw map; see identity.Config.
type ConfigResponse struct {
	Config     map[string]any `json:"config"`
	ServerTime string         `json:"server_time"`
}

func (c *Client) Config(ctx context.Context) (*ConfigResponse, error) {
	var r ConfigResponse
	if err := c.do(ctx, http.MethodGet, "/devices/config", nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func (c *Client) Heartbeat(ctx context.Context, hb any) error {
	return c.do(ctx, http.MethodPost, "/devices/heartbeat", hb, nil)
}

func (c *Client) Event(ctx context.Context, ev any) error {
	return c.do(ctx, http.MethodPost, "/devices/events", ev, nil)
}
