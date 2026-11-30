package nm

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Keyfile renders a NetworkManager keyfile for a client Wi-Fi profile.
func Keyfile(id, connUUID, iface string, c Credentials) ([]byte, error) {
	if err := ValidateCredentials(c); err != nil {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[connection]\nid=%s\nuuid=%s\ntype=wifi\ninterface-name=%s\nautoconnect=false\n\n", id, connUUID, iface)
	fmt.Fprintf(&b, "[wifi]\nmode=infrastructure\nssid=%s\n\n", keyfileSSID(c.SSID))
	if c.KeyMgmt != SecOpen {
		fmt.Fprintf(&b, "[wifi-security]\nkey-mgmt=%s\npsk=%s\n\n", c.KeyMgmt, keyfileEscape(c.Password))
	}
	b.WriteString("[ipv4]\nmethod=auto\n\n[ipv6]\naddr-gen-mode=default\nmethod=auto\n")
	return []byte(b.String()), nil
}

// ValidateCredentials checks SSID and password shape for the key management.
func ValidateCredentials(c Credentials) error {
	if n := len(c.SSID); n == 0 || n > 32 {
		return fmt.Errorf("Wi-Fi network name must be 1-32 bytes")
	}
	switch c.KeyMgmt {
	case SecOpen:
		if c.Password != "" {
			return fmt.Errorf("this network is open; leave the password empty")
		}
	case SecWPAPSK, SecSAE:
		if !validPSK(c.Password) {
			return fmt.Errorf("Wi-Fi password must be 8-63 characters (or 64 hex digits)")
		}
	default:
		return fmt.Errorf("this network's security type is not supported")
	}
	return nil
}

func validPSK(p string) bool {
	if len(p) == 64 {
		for _, r := range p {
			if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
				return false
			}
		}
		return true
	}
	if len(p) < 8 || len(p) > 63 {
		return false
	}
	for _, r := range p { // WPA passphrases are printable ASCII
		if r < 0x20 || r > 0x7e {
			return false
		}
	}
	return true
}

// keyfileSSID writes plain SSIDs as strings and anything that GKeyFile could
// misread (separators, escapes, edge spaces, non-UTF-8) as a byte list.
func keyfileSSID(s string) string {
	plain := utf8.ValidString(s) && !strings.ContainsAny(s, ";\\\n\r\t") &&
		strings.TrimSpace(s) == s
	for _, r := range s {
		if r < 0x20 {
			plain = false
		}
	}
	if plain {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		fmt.Fprintf(&b, "%d;", s[i])
	}
	return b.String()
}

// keyfileEscape applies GKeyFile value escaping.
func keyfileEscape(s string) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == ' ' && i == 0:
			b.WriteString(`\s`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
