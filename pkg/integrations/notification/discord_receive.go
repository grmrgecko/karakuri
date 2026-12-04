package notification

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/gorilla/websocket"
	"github.com/grmrgecko/karakuri/pkg/integrations"
)

// discordConsumers keeps one Gateway receiver per bot identity in this process.
var discordConsumers sync.Map

// receiveDiscord resolves the bot identity and supervises the Gateway session.
func (d *Driver) receiveDiscord(ctx context.Context) {
	session, err := discordgo.New("Bot " + d.cfg.Credentials["token"])
	if err != nil {
		d.receiveStatus(ctx, integrations.StateError, "Discord bot settings are invalid")
		return
	}
	session.LogLevel = -1
	session.Client = privateClient(ctx)
	session.ShouldReconnectOnError = false
	session.ShouldReconnectVoiceOnSessionError = false
	session.SyncEvents = true
	session.Identify.Intents = discordgo.IntentGuildMessages | discordgo.IntentDirectMessages
	if d.cfg.Credentials["receive_message_content"] == "true" {
		session.Identify.Intents |= discordgo.IntentMessageContent
	}

	var botID string
	for ctx.Err() == nil {
		me, err := session.User("@me", discordgo.WithContext(ctx), discordgo.WithRetryOnRatelimit(false), discordgo.WithRestRetries(0))
		if err == nil && me != nil && me.Bot && discordID(me.ID) {
			botID = me.ID
			break
		}
		if discordAuthError(err) || err == nil {
			d.receiveStatus(ctx, integrations.StateError, "Discord rejected the bot credentials")
			return
		}
		d.receiveStatus(ctx, integrations.StateError, "Could not authenticate with Discord")
		if !waitNotification(ctx, 5*time.Second) {
			return
		}
	}
	if ctx.Err() != nil {
		return
	}
	for {
		if _, taken := discordConsumers.LoadOrStore(botID, d); !taken {
			break
		}
		d.receiveStatus(ctx, integrations.StateError, "Another notification connection is receiving for this Discord bot")
		if !waitNotification(ctx, 5*time.Second) {
			return
		}
	}
	defer discordConsumers.CompareAndDelete(botID, d)
	d.runDiscordGateway(ctx, session, botID)
}

// discordAuthError classifies a Discord REST authentication rejection.
func discordAuthError(err error) bool {
	var restErr *discordgo.RESTError
	return errors.As(err, &restErr) && restErr.Response != nil &&
		(restErr.Response.StatusCode == http.StatusUnauthorized || restErr.Response.StatusCode == http.StatusForbidden)
}

// runDiscordGateway bounds queued messages and reconnects under the driver context.
func (d *Driver) runDiscordGateway(ctx context.Context, session *discordgo.Session, botID string) {
	messages := make(chan *discordgo.Message, 64)
	disconnect := make(chan struct{}, 1)
	session.AddHandler(func(_ *discordgo.Session, _ *discordgo.Disconnect) {
		select {
		case disconnect <- struct{}{}:
		default:
		}
	})
	session.AddHandler(func(_ *discordgo.Session, event *discordgo.MessageCreate) {
		select {
		case messages <- event.Message:
		default:
			d.receiveStatus(ctx, integrations.StateError, "Discord receiver queue is full")
		}
	})

	backoff := time.Second
	for ctx.Err() == nil {
		d.receiveStatus(ctx, integrations.StateConnecting, "")
		var socket net.Conn
		dialer := *websocket.DefaultDialer
		dialer.NetDialContext = func(dialCtx context.Context, network, address string) (net.Conn, error) {
			dialCtx, cancel := context.WithTimeout(dialCtx, 10*time.Second)
			defer cancel()
			stop := context.AfterFunc(ctx, cancel)
			defer stop()
			conn, err := (&net.Dialer{}).DialContext(dialCtx, network, address)
			if err == nil {
				if err = conn.SetDeadline(time.Now().Add(15 * time.Second)); err != nil {
					conn.Close()
					return nil, err
				}
				socket = conn
			}
			return conn, err
		}
		session.Dialer = &dialer
		err := session.Open()
		if err == nil {
			if socket != nil {
				_ = socket.SetDeadline(time.Time{})
			}
			d.receiveStatus(ctx, integrations.StateConnected, "")
			backoff = time.Second
			d.readDiscordEvents(ctx, botID, messages, disconnect)
			_ = session.Close()
		}
		// Close can enqueue a Disconnect event. Drain it before reconnecting.
		select {
		case <-disconnect:
		default:
		}
		if ctx.Err() != nil {
			return
		}
		d.receiveStatus(ctx, integrations.StateError, "Discord Gateway disconnected; check bot permissions and Message Content access")
		if !waitNotification(ctx, backoff) {
			return
		}
		backoff = min(backoff*2, time.Minute)
	}
}

// readDiscordEvents handles messages until the connection closes.
func (d *Driver) readDiscordEvents(ctx context.Context, botID string, messages <-chan *discordgo.Message, disconnect <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-disconnect:
			return
		case m := <-messages:
			if err := d.dispatchDiscord(ctx, botID, m); err != nil {
				d.receiveStatus(ctx, integrations.StateError, "Could not record the Discord delivery")
			} else {
				d.receiveStatus(ctx, integrations.StateConnected, "")
			}
		}
	}
}

// dispatchDiscord admits human-authored text from the exact approved channel and user.
func (d *Driver) dispatchDiscord(ctx context.Context, botID string, m *discordgo.Message) error {
	if m == nil || m.Author == nil || m.Author.Bot || m.Author.ID == botID || m.WebhookID != "" ||
		m.Content == "" || m.Timestamp.IsZero() || !discordID(m.ID) ||
		(m.Type != discordgo.MessageTypeDefault && m.Type != discordgo.MessageTypeReply) {
		return nil
	}
	for _, e := range d.cfg.Endpoints {
		if !e.Receive || m.ChannelID != e.Target || !slices.Contains(e.AllowedSenders, m.Author.ID) {
			continue
		}
		kind := "direct"
		if m.GuildID != "" {
			kind = "group"
		}
		origin := &Origin{driver: d}
		channelID, messageID := m.ChannelID, m.ID
		origin.reply = func(ctx context.Context, subject, text string) error {
			return d.replyDiscord(ctx, privateClient(ctx), channelID, messageID, oneBody(subject, text))
		}
		return d.dispatchBotMessage(ctx, BotMessage{Text: m.Content, Provider: "discord",
			ConnectionID: d.ID().String(), EndpointID: e.ID, MessageID: messageID,
			SentAt: m.Timestamp.UTC(), ConversationType: kind}, origin, botID+":"+messageID)
	}
	return nil
}

// replyDiscord targets the originating channel or thread and suppresses mentions.
func (d *Driver) replyDiscord(ctx context.Context, hc *http.Client, channelID, messageID, text string) error {
	session, err := discordgo.New("Bot " + d.cfg.Credentials["token"])
	if err != nil {
		return err
	}
	session.Client = hc
	failIfMissing := true
	_, err = session.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
		Content: text, Reference: &discordgo.MessageReference{MessageID: messageID, ChannelID: channelID, FailIfNotExists: &failIfMissing},
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
	}, discordgo.WithContext(ctx), discordgo.WithRetryOnRatelimit(false), discordgo.WithRestRetries(0))
	return err
}
