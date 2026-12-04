package notification

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	tg "github.com/go-telegram/bot/models"
	"github.com/grmrgecko/karakuri/pkg/integrations"
	"github.com/grmrgecko/karakuri/pkg/models"
)

// telegramConsumers prevents local connections from taking each other's updates.
var telegramConsumers sync.Map

// receiveTelegram owns an outbound polling session for the life of the connection.
func (d *Driver) receiveTelegram(ctx context.Context) {
	httpClient := privateClient(ctx)
	client, err := bot.New(d.cfg.Credentials["api_token"], bot.WithHTTPClient(0, httpClient),
		bot.WithSkipGetMe(), bot.WithErrorsHandler(func(error) {}))
	if err != nil {
		d.receiveStatus(ctx, integrations.StateError, "Telegram bot token is invalid")
		return
	}
	var botID int64
	for ctx.Err() == nil {
		me, err := client.GetMe(ctx)
		if err == nil && me != nil && me.ID != 0 {
			botID = me.ID
			break
		}
		if errors.Is(err, bot.ErrorUnauthorized) || errors.Is(err, bot.ErrorForbidden) {
			d.receiveStatus(ctx, integrations.StateError, "Telegram rejected the bot credentials")
			return
		}
		d.receiveStatus(ctx, integrations.StateError, "Could not authenticate with Telegram")
		if !waitNotification(ctx, 5*time.Second) {
			return
		}
	}
	if ctx.Err() != nil {
		return
	}
	for {
		if _, taken := telegramConsumers.LoadOrStore(botID, d); !taken {
			break
		}
		d.receiveStatus(ctx, integrations.StateError, "Another notification connection is receiving for this Telegram bot")
		if !waitNotification(ctx, 5*time.Second) {
			return
		}
	}
	defer telegramConsumers.CompareAndDelete(botID, d)
	d.pollTelegram(ctx, httpClient, botID)
}

// receiveStatus publishes changes for the current receiver without leaking upstream details.
func (d *Driver) receiveStatus(ctx context.Context, state, message string) {
	d.mu.Lock()
	if ctx.Err() != nil || d.ctx != ctx || (d.status.State == state && d.status.Error == message) {
		d.mu.Unlock()
		return
	}
	status := integrations.Status{State: state, Error: message, Since: time.Now()}
	d.status = status
	d.mu.Unlock()
	if d.publish != nil {
		d.publish(status)
	}
}

func waitNotification(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// pollTelegram advances offsets only after each batch has been dispatched.
func (d *Driver) pollTelegram(ctx context.Context, client *http.Client, botID int64) {
	address := "https://api.telegram.org/bot" + d.cfg.Credentials["api_token"] + "/getUpdates"
	var offset int64
	var pendingAt time.Time
	backoff := time.Second
	for ctx.Err() == nil {
		if offset != 0 && time.Since(pendingAt) >= 24*time.Hour {
			offset = 0
		}
		timeout := 25
		if offset != 0 {
			timeout = 0
		}
		input := struct {
			Offset  int64    `json:"offset,omitempty"`
			Timeout int      `json:"timeout"`
			Limit   int      `json:"limit"`
			Allowed []string `json:"allowed_updates"`
		}{offset, timeout, 100, []string{"message"}}
		var result struct {
			OK     bool        `json:"ok"`
			Result []tg.Update `json:"result"`
		}
		req, err := jsonRequest(ctx, http.MethodPost, address, input)
		if err != nil {
			d.receiveStatus(ctx, integrations.StateError, "Telegram bot token is invalid")
			return
		}
		code, delay := telegramUpdates(client, req, &result)
		if code != http.StatusOK || !result.OK {
			message := "Could not receive messages from Telegram"
			switch code {
			case http.StatusUnauthorized, http.StatusForbidden:
				d.receiveStatus(ctx, integrations.StateError, "Telegram rejected the bot credentials")
				return
			case http.StatusConflict:
				message = "Telegram is using a webhook or another receiving client for this bot"
			case http.StatusTooManyRequests:
				message = "Telegram is rate limiting the receiver"
			}
			d.receiveStatus(ctx, integrations.StateError, message)
			if !waitNotification(ctx, max(delay, backoff)) {
				return
			}
			backoff = min(backoff*2, time.Minute)
			continue
		}
		d.receiveStatus(ctx, integrations.StateConnected, "")
		backoff = time.Second
		next := offset
		var dispatchErr error
		for _, update := range result.Result {
			if update.ID < next || update.ID <= 0 || ctx.Err() != nil {
				continue
			}
			if err := d.dispatchTelegram(ctx, botID, update); err != nil {
				dispatchErr = err
				break
			}
			next = update.ID + 1
		}
		if dispatchErr != nil {
			if next != offset {
				offset, pendingAt = next, time.Now()
			}
			d.receiveStatus(ctx, integrations.StateError, "Could not record the Telegram delivery")
			if !waitNotification(ctx, 5*time.Second) {
				return
			}
			continue
		}
		if next == offset {
			offset = 0
		} else {
			offset, pendingAt = next, time.Now()
		}
	}
}

// dispatchTelegram sends one normalized event to each currently armed subscription.
func (d *Driver) dispatchTelegram(ctx context.Context, botID int64, update tg.Update) error {
	m := update.Message
	endpoint := d.telegramEndpoint(m)
	if endpoint == "" {
		return nil
	}
	sentAt := time.Unix(int64(m.Date), 0).UTC()
	d.mu.Lock()
	var subs []*subscription
	for sub := range d.subscribers {
		if sub.endpoint == endpoint && sentAt.After(sub.armedAt) {
			subs = append(subs, sub)
		}
	}
	d.mu.Unlock()
	if len(subs) == 0 {
		return nil
	}
	now := time.Now()
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("telegram:%d:%d", botID, update.ID))))
	claimed, err := models.ClaimNotificationReceipt(ctx, d.ID(), digest, now, now.Add(24*time.Hour))
	if err != nil || !claimed {
		return err
	}
	kind := "group"
	if m.Chat.Type == tg.ChatTypePrivate {
		kind = "direct"
	}
	origin := &Origin{driver: d, chatID: m.Chat.ID, messageID: m.ID}
	if m.IsTopicMessage {
		origin.threadID = m.MessageThreadID
	}
	if m.DirectMessagesTopic != nil {
		origin.directTopic = m.DirectMessagesTopic.TopicID
	}
	msg := BotMessage{Text: m.Text, Provider: "telegram", ConnectionID: d.ID().String(), EndpointID: endpoint,
		MessageID: strconv.Itoa(m.ID), SentAt: sentAt, ConversationType: kind}
	for _, sub := range subs {
		if ctx.Err() == nil && sub.ctx.Err() == nil {
			sub.deliver(msg, origin)
		}
	}
	return nil
}

// telegramUpdates reads a bounded provider response and returns safe status information.
func telegramUpdates(client *http.Client, req *http.Request, result any) (int, time.Duration) {
	resp, err := client.Do(req)
	if err != nil {
		return 0, 0
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(result); err != nil {
			return 0, 0
		}
		return resp.StatusCode, 0
	}
	var body struct {
		Parameters struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body)
	return resp.StatusCode, time.Duration(max(0, min(body.Parameters.RetryAfter, 86400))) * time.Second
}
