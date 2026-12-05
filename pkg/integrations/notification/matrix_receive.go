package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/grmrgecko/karakuri/pkg/integrations"
	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

var matrixConsumers sync.Map

// matrixRoomID accepts opaque room IDs, including IDs without a server suffix.
func matrixRoomID(value string) bool {
	return strings.HasPrefix(value, "!") && matrixIdentifier(value)
}

// matrixUserID validates a Matrix sender or bot account ID.
func matrixUserID(value string) bool {
	if !matrixIdentifier(value) {
		return false
	}
	local, host, err := id.UserID(value).Parse()
	return err == nil && local != "" && host != ""
}

// matrixIdentifier rejects whitespace, controls and overlong identifiers.
func matrixIdentifier(value string) bool {
	return len(value) > 1 && len(value) <= 255 &&
		strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) < 0
}

// receiveMatrix authenticates the configured account before reading joined rooms.
func (d *Driver) receiveMatrix(ctx context.Context) {
	client, err := d.matrixClient(privateClient(ctx))
	if err != nil {
		d.receiveStatus(ctx, integrations.StateError, "Matrix receiving settings are invalid")
		return
	}
	for ctx.Err() == nil {
		who, err := client.Whoami(ctx)
		if err == nil && who != nil && who.UserID == client.UserID {
			break
		}
		if err == nil || matrixReceiverAuthError(err) {
			d.receiveStatus(ctx, integrations.StateError, "Matrix rejected the configured bot identity or token")
			return
		}
		d.receiveStatus(ctx, integrations.StateError, "Could not authenticate with the Matrix homeserver")
		if !waitNotification(ctx, 5*time.Second) {
			return
		}
	}
	key := client.HomeserverURL.String() + ":" + client.UserID.String()
	for ctx.Err() == nil {
		if _, taken := matrixConsumers.LoadOrStore(key, d); !taken {
			defer matrixConsumers.CompareAndDelete(key, d)
			break
		}
		d.receiveStatus(ctx, integrations.StateError, "Another notification connection is receiving for this Matrix account")
		if !waitNotification(ctx, 5*time.Second) {
			return
		}
	}
	d.syncMatrix(ctx, client)
}

// matrixClient uses the saved homeserver and an owned HTTP transport.
func (d *Driver) matrixClient(hc *http.Client) (*mautrix.Client, error) {
	cred := d.cfg.Credentials
	client, err := mautrix.NewClient(cred["homeserver"], id.UserID(cred["user_id"]), cred["access_token"])
	if err == nil {
		client.Client = hc
	}
	return client, err
}

// matrixReceiverAuthError distinguishes credential failures from transient failures.
func matrixReceiverAuthError(err error) bool {
	return errors.Is(err, mautrix.MUnknownToken) || errors.Is(err, mautrix.MMissingToken) || errors.Is(err, mautrix.MForbidden)
}

// syncMatrix watches only approved rooms and skips the initial timeline snapshot.
func (d *Driver) syncMatrix(ctx context.Context, client *mautrix.Client) {
	var rooms []id.RoomID
	for _, endpoint := range d.cfg.Endpoints {
		if endpoint.Receive {
			rooms = append(rooms, id.RoomID(endpoint.Target))
		}
	}
	skip := &mautrix.FilterPart{NotTypes: []event.Type{event.NewEventType("*")}}
	filter, err := json.Marshal(mautrix.Filter{
		Presence: skip, AccountData: skip,
		Room: &mautrix.RoomFilter{
			Rooms: rooms, Ephemeral: skip, AccountData: skip,
			State:    &mautrix.FilterPart{Types: []event.Type{event.StateEncryption}},
			Timeline: &mautrix.FilterPart{Limit: 100, Types: []event.Type{event.EventMessage, event.EventEncrypted, event.StateEncryption}},
		},
	})
	if err != nil {
		d.receiveStatus(ctx, integrations.StateError, "Could not construct Matrix sync filter")
		return
	}
	encrypted := make(map[id.RoomID]bool)
	var since string
	backoff := time.Second
	for ctx.Err() == nil {
		result, err := client.SyncRequest(ctx, 25000, since, string(filter), false, "")
		if err != nil || result == nil || result.NextBatch == "" {
			if matrixReceiverAuthError(err) {
				d.receiveStatus(ctx, integrations.StateError, "Matrix rejected the bot token")
				return
			}
			d.receiveStatus(ctx, integrations.StateError, "Could not sync Matrix rooms")
			if !waitNotification(ctx, matrixRetryDelay(err, backoff)) {
				return
			}
			backoff = min(backoff*2, time.Minute)
			continue
		}
		for room := range result.Rooms.Leave {
			delete(encrypted, room)
		}
		for _, room := range rooms {
			joined := result.Rooms.Join[room]
			if joined != nil && (matrixEncrypted(joined.State.Events) || matrixEncrypted(joined.Timeline.Events)) {
				encrypted[room] = true
			}
		}
		if since != "" {
			err = d.dispatchMatrixSync(ctx, client.UserID, rooms, encrypted, result)
		}
		if err != nil {
			d.receiveStatus(ctx, integrations.StateError, "Could not record the Matrix delivery")
			if !waitNotification(ctx, backoff) {
				return
			}
			backoff = min(backoff*2, time.Minute)
			continue
		}
		since = result.NextBatch
		backoff = time.Second
		if len(encrypted) > 0 {
			d.receiveStatus(ctx, integrations.StateError, "Encrypted Matrix rooms cannot receive bot messages")
		} else {
			d.receiveStatus(ctx, integrations.StateConnected, "")
		}
	}
}

// matrixRetryDelay honors a homeserver's rate-limit delay when supplied.
func matrixRetryDelay(err error, fallback time.Duration) time.Duration {
	var response mautrix.HTTPError
	if !errors.As(err, &response) || !response.IsStatus(http.StatusTooManyRequests) {
		return fallback
	}
	if response.Response != nil {
		if seconds, err := strconv.Atoi(response.Response.Header.Get("Retry-After")); err == nil && seconds > 0 {
			return max(fallback, time.Duration(min(seconds, 86400))*time.Second)
		}
	}
	if response.RespError != nil {
		if millis, ok := response.RespError.ExtraData["retry_after_ms"].(float64); ok && millis > 0 {
			return max(fallback, time.Duration(min(millis, 86400000))*time.Millisecond)
		}
	}
	return fallback
}

// matrixEncrypted identifies encryption using the event type's wire value.
func matrixEncrypted(events []*event.Event) bool {
	for _, evt := range events {
		if evt != nil && (evt.Type.Type == event.StateEncryption.Type || evt.Type.Type == event.EventEncrypted.Type) {
			return true
		}
	}
	return false
}

// dispatchMatrixSync admits fresh text from explicitly approved Matrix senders.
func (d *Driver) dispatchMatrixSync(ctx context.Context, bot id.UserID, rooms []id.RoomID, encrypted map[id.RoomID]bool, batch *mautrix.RespSync) error {
	for _, room := range rooms {
		joined := batch.Rooms.Join[room]
		if joined == nil || encrypted[room] {
			continue
		}
		for _, evt := range joined.Timeline.Events {
			if err := d.dispatchMatrix(ctx, bot, room, evt); err != nil {
				return err
			}
		}
	}
	return nil
}

// dispatchMatrix binds the reply to the source room and thread.
func (d *Driver) dispatchMatrix(ctx context.Context, bot id.UserID, room id.RoomID, evt *event.Event) error {
	if evt == nil || evt.Type.Type != event.EventMessage.Type || !strings.HasPrefix(string(evt.ID), "$") ||
		evt.Timestamp <= 0 || evt.Sender == bot || evt.Unsigned.RedactedBecause != nil {
		return nil
	}
	var content event.MessageEventContent
	if json.Unmarshal(evt.Content.VeryRaw, &content) != nil || content.MsgType != event.MsgText || content.Body == "" {
		return nil
	}
	var thread id.EventID
	if rel := content.RelatesTo; rel != nil {
		switch rel.Type {
		case event.RelReplace:
			return nil
		case event.RelThread:
			if !strings.HasPrefix(string(rel.EventID), "$") {
				return nil
			}
			thread = rel.EventID
		}
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || endpoint.Target != string(room) || !slices.Contains(endpoint.AllowedSenders, string(evt.Sender)) {
			continue
		}
		source := evt.ID
		origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
			return d.replyMatrix(ctx, privateClient(ctx), room, source, thread, oneBody(subject, text))
		}}
		return d.dispatchBotMessage(ctx, BotMessage{Text: content.Body, Provider: "matrix", ConnectionID: d.ID().String(),
			EndpointID: endpoint.ID, MessageID: string(source), SentAt: time.UnixMilli(evt.Timestamp).UTC(),
			ConversationType: "group"}, origin, bot.String()+":"+string(room)+":"+string(source))
	}
	return nil
}

// replyMatrix checks encryption again before sending plain text to the source room.
func (d *Driver) replyMatrix(ctx context.Context, hc *http.Client, room id.RoomID, source, thread id.EventID, text string) error {
	client, err := d.matrixClient(hc)
	if err != nil {
		return err
	}
	var encryption event.EncryptionEventContent
	err = client.StateEvent(ctx, room, event.StateEncryption, "", &encryption)
	if err == nil {
		return fmt.Errorf("Matrix room is encrypted")
	}
	if !errors.Is(err, mautrix.MNotFound) {
		return err
	}
	rel := &event.RelatesTo{InReplyTo: &event.InReplyTo{EventID: source}}
	if thread != "" {
		rel.Type, rel.EventID = event.RelThread, thread
	}
	_, err = client.SendMessageEvent(ctx, room, event.EventMessage,
		&event.MessageEventContent{MsgType: event.MsgText, Body: text, RelatesTo: rel})
	return err
}
