package mqttconn

import "testing"

func TestParseURL(t *testing.T) {
	good := map[string]Broker{
		"mqtts://kiosk.example.com:8883": {true, "kiosk.example.com", 8883},
		"mqtts://k.example":              {true, "k.example", 8883},
		"mqtt://10.0.0.5":                {false, "10.0.0.5", 1883},
		"mqtt://h:1884/":                 {false, "h", 1884},
	}
	for s, want := range good {
		if b, err := ParseURL(s); err != nil || b != want {
			t.Errorf("%s: %+v %v", s, b, err)
		}
	}
	for _, s := range []string{"https://x", "mqtt://", "mqtt://h:0", "mqtt://h:99999", "mqtt://u:p@h", "mqtt://h/path"} {
		if _, err := ParseURL(s); err == nil {
			t.Errorf("%s: expected error", s)
		}
	}
}
