package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFrameOrigin rejects values that could broaden the framing policy.
func TestFrameOrigin(t *testing.T) {
	for origin, want := range map[string]string{
		"https://ha.example.com":               "https://ha.example.com",
		"https://HA.Example.com/":              "https://ha.example.com",
		"http://homeassistant.local:8123":      "http://homeassistant.local:8123",
		"http://127.0.0.1:8123":                "http://127.0.0.1:8123",
		"http://[::1]:8123":                    "",
		"https://*":                            "",
		"https://*.example.com":                "",
		"https://ha.example.com:*":             "",
		"https://ha.example.com:65536":         "",
		"https://[abc]":                        "",
		"https://ha.example.com/settings":      "",
		"https://user:pass@ha.example.com":     "",
		"https://ha.example.com?setting=true":  "",
		"https://ha.example.com#fragment":      "",
		"https://ha.example.com https://other": "",
		"https://ha.example.com;frame-src":     "",
		"https://ha.example.com\nHost: other":  "",
		"javascript:alert(1)":                  "",
	} {
		t.Run(origin, func(t *testing.T) {
			got, ok := FrameOrigin(origin)
			assert.Equal(t, want != "", ok)
			assert.Equal(t, want, got)
		})
	}
}

// TestFrameOriginsKeepsTheOlderSetting merges security.home_assistant_origin
// into the list, so existing configurations keep their framing.
func TestFrameOriginsKeepsTheOlderSetting(t *testing.T) {
	origins, err := frameOrigins([]string{"https://ha.example.com", " ", "https://panel.example.com"}, "https://HA.example.com/")
	require.NoError(t, err)
	assert.Equal(t, []string{"https://ha.example.com", "https://panel.example.com"}, origins)

	_, err = frameOrigins([]string{"https://*.example.com"}, "")
	assert.ErrorContains(t, err, "security.frame_origins")
	_, err = frameOrigins(nil, "https://ha.example.com/lovelace")
	assert.ErrorContains(t, err, "security.home_assistant_origin")
}
