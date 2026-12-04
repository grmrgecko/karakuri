package notification

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type sendTestTransport func(*http.Request) (*http.Response, error)

func (f sendTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// TestTelegramSend posts the configured chat, text and formatting in one API call.
func TestTelegramSend(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: sendTestTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		assert.Equal(t, http.MethodPost, req.Method)
		assert.Equal(t, "api.telegram.org", req.URL.Host)
		assert.Equal(t, "/bot123:test/sendMessage", req.URL.Path)
		require.NoError(t, req.ParseMultipartForm(65536))
		assert.Equal(t, "-1001234567890", req.Form.Get("chat_id"))
		assert.Equal(t, "Alert\nDoor open", req.Form.Get("text"))
		assert.Equal(t, "HTML", req.Form.Get("parse_mode"))
		_ = req.Body.Close()
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":{"message_id":1}}`)),
		}, nil
	})}
	ctx := context.Background()
	send, err := newProviderSend(ctx, client, "telegram", map[string]string{
		"api_token": "123:test", "parse_mode": "HTML",
	}, "-1001234567890")
	require.NoError(t, err)
	require.NoError(t, send(ctx, "Alert", "Door open"))
	assert.Equal(t, 1, calls)
}

// TestDiscordSend posts only to the configured channel and preserves Bearer auth.
func TestDiscordSend(t *testing.T) {
	client := &http.Client{Transport: sendTestTransport(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, http.MethodPost, req.Method)
		assert.Regexp(t, `/api/v[0-9]+/channels/123456789/messages$`, req.URL.Path)
		assert.Equal(t, "Bearer test-token", req.Header.Get("Authorization"))
		var payload struct {
			Content string `json:"content"`
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&payload))
		_ = req.Body.Close()
		assert.Equal(t, "Alert\nDoor open", payload.Content)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"id":"987654321"}`)),
		}, nil
	})}
	ctx := context.Background()
	send, err := newProviderSend(ctx, client, "discord", map[string]string{
		"token": "test-token", "auth_type": "oauth2",
	}, "123456789")
	require.NoError(t, err)
	require.NoError(t, send(ctx, "Alert", "Door open"))
}
