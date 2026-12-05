package notification

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dghubble/oauth1"
	"github.com/grmrgecko/karakuri/pkg/integrations"
)

const xAPI = "https://api.x.com/2"

var (
	xUserID    = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
	xConsumers sync.Map
)

// xDirectMessage is the text and routing metadata returned by the DM events API.
type xDirectMessage struct {
	ID           string    `json:"id"`
	Type         string    `json:"event_type"`
	Sender       string    `json:"sender_id"`
	Conversation string    `json:"dm_conversation_id"`
	Text         string    `json:"text"`
	Created      time.Time `json:"created_at"`
}

// xDMClient uses the saved OAuth user credentials for X API v2.
func xDMClient(ctx context.Context, hc *http.Client, credentials map[string]string) *http.Client {
	cfg := oauth1.NewConfig(credentials["consumer_key"], credentials["consumer_secret"])
	token := oauth1.NewToken(credentials["access_token"], credentials["access_token_secret"])
	client := cfg.Client(context.WithValue(ctx, oauth1.HTTPClient, hc), token)
	client.Timeout, client.CheckRedirect = hc.Timeout, hc.CheckRedirect
	return client
}

// xDMTarget matches configured contact IDs and group conversation IDs.
func xDMTarget(value string) (target string, group, valid bool) {
	if id, ok := strings.CutPrefix(value, "group:"); ok {
		return id, true, xUserID.MatchString(id)
	}
	id, err := strconv.ParseUint(value, 10, 64)
	return strconv.FormatUint(id, 10), false, err == nil && id > 0
}

// receiveXDM synchronizes text events for the authenticated X account.
func (d *Driver) receiveXDM(ctx context.Context) {
	client := xDMClient(ctx, privateClient(ctx), d.cfg.Credentials)
	mark := time.Now()
	var account string
	for ctx.Err() == nil {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, xAPI+"/users/me", nil)
		if err != nil {
			return
		}
		var response struct{ Data struct{ ID string } }
		if err := chatJSON(client, req, &response); err == nil && xUserID.MatchString(response.Data.ID) {
			account = response.Data.ID
			break
		}
		d.receiveStatus(ctx, integrations.StateError, "Could not authenticate with the X DM API")
		if !waitNotification(ctx, time.Minute) {
			return
		}
	}
	if ctx.Err() != nil {
		return
	}
	for {
		if _, taken := xConsumers.LoadOrStore(account, d); !taken {
			break
		}
		d.receiveStatus(ctx, integrations.StateError, "Another notification connection is receiving for this X account")
		if !waitNotification(ctx, 10*time.Second) {
			return
		}
	}
	defer xConsumers.CompareAndDelete(account, d)
	for ctx.Err() == nil {
		pollCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		next, overflow, err := d.pollXDM(pollCtx, client, account, mark)
		cancel()
		delay := 90 * time.Second
		switch {
		case err != nil:
			d.receiveStatus(ctx, integrations.StateError, "Could not sync X direct messages")
			delay = max(2*time.Minute, chatRetryDelay(err))
		case overflow:
			mark = next
			d.receiveStatus(ctx, integrations.StateError, "X direct-message history exceeded the receiving batch limit")
		default:
			mark = next
			d.receiveStatus(ctx, integrations.StateConnected, "")
		}
		if !waitNotification(ctx, delay) {
			return
		}
	}
}

// pollXDM bounds the API's reverse-chronological history and keeps equal-time deliveries eligible.
func (d *Driver) pollXDM(ctx context.Context, client *http.Client, account string, watermark time.Time) (time.Time, bool, error) {
	query := url.Values{
		"event_types": {"MessageCreate"}, "max_results": {"25"}, "expansions": {"sender_id"},
		"dm_event.fields": {"created_at,dm_conversation_id,event_type,id,text"},
	}
	var events []xDirectMessage
	overflow := true
	for i := 0; i < 3; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, xAPI+"/dm_events?"+query.Encode(), nil)
		if err != nil {
			return watermark, false, err
		}
		var result struct {
			Data []xDirectMessage
			Meta struct {
				Next string `json:"next_token"`
			}
		}
		if err := chatJSON(client, req, &result); err != nil {
			return watermark, false, err
		}
		if len(result.Data) > 25 || len(result.Meta.Next) > 512 {
			return watermark, false, fmt.Errorf("invalid X inbox page")
		}
		for _, event := range result.Data {
			if event.Created.IsZero() {
				continue
			}
			if event.Created.Before(watermark) {
				overflow = false
				break
			}
			events = append(events, event)
		}
		if !overflow || result.Meta.Next == "" {
			overflow = false
			break
		}
		if result.Meta.Next == query.Get("pagination_token") {
			return watermark, false, fmt.Errorf("X inbox pagination stalled")
		}
		query.Set("pagination_token", result.Meta.Next)
	}
	slices.SortStableFunc(events, func(a, b xDirectMessage) int { return a.Created.Compare(b.Created) })
	next := watermark
	for _, event := range events {
		if err := d.dispatchXDM(ctx, account, event); err != nil {
			return watermark, false, err
		}
		if event.Created.After(next) {
			next = event.Created
		}
	}
	return next, overflow, nil
}

// dispatchXDM matches an approved direct message or group sender.
func (d *Driver) dispatchXDM(ctx context.Context, account string, event xDirectMessage) error {
	if event.Type != "MessageCreate" || !xUserID.MatchString(event.Sender) || event.Sender == account ||
		!xUserID.MatchString(event.ID) || event.Text == "" || event.Created.IsZero() {
		return nil
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive {
			continue
		}
		target, group, _ := xDMTarget(endpoint.Target)
		kind := "direct"
		if group {
			if event.Conversation != target || !slices.Contains(endpoint.AllowedSenders, event.Sender) {
				continue
			}
			kind = "group"
		} else if target != event.Sender ||
			(event.Conversation != account+"-"+target && event.Conversation != target+"-"+account) {
			continue
		}
		origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
			client := xDMClient(ctx, privateClient(ctx), d.cfg.Credentials)
			return sendXDM(ctx, client, event.Conversation, false, oneBody(subject, text))
		}}
		return d.dispatchBotMessage(ctx, BotMessage{Text: event.Text, Provider: "twitter", ConnectionID: d.ID().String(),
			EndpointID: endpoint.ID, MessageID: event.ID, SentAt: event.Created.UTC(), ConversationType: kind}, origin, account+":"+event.ID)
	}
	return nil
}

// sendXDM uses the X v2 endpoint for an existing conversation or one approved contact.
func sendXDM(ctx context.Context, client *http.Client, id string, contact bool, text string) error {
	path := xAPI + "/dm_conversations/"
	if contact {
		path += "with/"
	}
	req, err := jsonRequest(ctx, http.MethodPost, path+url.PathEscape(id)+"/messages", map[string]string{"text": text})
	if err != nil {
		return err
	}
	var result struct {
		Data struct {
			Event        string `json:"dm_event_id"`
			Conversation string `json:"dm_conversation_id"`
		}
	}
	if err := chatJSON(client, req, &result); err != nil {
		return err
	}
	if !xUserID.MatchString(result.Data.Event) || (!contact && result.Data.Conversation != id) {
		return fmt.Errorf("X did not accept the DM")
	}
	return nil
}
