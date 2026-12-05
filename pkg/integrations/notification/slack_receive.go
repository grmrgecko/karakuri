package notification

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/grmrgecko/karakuri/pkg/integrations"
	"github.com/slack-go/slack"
	"github.com/slack-go/slack/socketmode"
)

var (
	slackConsumers      sync.Map
	errSlackAppMismatch = errors.New("Slack Socket Mode app does not match settings")
	slackChannelID      = regexp.MustCompile(`^[CDG][A-Z0-9]{1,31}$`)
	slackUserID         = regexp.MustCompile(`^[UW][A-Z0-9]{1,31}$`)
	slackAppID          = regexp.MustCompile(`^A[A-Z0-9]{1,31}$`)
)

// receiveSlack authenticates the bot installation and supervises Socket Mode.
func (d *Driver) receiveSlack(ctx context.Context) {
	cred := d.cfg.Credentials
	client := slack.New(cred["api_token"], slack.OptionAppLevelToken(cred["app_token"]), slack.OptionHTTPClient(privateClient(ctx)))
	var auth *slack.AuthTestResponse
	for ctx.Err() == nil {
		result, err := client.AuthTestContext(ctx)
		if err == nil && result != nil && result.TeamID != "" && result.BotID != "" && slackUserID.MatchString(result.UserID) {
			auth = result
			break
		}
		if err == nil || slackReceiverAuthError(err) {
			d.receiveStatus(ctx, integrations.StateError, "Slack receiving requires an authorized workspace bot token")
			return
		}
		d.receiveStatus(ctx, integrations.StateError, "Could not authenticate with Slack")
		if !waitNotification(ctx, slackRetryDelay(err, 5*time.Second)) {
			return
		}
	}
	if auth == nil {
		return
	}
	key := cred["app_id"]
	for ctx.Err() == nil {
		if _, taken := slackConsumers.LoadOrStore(key, d); !taken {
			defer slackConsumers.CompareAndDelete(key, d)
			break
		}
		d.receiveStatus(ctx, integrations.StateError, "Another notification connection is receiving for this Slack app")
		if !waitNotification(ctx, 5*time.Second) {
			return
		}
	}
	delay := time.Second
	for ctx.Err() == nil {
		d.receiveStatus(ctx, integrations.StateConnecting, "")
		err := d.runSlackSocket(ctx, socketmode.New(client), auth)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errSlackAppMismatch) {
			d.receiveStatus(ctx, integrations.StateError, errSlackAppMismatch.Error())
			return
		}
		if slackReceiverAuthError(err) {
			d.receiveStatus(ctx, integrations.StateError, "Slack rejected the Socket Mode app token or its permissions")
			return
		}
		d.receiveStatus(ctx, integrations.StateError, "Slack Socket Mode disconnected")
		if !waitNotification(ctx, slackRetryDelay(err, delay)) {
			return
		}
		delay = min(delay*2, time.Minute)
	}
}

// slackReceiverAuthError identifies rejected tokens and unsupported app setup.
func slackReceiverAuthError(err error) bool {
	var e slack.SlackErrorResponse
	if !errors.As(err, &e) {
		return false
	}
	switch e.Err {
	case "invalid_auth", "not_authed", "token_revoked", "account_inactive", "not_allowed_token_type", "missing_scope":
		return true
	default:
		return false
	}
}

// slackRetryDelay honors Slack's Retry-After without holding a worker slot.
func slackRetryDelay(err error, fallback time.Duration) time.Duration {
	var limited *slack.RateLimitedError
	if errors.As(err, &limited) {
		return max(fallback, min(limited.RetryAfter, 24*time.Hour))
	}
	return fallback
}

// runSlackSocket acknowledges an envelope after making its admission decision.
func (d *Driver) runSlackSocket(ctx context.Context, client *socketmode.Client, auth *slack.AuthTestResponse) error {
	socketCtx, cancelSocket := context.WithCancel(ctx)
	defer cancelSocket()
	done := make(chan error, 1)
	go func() { done <- client.RunContext(socketCtx) }()
	verified := false
	for {
		select {
		case err := <-done:
			return err
		case incoming := <-client.Events:
			switch incoming.Type {
			case socketmode.EventTypeConnected:
				verified = false
				d.receiveStatus(ctx, integrations.StateConnecting, "")
			case socketmode.EventTypeHello:
				if incoming.Request == nil || incoming.Request.ConnectionInfo.AppID != d.cfg.Credentials["app_id"] {
					cancelSocket()
					<-done
					return errSlackAppMismatch
				}
				verified = true
				d.receiveStatus(ctx, integrations.StateConnected, "")
			case socketmode.EventTypeDisconnect, socketmode.EventTypeConnectionError, socketmode.EventTypeIncomingError:
				d.receiveStatus(ctx, integrations.StateError, "Slack Socket Mode connection error")
			case socketmode.EventTypeEventsAPI:
				if incoming.Request == nil || !verified {
					continue
				}
				eventCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
				err := d.dispatchSlack(eventCtx, auth, incoming.Request.Payload)
				if err == nil {
					err = client.AckCtx(eventCtx, incoming.Request.EnvelopeID, nil)
				}
				cancel()
				if err != nil {
					d.receiveStatus(ctx, integrations.StateError, "Could not accept the Slack delivery")
				} else {
					d.receiveStatus(ctx, integrations.StateConnected, "")
				}
			default:
				if incoming.Request != nil && incoming.Request.EnvelopeID != "" {
					ackCtx, cancel := context.WithTimeout(ctx, time.Second)
					_ = client.AckCtx(ackCtx, incoming.Request.EnvelopeID, nil)
					cancel()
				}
			}
		}
	}
}

// dispatchSlack matches the app installation, channel and approved author.
func (d *Driver) dispatchSlack(ctx context.Context, auth *slack.AuthTestResponse, raw json.RawMessage) error {
	var envelope struct {
		AppID          string `json:"api_app_id"`
		TeamID         string `json:"team_id"`
		Type           string `json:"type"`
		Authorizations []struct {
			Team string `json:"team_id"`
			User string `json:"user_id"`
			Bot  bool   `json:"is_bot"`
		} `json:"authorizations"`
		Event struct {
			Type        string `json:"type"`
			Subtype     string `json:"subtype"`
			Channel     string `json:"channel"`
			ChannelType string `json:"channel_type"`
			User        string `json:"user"`
			BotID       string `json:"bot_id"`
			Text        string `json:"text"`
			Timestamp   string `json:"ts"`
			Thread      string `json:"thread_ts"`
		} `json:"event"`
	}
	if json.Unmarshal(raw, &envelope) != nil || envelope.Type != "event_callback" ||
		envelope.AppID != d.cfg.Credentials["app_id"] || envelope.TeamID != auth.TeamID {
		return nil
	}
	authorized := false
	for _, a := range envelope.Authorizations {
		if a.Bot && a.Team == auth.TeamID && a.User == auth.UserID {
			authorized = true
			break
		}
	}
	e := envelope.Event
	if !authorized || (e.Type != "message" && e.Type != "app_mention") || e.Subtype != "" ||
		e.Text == "" || e.BotID != "" || e.User == auth.UserID {
		return nil
	}
	sentAt, ok := slackTimestamp(e.Timestamp)
	if !ok {
		return nil
	}
	thread := e.Thread
	if thread == "" {
		thread = e.Timestamp
	}
	if _, ok := slackTimestamp(thread); !ok {
		return nil
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || endpoint.Target != e.Channel || !slices.Contains(endpoint.AllowedSenders, e.User) {
			continue
		}
		kind := "group"
		if e.ChannelType == "im" || strings.HasPrefix(e.Channel, "D") {
			kind = "direct"
		}
		origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
			return d.replySlack(ctx, privateClient(ctx), e.Channel, thread, oneBody(subject, text))
		}}
		// One Slack message can produce both message and app_mention callbacks.
		key := auth.TeamID + ":" + e.Channel + ":" + e.Timestamp
		return d.dispatchBotMessage(ctx, BotMessage{Text: e.Text, Provider: "slack", ConnectionID: d.ID().String(),
			EndpointID: endpoint.ID, MessageID: e.Timestamp, SentAt: sentAt, ConversationType: kind}, origin, key)
	}
	return nil
}

// slackTimestamp parses the provider's exact seconds and microseconds.
func slackTimestamp(raw string) (time.Time, bool) {
	sec, micros, ok := strings.Cut(raw, ".")
	seconds, err := strconv.ParseInt(sec, 10, 64)
	if !ok || err != nil || seconds <= 0 || strconv.FormatInt(seconds, 10) != sec || len(micros) != 6 {
		return time.Time{}, false
	}
	fraction, err := strconv.ParseUint(micros, 10, 20)
	if err != nil || fraction >= 1000000 {
		return time.Time{}, false
	}
	return time.Unix(seconds, int64(fraction)*1000).UTC(), true
}

// replySlack posts only to the accepted channel and thread.
func (d *Driver) replySlack(ctx context.Context, hc *http.Client, channel, thread, text string) error {
	client := slack.New(d.cfg.Credentials["api_token"], slack.OptionHTTPClient(hc))
	_, _, err := client.PostMessageContext(ctx, channel, slack.MsgOptionTS(thread),
		slack.MsgOptionText(text, true), slack.MsgOptionDisableMarkdown(),
		slack.MsgOptionDisableLinkUnfurl(), slack.MsgOptionDisableMediaUnfurl())
	return err
}
