package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/grmrgecko/karakuri/pkg/integrations"
)

// mattermostPost holds the fields used by the posted event and reply routing.
type mattermostPost struct {
	ID        string                     `json:"id"`
	ChannelID string                     `json:"channel_id"`
	UserID    string                     `json:"user_id"`
	RootID    string                     `json:"root_id"`
	Message   string                     `json:"message"`
	Type      string                     `json:"type"`
	CreatedAt int64                      `json:"create_at"`
	Props     map[string]json.RawMessage `json:"props"`
}

// receiveMattermost obtains the account bound to the saved token, then listens.
func (d *Driver) receiveMattermost(ctx context.Context) {
	hc := privateClient(ctx)
	base := strings.TrimRight(d.cfg.Credentials["server_url"], "/")
	token := d.cfg.Credentials["token"]
	backoff := time.Second
	for ctx.Err() == nil {
		account, err := mattermostAccount(ctx, hc, base, token)
		if err == nil {
			err = d.listenMattermost(ctx, base, token, account)
		}
		if ctx.Err() != nil {
			return
		}
		var refused *chatHTTPError
		if errors.As(err, &refused) && (refused.code == http.StatusUnauthorized || refused.code == http.StatusForbidden) {
			d.receiveStatus(ctx, integrations.StateError, "Mattermost rejected the bot token or its permissions")
			return
		}
		d.receiveStatus(ctx, integrations.StateError, "Mattermost message connection disconnected")
		if !waitNotification(ctx, max(chatRetryDelay(err), backoff)) {
			return
		}
		backoff = min(backoff*2, time.Minute)
	}
}

// mattermostAccount resolves the identity of the WebSocket token.
func mattermostAccount(ctx context.Context, hc *http.Client, base, token string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v4/users/me", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	var reply struct {
		ID string `json:"id"`
	}
	if err := chatJSON(hc, req, &reply); err != nil {
		return "", err
	}
	if !chatServiceID.MatchString(reply.ID) {
		return "", fmt.Errorf("Mattermost response has no account")
	}
	return reply.ID, nil
}

// listenMattermost reads posted events over the authorized WebSocket.
func (d *Driver) listenMattermost(ctx context.Context, base, token, account string) error {
	header := make(http.Header)
	header.Set("Authorization", "Bearer "+token)
	dialCtx, cancelDial := context.WithTimeout(ctx, 10*time.Second)
	conn, response, err := websocket.Dial(dialCtx, base+"/api/v4/websocket", &websocket.DialOptions{
		HTTPClient: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		HTTPHeader: header,
	})
	cancelDial()
	if err != nil {
		if response != nil && response.StatusCode != http.StatusSwitchingProtocols {
			return &chatHTTPError{code: response.StatusCode}
		}
		return err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)
	session, cancelSession := context.WithCancel(ctx)
	defer cancelSession()
	go keepMattermostAlive(session, cancelSession, conn)

	ready := false
	for session.Err() == nil {
		var message struct {
			Event string `json:"event"`
			Data  struct {
				Post        string `json:"post"`
				ChannelType string `json:"channel_type"`
			} `json:"data"`
		}
		readCtx := session
		stop := func() {}
		if !ready {
			readCtx, stop = context.WithTimeout(session, 15*time.Second)
		}
		err := wsjson.Read(readCtx, conn, &message)
		stop()
		if err != nil {
			return err
		}
		switch message.Event {
		case "hello":
			ready = true
			d.receiveStatus(ctx, integrations.StateConnected, "")
		case "posted":
			if !ready {
				continue
			}
			var post mattermostPost
			if json.Unmarshal([]byte(message.Data.Post), &post) != nil {
				continue
			}
			if err := d.dispatchMattermost(session, account, message.Data.ChannelType, post); err != nil {
				d.receiveStatus(ctx, integrations.StateError, "Could not record the Mattermost delivery")
			} else {
				d.receiveStatus(ctx, integrations.StateConnected, "")
			}
		}
	}
	return session.Err()
}

// keepMattermostAlive reconnects if the socket stops answering WebSocket pings.
func keepMattermostAlive(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn) {
	ticks := time.NewTicker(30 * time.Second)
	defer ticks.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks.C:
			ping, stop := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Ping(ping)
			stop()
			if err != nil {
				cancel()
				return
			}
		}
	}
}

// dispatchMattermost starts runs only for approved user posts in the exact channel.
func (d *Driver) dispatchMattermost(ctx context.Context, account, channelType string, post mattermostPost) error {
	if post.UserID == account || post.Message == "" || post.Type != "" || post.CreatedAt <= 0 ||
		!chatServiceID.MatchString(post.ID) || len(post.Props["from_webhook"]) != 0 {
		return nil
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || endpoint.Target != post.ChannelID || !slices.Contains(endpoint.AllowedSenders, post.UserID) {
			continue
		}
		root := post.RootID
		if root == "" {
			root = post.ID
		}
		if !chatServiceID.MatchString(root) {
			return nil
		}
		kind := "group"
		if channelType == "D" {
			kind = "direct"
		}
		origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
			return d.replyMattermost(ctx, privateClient(ctx), post.ChannelID, root, oneBody(subject, text))
		}}
		return d.dispatchBotMessage(ctx, BotMessage{Text: post.Message, Provider: "mattermost", ConnectionID: d.ID().String(),
			EndpointID: endpoint.ID, MessageID: post.ID, SentAt: time.UnixMilli(post.CreatedAt).UTC(), ConversationType: kind},
			origin, account+":"+post.ID)
	}
	return nil
}

// replyMattermost posts under the accepted thread root and channel.
func (d *Driver) replyMattermost(ctx context.Context, hc *http.Client, channel, root, text string) error {
	base := strings.TrimRight(d.cfg.Credentials["server_url"], "/")
	req, err := jsonRequest(ctx, http.MethodPost, base+"/api/v4/posts",
		map[string]string{"channel_id": channel, "root_id": root, "message": text})
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+d.cfg.Credentials["token"])
	var reply struct {
		ID string `json:"id"`
	}
	if err := chatJSON(hc, req, &reply); err != nil {
		return err
	}
	if reply.ID == "" {
		return fmt.Errorf("Mattermost did not accept the reply")
	}
	return nil
}
