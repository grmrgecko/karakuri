package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/grmrgecko/karakuri/pkg/integrations"
	"golang.org/x/oauth2"
)

const (
	redditAPI             = "https://oauth.reddit.com"
	redditModmailPageSize = 25
)

// redditTransport stamps Reddit's required application user agent on every request.
type redditTransport struct {
	base http.RoundTripper
}

// RoundTrip adds Reddit's application user agent to OAuth and API requests.
func (r redditTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", "Karakuri:notifications:1.0")
	return r.base.RoundTrip(req)
}

var (
	modmailComponent = regexp.MustCompile(`^[A-Za-z0-9_-]{2,32}$`)
	modmailID        = regexp.MustCompile(`^[a-z0-9]{1,20}$`)
	modmailConsumers sync.Map
)

// redditConversation describes the provider's thread and participant activity timestamp.
type redditConversation struct {
	ID             string `json:"id"`
	Subject        string
	IsAuto         bool
	IsInternal     bool
	IsRepliable    bool
	LastUserUpdate time.Time `json:"lastUserUpdate"`
	Participant    redditModmailUser
	Owner          struct{ ID, Type, DisplayName string }
	ObjIDs         []struct{ ID, Key string }
}

// redditModmailUser carries the provider's authenticated username and account ID.
type redditModmailUser struct {
	ID        json.RawMessage
	Name      string
	IsMod     bool
	IsAdmin   bool
	IsDeleted bool
	IsHidden  bool
}

// redditModmailMessage is the public text and its author in a Modmail thread.
type redditModmailMessage struct {
	ID           string
	Author       redditModmailUser
	IsInternal   bool
	Date         time.Time
	BodyMarkdown string
}

// redditModmailThread contains the exact conversation and its replies.
type redditModmailThread struct {
	Conversation redditConversation
	Messages     map[string]redditModmailMessage
	User         redditModmailUser
}

// redditUserID normalizes numeric author IDs and fullname participant IDs.
func redditUserID(raw json.RawMessage) string {
	var value string
	if json.Unmarshal(raw, &value) == nil {
		if id, ok := strings.CutPrefix(value, "t2_"); ok && modmailID.MatchString(id) {
			return id
		}
		return ""
	}
	id, err := strconv.ParseUint(string(raw), 10, 64)
	if err != nil || id == 0 {
		return ""
	}
	return strconv.FormatUint(id, 36)
}

// participant resolves the participant of the returned thread.
func (t redditModmailThread) participant() redditModmailUser {
	if t.Conversation.Participant.Name != "" {
		return t.Conversation.Participant
	}
	return t.User
}

// redditModmailTarget parses an approved community and user.
func redditModmailTarget(target string) (community, user string, valid bool) {
	name, found := strings.CutPrefix(target, "modmail:")
	community, user, separated := strings.Cut(name, "/")
	return strings.ToLower(community), strings.ToLower(user), found && separated &&
		modmailComponent.MatchString(community) && modmailComponent.MatchString(user)
}

// redditModmailClient uses the approved moderator's renewable OAuth grant.
func redditModmailClient(ctx context.Context, hc *http.Client, credentials map[string]string) *http.Client {
	cfg := oauth2.Config{ClientID: credentials["client_id"], ClientSecret: credentials["client_secret"],
		Endpoint: oauth2.Endpoint{TokenURL: "https://www.reddit.com/api/v1/access_token", AuthStyle: oauth2.AuthStyleInHeader}}
	base := hc.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	oauthClient := *hc
	oauthClient.Transport = redditTransport{base: base}
	client := cfg.Client(context.WithValue(ctx, oauth2.HTTPClient, &oauthClient), &oauth2.Token{RefreshToken: credentials["modmail_refresh_token"]})
	client.Timeout, client.CheckRedirect = hc.Timeout, hc.CheckRedirect
	return client
}

// redditModmailRequest submits a single Modmail API request.
func redditModmailRequest(ctx context.Context, client *http.Client, path string, form url.Values, out any) error {
	var req *http.Request
	var err error
	if form == nil {
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, redditAPI+path, nil)
	} else {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, redditAPI+path, strings.NewReader(form.Encode()))
	}
	if err != nil {
		return err
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return chatJSON(client, req, out)
}

// receiveRedditModmail polls the configured moderator's community mail.
func (d *Driver) receiveRedditModmail(ctx context.Context) {
	client := redditModmailClient(ctx, privateClient(ctx), d.cfg.Credentials)
	mark := time.Now().UTC()
	var account struct {
		ID   string
		Name string
	}
	for ctx.Err() == nil {
		if err := redditModmailRequest(ctx, client, "/api/v1/me", nil, &account); err == nil &&
			modmailID.MatchString(account.ID) && modmailComponent.MatchString(account.Name) {
			break
		}
		d.receiveStatus(ctx, integrations.StateError, "Could not authenticate the Reddit moderator")
		if !waitNotification(ctx, 30*time.Second) {
			return
		}
	}
	if ctx.Err() != nil {
		return
	}
	for {
		if _, taken := modmailConsumers.LoadOrStore(account.ID, d); !taken {
			break
		}
		d.receiveStatus(ctx, integrations.StateError, "Another notification connection is receiving for this Reddit moderator")
		if !waitNotification(ctx, 10*time.Second) {
			return
		}
	}
	defer modmailConsumers.CompareAndDelete(account.ID, d)
	for ctx.Err() == nil {
		pollCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		next, overflow, err := d.pollRedditModmail(pollCtx, client, account.Name, mark)
		cancel()
		delay := 20 * time.Second
		switch {
		case err != nil:
			d.receiveStatus(ctx, integrations.StateError, "Could not sync Reddit Modmail")
			delay = max(30*time.Second, chatRetryDelay(err))
		case overflow:
			mark = next
			d.receiveStatus(ctx, integrations.StateError, "Reddit Modmail history exceeded the receiving batch limit")
		default:
			mark = next
			d.receiveStatus(ctx, integrations.StateConnected, "")
		}
		if !waitNotification(ctx, delay) {
			return
		}
	}
}

// pollRedditModmail reads recent approved conversations without marking them read.
func (d *Driver) pollRedditModmail(ctx context.Context, client *http.Client, self string, mark time.Time) (time.Time, bool, error) {
	endpoints := map[string]Endpoint{}
	var communities []string
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive {
			continue
		}
		community, user, _ := redditModmailTarget(endpoint.Target)
		if !slices.Contains(communities, community) {
			communities = append(communities, community)
		}
		endpoints[community+"/"+user] = endpoint
	}
	query := url.Values{"entity": {strings.Join(communities, ",")}, "limit": {strconv.Itoa(redditModmailPageSize)}, "state": {"all"}, "sort": {"user"}}
	var listing struct{ Conversations map[string]redditConversation }
	if err := redditModmailRequest(ctx, client, "/api/mod/conversations?"+query.Encode(), nil, &listing); err != nil {
		return mark, false, err
	}
	if len(listing.Conversations) > redditModmailPageSize {
		return mark, false, fmt.Errorf("invalid Reddit Modmail page")
	}
	var recent []redditConversation
	next := mark
	fullPageInWindow := len(listing.Conversations) == redditModmailPageSize
	for id, convo := range listing.Conversations {
		if convo.LastUserUpdate.Before(mark) {
			fullPageInWindow = false
			continue
		}
		if convo.LastUserUpdate.After(time.Now().Add(time.Minute)) {
			continue
		}
		if convo.LastUserUpdate.After(next) {
			next = convo.LastUserUpdate
		}
		community := strings.ToLower(convo.Owner.DisplayName)
		_, approved := endpoints[community+"/"+strings.ToLower(convo.Participant.Name)]
		if id != convo.ID || !modmailID.MatchString(id) || !slices.Contains(communities, community) ||
			(convo.Participant.Name != "" && !approved) {
			continue
		}
		recent = append(recent, convo)
	}
	slices.SortFunc(recent, func(a, b redditConversation) int { return b.LastUserUpdate.Compare(a.LastUserUpdate) })
	overflow := fullPageInWindow || len(recent) > 8
	for _, summary := range slices.Backward(recent[:min(8, len(recent))]) {
		conversation, err := getRedditModmail(ctx, client, summary.ID)
		if err != nil {
			return mark, false, err
		}
		source := conversation.Conversation
		source.Participant = conversation.participant()
		key := strings.ToLower(source.Owner.DisplayName + "/" + source.Participant.Name)
		endpoint, ok := endpoints[key]
		if !ok || source.ID != summary.ID || source.Owner.ID == "" || source.Owner.ID != summary.Owner.ID ||
			source.IsAuto || source.IsInternal || !source.IsRepliable || source.Owner.Type != "subreddit" {
			continue
		}
		for _, reference := range source.ObjIDs {
			message, ok := conversation.Messages[reference.ID]
			if reference.Key != "messages" || !ok || message.ID != reference.ID || message.Date.Before(mark) {
				continue
			}
			if err := d.dispatchRedditModmail(ctx, self, endpoint, source, message); err != nil {
				return mark, false, err
			}
		}
	}
	return next, overflow, nil
}

// getRedditModmail reads the original thread while preserving its read status.
func getRedditModmail(ctx context.Context, client *http.Client, id string) (redditModmailThread, error) {
	var result redditModmailThread
	err := redditModmailRequest(ctx, client, "/api/mod/conversations/"+id+"?markRead=false", nil, &result)
	return result, err
}

// dispatchRedditModmail admits only public messages authored by the approved participant.
func (d *Driver) dispatchRedditModmail(ctx context.Context, self string, endpoint Endpoint, conversation redditConversation, message redditModmailMessage) error {
	author := message.Author
	accountID := redditUserID(author.ID)
	if message.IsInternal || author.IsMod || author.IsAdmin || author.IsDeleted || author.IsHidden ||
		strings.EqualFold(author.Name, self) || !strings.EqualFold(author.Name, conversation.Participant.Name) ||
		accountID == "" || accountID != redditUserID(conversation.Participant.ID) || !modmailID.MatchString(message.ID) ||
		message.Date.IsZero() || message.BodyMarkdown == "" {
		return nil
	}
	origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
		client := redditModmailClient(ctx, privateClient(ctx), d.cfg.Credentials)
		return replyRedditModmail(ctx, client, conversation, oneBody(subject, text))
	}}
	return d.dispatchBotMessage(ctx, BotMessage{Text: message.BodyMarkdown, Subject: conversation.Subject, Provider: "reddit",
		ConnectionID: d.ID().String(), EndpointID: endpoint.ID, MessageID: message.ID, SentAt: message.Date.UTC(),
		ConversationType: "modmail"}, origin, conversation.ID+":"+message.ID)
}

// replyRedditModmail rechecks the counterpart and posts to the exact public conversation.
func replyRedditModmail(ctx context.Context, client *http.Client, origin redditConversation, text string) error {
	before, err := getRedditModmail(ctx, client, origin.ID)
	if err != nil {
		return err
	}
	current := before.Conversation
	participant := before.participant()
	if current.ID != origin.ID || current.Owner.ID != origin.Owner.ID ||
		redditUserID(participant.ID) != redditUserID(origin.Participant.ID) ||
		!current.IsRepliable || current.IsInternal || participant.IsDeleted {
		return fmt.Errorf("Reddit Modmail conversation changed")
	}
	var result redditModmailThread
	form := url.Values{"body": {text}, "isInternal": {"false"}, "isAuthorHidden": {"true"}}
	if err := redditModmailRequest(ctx, client, "/api/mod/conversations/"+origin.ID, form, &result); err != nil {
		return err
	}
	if result.Conversation.ID != origin.ID {
		return fmt.Errorf("Reddit did not accept the Modmail reply")
	}
	return nil
}

// sendRedditModmail starts a community conversation with the saved user.
func sendRedditModmail(ctx context.Context, client *http.Client, target, subject, text string) error {
	community, user, ok := redditModmailTarget(target)
	if !ok {
		return fmt.Errorf("invalid Reddit Modmail destination")
	}
	form := url.Values{"srName": {community}, "to": {user}, "subject": {subject}, "body": {text}, "isAuthorHidden": {"true"}}
	var result redditModmailThread
	if err := redditModmailRequest(ctx, client, "/api/mod/conversations", form, &result); err != nil {
		return err
	}
	if !modmailID.MatchString(result.Conversation.ID) {
		return fmt.Errorf("Reddit did not accept the Modmail conversation")
	}
	return nil
}
