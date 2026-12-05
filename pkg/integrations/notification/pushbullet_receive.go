package notification

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	pushbullet "github.com/cschomburg/go-pushbullet"
	"github.com/grmrgecko/karakuri/pkg/integrations"
)

const pushbulletAPI = "https://api.pushbullet.com/v2"

var pushbulletConsumers sync.Map

// pushbulletNote is the account-scoped subset of the persisted Push API record.
type pushbulletNote struct {
	ID           string  `json:"iden"`
	Active       bool    `json:"active"`
	Type         string  `json:"type"`
	Direction    string  `json:"direction"`
	Created      float64 `json:"created"`
	Modified     float64 `json:"modified"`
	Receiver     string  `json:"receiver_iden"`
	Sender       string  `json:"sender_iden"`
	SenderEmail  string  `json:"sender_email_normalized"`
	Channel      string  `json:"channel_iden"`
	TargetDevice string  `json:"target_device_iden"`
	Client       string  `json:"client_iden"`
	Body         string  `json:"body"`
}

// pushbulletEmail accepts one bare provider contact address.
func pushbulletEmail(raw string) string {
	value, err := mail.ParseAddress(raw)
	if err != nil || value.Address != raw || len(raw) > 254 || strings.ContainsAny(raw, ",;") {
		return ""
	}
	return strings.ToLower(raw)
}

// receivePushbullet polls the authenticated inbox using the provider's modification cursor.
func (d *Driver) receivePushbullet(ctx context.Context) {
	hc := privateClient(ctx)
	key := d.cfg.Credentials["api_token"]
	sdk := pushbullet.NewWithClient(key, hc)
	var user *pushbullet.User
	for ctx.Err() == nil {
		var err error
		user, err = sdk.Me()
		if err == nil && user != nil && chatServiceID.MatchString(user.Iden) {
			break
		}
		d.receiveStatus(ctx, integrations.StateError, "Could not authenticate with Pushbullet")
		if !waitNotification(ctx, 10*time.Second) {
			return
		}
	}
	if ctx.Err() != nil {
		return
	}
	for {
		if _, taken := pushbulletConsumers.LoadOrStore(user.Iden, d); !taken {
			break
		}
		d.receiveStatus(ctx, integrations.StateError, "Another notification connection is receiving for this Pushbullet account")
		if !waitNotification(ctx, 10*time.Second) {
			return
		}
	}
	defer pushbulletConsumers.CompareAndDelete(user.Iden, d)

	var watermark float64
	for ctx.Err() == nil {
		syncCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		next, overflow, err := d.pollPushbullet(syncCtx, hc, user.Iden, watermark)
		cancel()
		delay := 5 * time.Second
		switch {
		case err != nil:
			d.receiveStatus(ctx, integrations.StateError, "Could not sync Pushbullet contact messages")
			delay = max(15*time.Second, chatRetryDelay(err))
		case overflow:
			watermark = next
			d.receiveStatus(ctx, integrations.StateError, "Pushbullet history exceeded the receiving batch limit")
		default:
			watermark = next
			d.receiveStatus(ctx, integrations.StateConnected, "")
		}
		if !waitNotification(ctx, delay) {
			return
		}
	}
}

// pollPushbullet scans a bounded batch and advances only after dispatch succeeds.
func (d *Driver) pollPushbullet(ctx context.Context, hc *http.Client, account string, watermark float64) (float64, bool, error) {
	query := url.Values{"active": {"true"}, "limit": {"100"}, "modified_after": {strconv.FormatFloat(watermark, 'f', -1, 64)}}
	var notes []pushbulletNote
	var cursor string
	for page := 0; page < 5; page++ {
		var result struct {
			Notes  []pushbulletNote `json:"pushes"`
			Cursor string           `json:"cursor"`
		}
		if err := pushbulletList(ctx, hc, d.cfg.Credentials["api_token"], "/pushes", query, &result); err != nil {
			return watermark, false, err
		}
		if len(result.Notes) > 100 || len(result.Cursor) > 512 {
			return watermark, false, fmt.Errorf("invalid Pushbullet history page")
		}
		notes = append(notes, result.Notes...)
		cursor = result.Cursor
		if cursor == "" {
			break
		}
		if cursor == query.Get("cursor") {
			return watermark, false, fmt.Errorf("Pushbullet history cursor stalled")
		}
		query.Set("cursor", cursor)
	}
	slices.SortStableFunc(notes, func(a, b pushbulletNote) int { return cmp.Compare(a.Created, b.Created) })
	next := watermark
	for _, note := range notes {
		next = max(next, note.Modified)
		if err := d.dispatchPushbullet(ctx, account, note); err != nil {
			return watermark, false, err
		}
	}
	return next, cursor != "", nil
}

// dispatchPushbullet admits direct notes from a configured contact.
func (d *Driver) dispatchPushbullet(ctx context.Context, account string, note pushbulletNote) error {
	if !note.Active || note.Type != "note" || note.Direction != "incoming" || note.Channel != "" ||
		note.TargetDevice != "" || note.Client != "" || note.Receiver != account ||
		!chatServiceID.MatchString(note.Sender) || note.Sender == account || !chatServiceID.MatchString(note.ID) ||
		note.Body == "" || note.Created <= 0 || note.Created > 1e11 {
		return nil
	}
	email := pushbulletEmail(note.SenderEmail)
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || email == "" || pushbulletEmail(endpoint.Target) != email {
			continue
		}
		seconds, fraction := math.Modf(note.Created)
		origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
			return sendPushbulletContact(ctx, privateClient(ctx), d.cfg.Credentials["api_token"], email, note.Sender, subject, text)
		}}
		return d.dispatchBotMessage(ctx, BotMessage{Text: note.Body, Provider: "pushbullet",
			ConnectionID: d.ID().String(), EndpointID: endpoint.ID, MessageID: note.ID,
			SentAt: time.Unix(int64(seconds), int64(fraction*1e9)).UTC(), ConversationType: "direct"}, origin, account+":"+note.ID)
	}
	return nil
}

// pushbulletList reads a paginated account collection with its saved access token.
func pushbulletList(ctx context.Context, hc *http.Client, token, path string, query url.Values, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pushbulletAPI+path+"?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Access-Token", token)
	return chatJSON(hc, req, result)
}

// sendPushbulletContact checks the active chat identity before sending a note.
func sendPushbulletContact(ctx context.Context, hc *http.Client, token, email, sender, subject, text string) error {
	query := url.Values{"limit": {"100"}}
	for page := 0; page < 5; page++ {
		var result struct {
			Chats []struct {
				Active bool `json:"active"`
				With   struct {
					Type  string `json:"type"`
					Email string `json:"email_normalized"`
					ID    string `json:"iden"`
				} `json:"with"`
			} `json:"chats"`
			Cursor string `json:"cursor"`
		}
		if err := pushbulletList(ctx, hc, token, "/chats", query, &result); err != nil {
			return err
		}
		if len(result.Chats) > 100 || len(result.Cursor) > 512 {
			return fmt.Errorf("invalid Pushbullet contact page")
		}
		for _, chat := range result.Chats {
			if !chat.Active || chat.With.Type != "user" || chat.With.Email != email ||
				!chatServiceID.MatchString(chat.With.ID) || (sender != "" && chat.With.ID != sender) {
				continue
			}
			req, err := jsonRequest(ctx, http.MethodPost, pushbulletAPI+"/pushes",
				map[string]string{"type": "note", "email": email, "title": subject, "body": text})
			if err != nil {
				return err
			}
			req.Header.Set("Access-Token", token)
			var push pushbulletNote
			if err := chatJSON(hc, req, &push); err != nil {
				return err
			}
			if push.ID == "" || push.Receiver != chat.With.ID {
				return fmt.Errorf("Pushbullet did not confirm delivery to the saved contact")
			}
			return nil
		}
		if result.Cursor == "" || result.Cursor == query.Get("cursor") {
			break
		}
		query.Set("cursor", result.Cursor)
	}
	return fmt.Errorf("Pushbullet contact is no longer available")
}
