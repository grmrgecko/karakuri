package notification

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	db "github.com/grmrgecko/karakuri/pkg/database"
	"github.com/grmrgecko/karakuri/pkg/integrations"
	"github.com/grmrgecko/karakuri/pkg/models"
	"github.com/ncruces/go-sqlite3/vfs/memdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTelegramPollAndReply proves approved input and exact threaded replies.
func TestTelegramPollAndReply(t *testing.T) {
	storage, err := db.Open(db.Options{Type: "sqlite", DSN: memdb.TestDB(t), MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, err)
	previous := db.DB
	db.DB = storage
	t.Cleanup(func() { db.DB = previous })
	require.NoError(t, storage.AutoMigrate(&models.NotificationReceipt{}))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sentAt := time.Now().Truncate(time.Second)
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "telegram", Credentials: map[string]string{"api_token": "123:test"},
		Endpoints: []Endpoint{{ID: "group", Receive: true, Target: "-42", AllowedSenders: []string{"1234"}}},
	}, subscribers: make(map[*subscription]struct{})}
	var delivery *Origin
	calls := 0
	d.subscribers[&subscription{ctx: ctx, endpoint: "group", armedAt: sentAt.Add(-time.Second),
		deliver: func(msg BotMessage, origin *Origin) {
			calls++
			assert.Equal(t, "status", msg.Text)
			assert.Equal(t, "group", msg.ConversationType)
			delivery = origin
		},
	}] = struct{}{}
	polls := 0
	peer := &http.Client{Transport: sendTestTransport(func(req *http.Request) (*http.Response, error) {
		if strings.HasSuffix(req.URL.Path, "/sendMessage") {
			require.NoError(t, req.ParseMultipartForm(65536))
			assert.Equal(t, "-42", req.Form.Get("chat_id"))
			assert.Equal(t, "2", req.Form.Get("message_thread_id"))
			assert.JSONEq(t, `{"message_id":1}`, req.Form.Get("reply_parameters"))
			assert.Equal(t, "Ready", req.Form.Get("text"))
			return telegramFixture(`{"ok":true,"result":{"message_id":3}}`), nil
		}
		polls++
		var query struct {
			Offset int64 `json:"offset"`
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&query))
		_ = req.Body.Close()
		switch polls {
		case 1:
			assert.Zero(t, query.Offset)
		case 2:
			assert.EqualValues(t, 13, query.Offset)
			return telegramFixture(`{"ok":true,"result":[]}`), nil
		case 3:
			assert.Zero(t, query.Offset)
		default:
			cancel()
			return nil, ctx.Err()
		}
		message := func(sender int) map[string]any {
			return map[string]any{
				"message_id": 1, "message_thread_id": 2, "is_topic_message": true, "date": sentAt.Unix(), "text": "status",
				"chat": map[string]any{"id": -42, "type": "supergroup"}, "from": map[string]any{"id": sender},
			}
		}
		payload, err := json.Marshal(map[string]any{"ok": true, "result": []any{
			map[string]any{"update_id": 11, "message": message(1234)},
			map[string]any{"update_id": 12, "message": message(1235)},
		}})
		require.NoError(t, err)
		return telegramFixture(string(payload)), nil
	})}
	d.pollTelegram(ctx, peer, 123)
	require.Equal(t, 1, calls)
	require.NotNil(t, delivery)
	require.NoError(t, delivery.sendTelegram(context.Background(), peer, "Ready"))
	require.ErrorContains(t, delivery.Reply(context.Background(), &Driver{}, "", "Ready"), "connection changed")
	assert.Equal(t, integrations.StateConnected, d.Status().State)
}

func telegramFixture(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}
}

// TestReceiveSettingsRestore keeps private sender IDs with the original chat.
func TestReceiveSettingsRestore(t *testing.T) {
	stored := map[string]any{
		"service": "telegram", "credentials": map[string]string{"api_token": "secret"},
		"endpoints": []Endpoint{{ID: "group", Label: "Group", Target: "-42", Receive: true, AllowedSenders: []string{"1234"}}},
	}
	cfg := map[string]any{}
	for key, value := range stored {
		cfg[key] = value
	}
	require.NoError(t, MaskConfig(cfg))
	raw, err := json.Marshal(cfg)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "1234")
	assert.NotContains(t, string(raw), "secret")
	assert.NotContains(t, string(raw), "-42")
	require.NoError(t, RestoreConfig(cfg, stored))
	encoded, err := json.Marshal(cfg)
	require.NoError(t, err)
	decoded, err := decode(encoded)
	require.NoError(t, err)
	require.NoError(t, decoded.Validate())
	require.Equal(t, []string{"1234"}, decoded.Endpoints[0].AllowedSenders)

	require.NoError(t, MaskConfig(cfg))
	cfg["endpoints"].([]any)[0].(map[string]any)["target"] = "-43"
	require.ErrorContains(t, RestoreConfig(cfg, stored), "re-enter approved senders")
}
