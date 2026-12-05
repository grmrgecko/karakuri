package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/grmrgecko/karakuri/pkg/integrations"
)

// rocketChatMessage is the room-history representation of a posted message.
type rocketChatMessage struct {
	ID       string          `json:"_id"`
	Room     string          `json:"rid"`
	Thread   string          `json:"tmid"`
	Text     string          `json:"msg"`
	Type     string          `json:"t"`
	SentAt   time.Time       `json:"ts"`
	EditedAt time.Time       `json:"editedAt"`
	Bot      json.RawMessage `json:"bot"`
	User     struct {
		ID string `json:"_id"`
	} `json:"u"`
}

// rocketChatCursor remembers message IDs tied at the latest provider timestamp.
type rocketChatCursor struct {
	time time.Time
	seen map[string]struct{}
}

// receiveRocketChat verifies the saved identity before polling room IDs.
func (d *Driver) receiveRocketChat(ctx context.Context) {
	hc := privateClient(ctx)
	for ctx.Err() == nil {
		var me struct {
			ID string `json:"_id"`
		}
		err := d.rocketChatGet(ctx, hc, "/api/v1/me", nil, &me)
		if err == nil && me.ID == d.cfg.Credentials["user_id"] {
			break
		}
		if err == nil || rocketChatUnauthorized(err) {
			d.receiveStatus(ctx, integrations.StateError, "Rocket.Chat rejected the configured account or token")
			return
		}
		d.receiveStatus(ctx, integrations.StateError, "Could not authenticate with Rocket.Chat")
		if !waitNotification(ctx, max(5*time.Second, chatRetryDelay(err))) {
			return
		}
	}
	d.pollRocketChat(ctx, hc)
}

// rocketChatUnauthorized checks for account/token failure without exposing the response.
func rocketChatUnauthorized(err error) bool {
	var refusal *chatHTTPError
	return errors.As(err, &refusal) && refusal.code == http.StatusUnauthorized
}

// pollRocketChat advances a watermark per configured room.
func (d *Driver) pollRocketChat(ctx context.Context, hc *http.Client) {
	cursors := make(map[string]rocketChatCursor)
	startedAt := time.Now().UTC()
	for _, endpoint := range d.cfg.Endpoints {
		if endpoint.Receive {
			cursors[endpoint.ID] = rocketChatCursor{time: startedAt}
		}
	}
	backoff := 5 * time.Second
	for ctx.Err() == nil {
		var failed bool
		var limited time.Duration
		var gap bool
		for _, endpoint := range d.cfg.Endpoints {
			if !endpoint.Receive || ctx.Err() != nil {
				continue
			}
			next, truncated, err := d.pollRocketChatRoom(ctx, hc, endpoint, cursors[endpoint.ID])
			if err != nil {
				if rocketChatUnauthorized(err) {
					d.receiveStatus(ctx, integrations.StateError, "Rocket.Chat rejected the bot token")
					return
				}
				failed = true
				limited = chatRetryDelay(err)
				if limited > 0 {
					break
				}
				continue
			}
			cursors[endpoint.ID] = next
			gap = gap || truncated
		}
		delay := backoff
		if failed {
			d.receiveStatus(ctx, integrations.StateError, "Could not read Rocket.Chat room history; check room access, encryption and server version")
			delay = max(limited, backoff)
			backoff = min(backoff*2, time.Minute)
		} else {
			backoff = 5 * time.Second
			if gap {
				d.receiveStatus(ctx, integrations.StateError, "Rocket.Chat room history exceeded the receive batch limit")
			} else {
				d.receiveStatus(ctx, integrations.StateConnected, "")
			}
		}
		if !waitNotification(ctx, delay) {
			return
		}
	}
}

// pollRocketChatRoom reads a bounded number of history pages and dispatches oldest first.
func (d *Driver) pollRocketChatRoom(ctx context.Context, hc *http.Client, endpoint Endpoint, since rocketChatCursor) (rocketChatCursor, bool, error) {
	kind, err := d.rocketChatRoom(ctx, hc, endpoint.Target)
	if err != nil {
		return since, false, err
	}
	query := url.Values{"roomId": {endpoint.Target}, "count": {"50"}, "showThreadMessages": {"true"}}
	var messages []rocketChatMessage
	next := rocketChatCursor{time: since.time, seen: make(map[string]struct{})}
	for id := range since.seen {
		next.seen[id] = struct{}{}
	}
	haveOlder := false
	for i := 0; i < 5; i++ {
		var result struct {
			Success  bool                `json:"success"`
			Messages []rocketChatMessage `json:"messages"`
			Cursor   struct {
				Previous string `json:"previous"`
			} `json:"cursor"`
		}
		if err := d.rocketChatGet(ctx, hc, "/api/v1/rooms.history", query, &result); err != nil {
			return since, false, err
		}
		if !result.Success {
			return since, false, fmt.Errorf("Rocket.Chat refused the history request")
		}
		crossed := false
		for _, message := range result.Messages {
			if message.Room != endpoint.Target || message.SentAt.IsZero() {
				continue
			}
			if message.SentAt.Before(since.time) {
				crossed = true
				continue
			}
			if _, seen := since.seen[message.ID]; seen && message.SentAt.Equal(since.time) {
				continue
			}
			if message.SentAt.After(next.time) {
				next.time = message.SentAt
				clear(next.seen)
			}
			if message.SentAt.Equal(next.time) && len(next.seen) < 250 {
				next.seen[message.ID] = struct{}{}
			}
			messages = append(messages, message)
		}
		previous := result.Cursor.Previous
		haveOlder = !crossed && previous != "" && len(result.Messages) != 0
		if !haveOlder {
			break
		}
		if previous == query.Get("previous") {
			return since, false, fmt.Errorf("Rocket.Chat history cursor did not advance")
		}
		query.Set("previous", previous)
	}
	for i := len(messages) - 1; i >= 0; i-- {
		if err := d.dispatchRocketChat(ctx, endpoint, kind, messages[i]); err != nil {
			return since, false, err
		}
	}
	return next, haveOlder, nil
}

// rocketChatRoom verifies the exact room and reports its conversation type.
func (d *Driver) rocketChatRoom(ctx context.Context, hc *http.Client, roomID string) (string, error) {
	var result struct {
		Success bool `json:"success"`
		Room    struct {
			ID        string `json:"_id"`
			Type      string `json:"t"`
			Encrypted bool   `json:"encrypted"`
		} `json:"room"`
	}
	if err := d.rocketChatGet(ctx, hc, "/api/v1/rooms.info", url.Values{"roomId": {roomID}}, &result); err != nil {
		return "", err
	}
	if !result.Success || result.Room.ID != roomID || result.Room.Encrypted {
		return "", fmt.Errorf("Rocket.Chat room is unavailable or encrypted")
	}
	switch result.Room.Type {
	case "d":
		return "direct", nil
	case "p", "c":
		return "group", nil
	default:
		return "", fmt.Errorf("Rocket.Chat room type does not support receiving")
	}
}

// dispatchRocketChat matches the exact room and sender before starting a flow.
func (d *Driver) dispatchRocketChat(ctx context.Context, endpoint Endpoint, kind string, m rocketChatMessage) error {
	account := d.cfg.Credentials["user_id"]
	if m.Room != endpoint.Target || !chatServiceID.MatchString(m.ID) || m.Text == "" || m.Type != "" ||
		!m.EditedAt.IsZero() || (len(m.Bot) != 0 && string(m.Bot) != "null") ||
		m.User.ID == account || !slices.Contains(endpoint.AllowedSenders, m.User.ID) {
		return nil
	}
	thread := m.Thread
	if thread == "" {
		thread = m.ID
	}
	if !chatServiceID.MatchString(thread) {
		return nil
	}
	origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
		return d.replyRocketChat(ctx, privateClient(ctx), m.Room, thread, oneBody(subject, text))
	}}
	return d.dispatchBotMessage(ctx, BotMessage{Text: m.Text, Provider: "rocketchat", ConnectionID: d.ID().String(),
		EndpointID: endpoint.ID, MessageID: m.ID, SentAt: m.SentAt.UTC(), ConversationType: kind},
		origin, account+":"+m.Room+":"+m.ID)
}

// rocketChatGet sends an authenticated request to the configured server.
func (d *Driver) rocketChatGet(ctx context.Context, hc *http.Client, path string, query url.Values, result any) error {
	endpoint := url.URL{Scheme: d.cfg.Credentials["scheme"], Host: d.cfg.Credentials["server_host"],
		Path: path, RawQuery: query.Encode()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Auth-Token", d.cfg.Credentials["token"])
	req.Header.Set("X-User-Id", d.cfg.Credentials["user_id"])
	return chatJSON(hc, req, result)
}

// replyRocketChat rechecks the room and posts in the original thread.
func (d *Driver) replyRocketChat(ctx context.Context, hc *http.Client, room, thread, text string) error {
	if _, err := d.rocketChatRoom(ctx, hc, room); err != nil {
		return err
	}
	base := d.cfg.Credentials["scheme"] + "://" + d.cfg.Credentials["server_host"]
	req, err := jsonRequest(ctx, http.MethodPost, base+"/api/v1/chat.sendMessage", map[string]any{
		"message": map[string]string{"rid": room, "tmid": thread, "msg": text}, "previewUrls": []string{},
	})
	if err != nil {
		return err
	}
	req.Header.Set("X-Auth-Token", d.cfg.Credentials["token"])
	req.Header.Set("X-User-Id", d.cfg.Credentials["user_id"])
	var result struct {
		Success bool `json:"success"`
		Message struct {
			ID string `json:"_id"`
		} `json:"message"`
	}
	if err := chatJSON(hc, req, &result); err != nil {
		return err
	}
	if !result.Success || result.Message.ID == "" {
		return fmt.Errorf("Rocket.Chat did not accept the reply")
	}
	return nil
}
