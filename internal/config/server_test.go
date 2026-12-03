package config

import "testing"

// TestValidHomeAssistantOrigin rejects URLs that could broaden the framing policy.
func TestValidHomeAssistantOrigin(t *testing.T) {
	for origin, want := range map[string]bool{
		"https://ha.example.com":               true,
		"http://homeassistant.local:8123":      true,
		"http://127.0.0.1:8123":                true,
		"http://[::1]:8123":                    false,
		"https://*":                            false,
		"https://*.example.com":                false,
		"https://ha.example.com:*":             false,
		"https://ha.example.com:65536":         false,
		"https://[abc]":                        false,
		"https://ha.example.com/settings":      false,
		"https://user:pass@ha.example.com":     false,
		"https://ha.example.com?setting=true":  false,
		"https://ha.example.com#fragment":      false,
		"https://ha.example.com https://other": false,
		"https://ha.example.com;frame-src":     false,
		"https://ha.example.com\nHost: other":  false,
		"javascript:alert(1)":                  false,
	} {
		t.Run(origin, func(t *testing.T) {
			if got := validHomeAssistantOrigin(origin); got != want {
				t.Fatalf("validHomeAssistantOrigin(%q) = %v, want %v", origin, got, want)
			}
		})
	}
}
