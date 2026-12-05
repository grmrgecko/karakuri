package notification

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-telegram/bot"
	tg "github.com/go-telegram/bot/models"
	"github.com/grmrgecko/karakuri/pkg/models"
)

// BotMessage contains the input exposed to a flow.
type BotMessage struct {
	Text             string    `json:"text"`
	Subject          string    `json:"subject,omitempty"`
	Provider         string    `json:"provider"`
	ConnectionID     string    `json:"connection_id"`
	EndpointID       string    `json:"endpoint_id"`
	MessageID        string    `json:"message_id"`
	SentAt           time.Time `json:"sent_at"`
	ConversationType string    `json:"conversation_type"`
}

// Origin binds a reply to the exact driver and message accepted by the receiver.
type Origin struct {
	driver      *Driver
	chatID      int64
	messageID   int
	threadID    int
	directTopic int
	reply       sendFn
	expiresAt   time.Time
}

// ConnectionID identifies the connection whose access must be checked before replying.
func (o *Origin) ConnectionID() string { return o.driver.ID().String() }

// Reply sends to the originating conversation through the same driver generation.
func (o *Origin) Reply(ctx context.Context, d *Driver, subject, message string) error {
	if o.driver != d {
		return fmt.Errorf("notification connection changed since the message arrived")
	}
	if err := validateMessage(subject, message); err != nil {
		return err
	}
	if !o.expiresAt.IsZero() {
		if !time.Now().Before(o.expiresAt) {
			return fmt.Errorf("notification reply window expired")
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, o.expiresAt)
		defer cancel()
	}
	if o.reply != nil {
		return d.send(ctx, o.reply, subject, message)
	}
	return d.send(ctx, func(ctx context.Context, subject, message string) error {
		return o.sendTelegram(ctx, privateClient(ctx), oneBody(subject, message))
	}, subject, message)
}

// sendTelegram binds the native reply call to the accepted chat and message.
func (o *Origin) sendTelegram(ctx context.Context, httpClient *http.Client, text string) error {
	client, err := bot.New(o.driver.cfg.Credentials["api_token"], bot.WithHTTPClient(0, httpClient),
		bot.WithSkipGetMe(), bot.WithErrorsHandler(func(error) {}))
	if err != nil {
		return err
	}
	_, err = client.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: o.chatID, MessageThreadID: o.threadID, DirectMessagesTopicID: o.directTopic,
		Text: text, ReplyParameters: &tg.ReplyParameters{MessageID: o.messageID},
	})
	return err
}

type subscription struct {
	ctx      context.Context
	endpoint string
	armedAt  time.Time
	deliver  func(BotMessage, *Origin)
}

// Subscribe watches one approved endpoint until its trigger is canceled.
func (d *Driver) Subscribe(ctx context.Context, endpoint string, deliver func(BotMessage, *Origin)) error {
	d.mu.Lock()
	if d.ctx == nil || d.ctx.Err() != nil {
		d.mu.Unlock()
		return fmt.Errorf("notification service is disabled")
	}
	var allowed bool
	for _, e := range d.cfg.Endpoints {
		if e.ID == endpoint && e.Receive {
			allowed = true
			break
		}
	}
	if !allowed {
		d.mu.Unlock()
		return fmt.Errorf("select an endpoint enabled for receiving")
	}
	driverCtx := d.ctx
	sub := &subscription{ctx: ctx, endpoint: endpoint, armedAt: time.Now(), deliver: deliver}
	d.subscribers[sub] = struct{}{}
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		delete(d.subscribers, sub)
		d.mu.Unlock()
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-driverCtx.Done():
		return driverCtx.Err()
	}
}

// telegramEndpoint returns the receiving endpoint that approved this sender.
func (d *Driver) telegramEndpoint(m *tg.Message) string {
	if m == nil || m.ID <= 0 || m.Date <= 0 || m.Text == "" || m.From == nil ||
		m.From.IsBot || m.SenderChat != nil || m.ViaBot != nil || m.BusinessConnectionID != "" {
		return ""
	}
	switch m.Chat.Type {
	case tg.ChatTypePrivate, tg.ChatTypeGroup, tg.ChatTypeSupergroup:
	default:
		return ""
	}
	for _, e := range d.cfg.Endpoints {
		chat, _ := strconv.ParseInt(e.Target, 10, 64)
		if !e.Receive || chat != m.Chat.ID {
			continue
		}
		if m.Chat.Type == tg.ChatTypePrivate && len(e.AllowedSenders) == 0 && m.From.ID == chat {
			return e.ID
		}
		for _, raw := range e.AllowedSenders {
			id, _ := strconv.ParseInt(raw, 10, 64)
			if id == m.From.ID {
				return e.ID
			}
		}
	}
	return ""
}

// dispatchBotMessage claims one eligible delivery before starting matching flows.
func (d *Driver) dispatchBotMessage(ctx context.Context, msg BotMessage, origin *Origin, deliveryKey string) error {
	d.mu.Lock()
	var subs []*subscription
	for sub := range d.subscribers {
		if sub.endpoint == msg.EndpointID && msg.SentAt.After(sub.armedAt) && sub.ctx.Err() == nil {
			subs = append(subs, sub)
		}
	}
	d.mu.Unlock()
	if len(subs) == 0 || ctx.Err() != nil {
		return nil
	}
	now := time.Now()
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(d.cfg.Service+":"+deliveryKey)))
	claimed, err := models.ClaimNotificationReceipt(ctx, d.ID(), digest, now, now.Add(24*time.Hour))
	if err != nil || !claimed {
		return err
	}
	for _, sub := range subs {
		if ctx.Err() == nil && sub.ctx.Err() == nil {
			sub.deliver(msg, origin)
		}
	}
	return nil
}
