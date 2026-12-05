package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	chat "google.golang.org/api/chat/v1"
	"google.golang.org/api/idtoken"
	"google.golang.org/api/option"
)

var (
	googleChatUserID    = regexp.MustCompile(`^users/[0-9]{1,40}$`)
	googleChatMessageID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)
	googleChatValidator = sync.OnceValues(func() (*idtoken.Validator, error) {
		ctx := context.Background()
		return idtoken.NewValidator(ctx, option.WithHTTPClient(privateClient(ctx)))
	})
)

// receiveGoogleChatCallback authenticates the Chat app's interaction endpoint.
func (d *Driver) receiveGoogleChatCallback(ctx context.Context, body []byte, auth string) error {
	audience := d.cfg.Credentials["receive_url"]
	if !strings.HasSuffix(audience, CallbackPath+d.ID().String()) {
		return errCallbackSignature
	}
	token, ok := strings.CutPrefix(auth, "Bearer ")
	if !ok || len(token) == 0 || len(token) > 8192 {
		return errCallbackSignature
	}
	validator, err := googleChatValidator()
	if err != nil {
		return err
	}
	payload, err := validator.Validate(ctx, token, audience)
	if err != nil || !googleChatClaimsMatch(payload) {
		return errCallbackSignature
	}
	return d.dispatchGoogleChat(ctx, body)
}

// googleChatClaimsMatch checks the Google issuer and verified Chat service account.
func googleChatClaimsMatch(payload *idtoken.Payload) bool {
	return payload != nil && (payload.Issuer == "https://accounts.google.com" || payload.Issuer == "accounts.google.com") &&
		payload.Claims["email"] == "chat@system.gserviceaccount.com" && payload.Claims["email_verified"] == true
}

// dispatchGoogleChat checks the approved space and user before starting a flow.
func (d *Driver) dispatchGoogleChat(ctx context.Context, body []byte) error {
	var event struct {
		Type    string        `json:"type"`
		Space   *chat.Space   `json:"space"`
		User    *chat.User    `json:"user"`
		Message *chat.Message `json:"message"`
	}
	if json.Unmarshal(body, &event) != nil {
		return errCallbackPayload
	}
	if event.Type != "MESSAGE" || event.Space == nil || event.Message == nil || event.User == nil {
		return nil
	}
	space, message, user := event.Space, event.Message, event.User
	if message.Sender == nil || message.Sender.Type != "HUMAN" || message.Sender.Name != user.Name ||
		!googleChatUserID.MatchString(user.Name) || (message.Space != nil && message.Space.Name != space.Name) {
		return nil
	}
	kind := "group"
	switch {
	case space.SpaceType == "DIRECT_MESSAGE" || space.Type == "DM":
		kind = "direct"
	case space.SpaceType == "SPACE" || space.SpaceType == "GROUP_CHAT" || space.Type == "ROOM":
	default:
		return nil
	}
	id, ok := strings.CutPrefix(message.Name, space.Name+"/messages/")
	sentAt, err := time.Parse(time.RFC3339Nano, message.CreateTime)
	if !ok || !googleChatMessageID.MatchString(id) || err != nil || message.Text == "" {
		return nil
	}
	thread := ""
	if message.Thread != nil {
		thread = message.Thread.Name
		threadID, ok := strings.CutPrefix(thread, space.Name+"/threads/")
		if !ok || !chatServiceID.MatchString(threadID) {
			return nil
		}
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || space.Name != "spaces/"+endpoint.Target || !slices.Contains(endpoint.AllowedSenders, user.Name) {
			continue
		}
		origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
			svc, err := newGoogleChatService(ctx, privateClient(ctx), d.cfg.Credentials["credentials_json"])
			if err != nil {
				return err
			}
			return replyGoogleChat(ctx, svc, space.Name, thread, oneBody(subject, text))
		}}
		return d.dispatchBotMessage(ctx, BotMessage{Text: message.Text, Provider: "googlechat",
			ConnectionID: d.ID().String(), EndpointID: endpoint.ID, MessageID: id,
			SentAt: sentAt.UTC(), ConversationType: kind}, origin, space.Name+":"+id)
	}
	return nil
}

// newGoogleChatService configures the Chat API with the saved app's credentials.
func newGoogleChatService(ctx context.Context, hc *http.Client, credentials string) (*chat.Service, error) {
	client, err := authenticatedGoogleClient(ctx, hc, []byte(credentials), "https://www.googleapis.com/auth/chat.bot")
	if err != nil {
		return nil, err
	}
	return chat.NewService(ctx, option.WithHTTPClient(client))
}

// replyGoogleChat sends to the source space and requires its thread when supplied.
func replyGoogleChat(ctx context.Context, svc *chat.Service, space, thread, text string) error {
	message := &chat.Message{Text: text}
	if thread != "" {
		message.Thread = &chat.Thread{Name: thread}
	}
	request := svc.Spaces.Messages.Create(space, message).Context(ctx)
	if thread != "" {
		request.MessageReplyOption("REPLY_MESSAGE_OR_FAIL")
	}
	result, err := request.Do()
	if err != nil {
		return err
	}
	if result == nil || !strings.HasPrefix(result.Name, space+"/messages/") {
		return fmt.Errorf("Google Chat did not accept the reply")
	}
	return nil
}
