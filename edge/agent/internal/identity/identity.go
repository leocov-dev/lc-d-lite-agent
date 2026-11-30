// Package identity reads what the setup portal wrote to the data dir
// (edge/portal/internal/state) and keeps the agent's applied config:
//
//	device.json             device_uuid, api_base_url, mqtt {...}, config
//	identity/device_token   bearer token, 0600. Never logged.
//	identity/device_uuid    portal-owned; the agent never touches it
//	provisioning/complete   commissioning finished
//	agent/config.json       last applied config (written by the agent)
package identity

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"lcdcr/edge/agent/internal/atomicfile"
)

type Paths struct{ Dir string }

func (p Paths) DeviceJSON() string    { return filepath.Join(p.Dir, "device.json") }
func (p Paths) Token() string         { return filepath.Join(p.Dir, "identity", "device_token") }
func (p Paths) Complete() string      { return filepath.Join(p.Dir, "provisioning", "complete") }
func (p Paths) AppliedConfig() string { return filepath.Join(p.Dir, "agent", "config.json") }

// Config is a device_config object (protocol common.schema.json). Kept as a
// map so fields the agent does not know yet survive a save.
type Config map[string]any

func (c Config) Int(key string) int64 {
	switch v := c[key].(type) {
	case float64:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	}
	return 0
}

func (c Config) Version() int64 { return c.Int("config_version") }

// Valid checks the required device_config fields.
func (c Config) Valid() bool {
	_, nameOK := c["device_name"].(string)
	hb := c.Int("heartbeat_interval_s")
	return c.Version() >= 1 && nameOK && hb >= 15 && hb <= 3600
}

type Identity struct {
	UUID         string
	Token        string // never log
	APIBaseURL   string // e.g. https://kiosk.example.com/api/v1, no trailing slash
	MQTTURL      string
	MQTTUsername string
	MQTTClientID string
	TopicPrefix  string // kiosk/{uuid}
	Initial      Config
}

type deviceJSON struct {
	DeviceUUID string `json:"device_uuid"`
	APIBaseURL string `json:"api_base_url"`
	MQTT       struct {
		URL         string `json:"url"`
		Username    string `json:"username"`
		ClientID    string `json:"client_id"`
		TopicPrefix string `json:"topic_prefix"`
	} `json:"mqtt"`
	Config Config `json:"config"`
}

// Load reads device.json and the token. Errors name files and fields only.
func Load(p Paths) (*Identity, error) {
	b, err := os.ReadFile(p.DeviceJSON())
	if err != nil {
		return nil, err
	}
	var d deviceJSON
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("%s: %v", p.DeviceJSON(), err)
	}
	for name, v := range map[string]string{
		"device_uuid": d.DeviceUUID, "api_base_url": d.APIBaseURL, "mqtt.url": d.MQTT.URL,
		"mqtt.username": d.MQTT.Username, "mqtt.client_id": d.MQTT.ClientID, "mqtt.topic_prefix": d.MQTT.TopicPrefix,
	} {
		if v == "" {
			return nil, fmt.Errorf("%s: %s is missing", p.DeviceJSON(), name)
		}
	}
	tb, err := os.ReadFile(p.Token())
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(string(tb))
	if token == "" {
		return nil, fmt.Errorf("%s is empty", p.Token())
	}
	return &Identity{
		UUID: d.DeviceUUID, Token: token, APIBaseURL: strings.TrimRight(d.APIBaseURL, "/"),
		MQTTURL: d.MQTT.URL, MQTTUsername: d.MQTT.Username, MQTTClientID: d.MQTT.ClientID,
		TopicPrefix: d.MQTT.TopicPrefix, Initial: d.Config,
	}, nil
}

// LoadApplied returns agent/config.json if valid, else the registration config.
// The returned error (non-nil only for a bad file) is a warning to log.
func LoadApplied(p Paths, id *Identity) (Config, error) {
	var warn error
	b, err := os.ReadFile(p.AppliedConfig())
	switch {
	case err == nil:
		var c Config
		if json.Unmarshal(b, &c) == nil && c.Valid() {
			return c, nil
		}
		warn = fmt.Errorf("%s is invalid; using the config from registration", p.AppliedConfig())
	case !errors.Is(err, fs.ErrNotExist):
		warn = err
	}
	if id.Initial.Valid() {
		return id.Initial, warn
	}
	// Registration always returns a config; this is only a safe default.
	return Config{"config_version": 1.0, "device_name": "", "heartbeat_interval_s": 60.0}, warn
}

func SaveApplied(p Paths, c Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.AppliedConfig()), 0o755); err != nil {
		return err
	}
	return atomicfile.WriteFile(p.AppliedConfig(), append(b, '\n'), 0o644)
}
