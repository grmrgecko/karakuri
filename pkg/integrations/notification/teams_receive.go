package notification

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

const (
	teamsIssuer   = "https://api.botframework.com"
	teamsMetadata = "https://login.botframework.com/v1/.well-known/openidconfiguration"
	teamsKeysURL  = "https://login.botframework.com/v1/.well-known/keys"
)

var (
	teamsConversationID = regexp.MustCompile(`^[A-Za-z0-9!:@._=-]{1,250}$`)
	teamsActivityID     = regexp.MustCompile(`^[A-Za-z0-9_:=.-]{1,128}$`)
	teamsSigningKeys    struct {
		sync.Mutex
		byID      map[string]*rsa.PublicKey
		checked   time.Time
		refreshed time.Time
	}
)

// teamsActivity describes the trusted fields available in a Teams message.
type teamsActivity struct {
	ID         string
	Type       string
	ChannelID  string `json:"channelId"`
	ServiceURL string `json:"serviceUrl"`
	Timestamp  time.Time
	Text       string
	From       struct {
		ID    string
		AADID string `json:"aadObjectId"`
		Role  string
	}
	Recipient    struct{ ID string }
	Conversation struct {
		ID     string
		Type   string `json:"conversationType"`
		Tenant string `json:"tenantId"`
	}
	ChannelData struct{ Tenant struct{ ID string } }
	Entities    []struct {
		Type      string
		Mentioned struct{ ID string }
	}
}

// teamsClaims includes the Bot Connector's signed service URL binding.
type teamsClaims struct {
	jwt.RegisteredClaims
	ServiceURL string `json:"serviceurl"`
}

// teamsGUID accepts the canonical Entra object ID representation.
func teamsGUID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && id.String() == value
}

// teamsServiceURL accepts the public cloud's HTTPS Bot Connector message endpoint.
func teamsServiceURL(value string) bool {
	address, err := url.Parse(value)
	if err != nil || address.Scheme != "https" || address.User != nil || address.Port() != "" ||
		address.RawQuery != "" || address.ForceQuery || address.Fragment != "" || address.EscapedPath() != address.Path {
		return false
	}
	if address.Host == "smba.trafficmanager.net" {
		return true
	}
	return address.Host == "amer.botapi.skype.com" || address.Host == "emea.botapi.skype.com" || address.Host == "apac.botapi.skype.com"
}

// receiveTeamsCallback verifies the Bot Connector JWT before inspecting message routing.
func (d *Driver) receiveTeamsCallback(ctx context.Context, body []byte, authorization string) error {
	var activity teamsActivity
	if json.Unmarshal(body, &activity) != nil {
		return errCallbackPayload
	}
	token, ok := strings.CutPrefix(authorization, "Bearer ")
	if !ok || len(token) == 0 || len(token) > 16384 {
		return errCallbackSignature
	}
	if err := verifyTeamsJWT(token, d.cfg.Credentials["app_id"], activity.ServiceURL,
		func(token *jwt.Token) (any, error) {
			kid, _ := token.Header["kid"].(string)
			if kid == "" || len(kid) > 128 {
				return nil, errCallbackSignature
			}
			return teamsKey(ctx, privateClient(ctx), kid)
		}); err != nil {
		return errCallbackSignature
	}
	return d.dispatchTeams(ctx, activity)
}

// verifyTeamsJWT requires the published issuer, bot audience and signed service URL.
func verifyTeamsJWT(token, app, serviceURL string, key jwt.Keyfunc) error {
	var claims teamsClaims
	_, err := jwt.ParseWithClaims(token, &claims, key,
		jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer(teamsIssuer),
		jwt.WithAudience(app), jwt.WithExpirationRequired(), jwt.WithLeeway(5*time.Minute))
	if err != nil || claims.NotBefore == nil || claims.ServiceURL != serviceURL || !teamsServiceURL(serviceURL) {
		return errCallbackSignature
	}
	return nil
}

// teamsKey caches the published Microsoft keys endorsed for the Teams channel.
func teamsKey(ctx context.Context, hc *http.Client, kid string) (*rsa.PublicKey, error) {
	teamsSigningKeys.Lock()
	defer teamsSigningKeys.Unlock()
	// Use cached keys during the refresh interval and retry throttle.
	key := teamsSigningKeys.byID[kid]
	age := time.Since(teamsSigningKeys.checked)
	if key != nil && (time.Since(teamsSigningKeys.refreshed) < 6*time.Hour || age < time.Minute) {
		return key, nil
	}
	if age < time.Minute {
		return nil, errCallbackSignature
	}
	// Replace the cache after successful discovery.
	teamsSigningKeys.checked = time.Now()
	keys, err := fetchTeamsKeys(ctx, hc)
	if err != nil {
		if key != nil {
			return key, nil
		}
		return nil, err
	}
	teamsSigningKeys.byID = keys
	teamsSigningKeys.refreshed = teamsSigningKeys.checked
	if key = keys[kid]; key == nil {
		return nil, errCallbackSignature
	}
	return key, nil
}

// fetchTeamsKeys checks Microsoft's discovery document and extracts endorsed RSA keys.
func fetchTeamsKeys(ctx context.Context, hc *http.Client) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, teamsMetadata, nil)
	if err != nil {
		return nil, err
	}
	var metadata struct {
		Issuer     string
		Keys       string   `json:"jwks_uri"`
		Algorithms []string `json:"id_token_signing_alg_values_supported"`
	}
	if err := chatJSON(hc, req, &metadata); err != nil {
		return nil, err
	}
	if metadata.Issuer != teamsIssuer || metadata.Keys != teamsKeysURL || !slices.Contains(metadata.Algorithms, "RS256") {
		return nil, fmt.Errorf("Teams OIDC metadata did not match the connector")
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, teamsKeysURL, nil)
	if err != nil {
		return nil, err
	}
	var result struct {
		Keys []struct {
			KID          string
			KTY          string
			N            string
			E            string
			Endorsements []string
		}
	}
	if err := chatJSON(hc, req, &result); err != nil {
		return nil, err
	}
	keys := map[string]*rsa.PublicKey{}
	for _, item := range result.Keys {
		if item.KID == "" || item.KTY != "RSA" || !slices.Contains(item.Endorsements, "msteams") {
			continue
		}
		n, nErr := base64.RawURLEncoding.DecodeString(item.N)
		e, eErr := base64.RawURLEncoding.DecodeString(item.E)
		if nErr != nil || eErr != nil || len(n) < 256 || len(n) > 1024 || len(e) == 0 || len(e) > 4 {
			continue
		}
		exponent := new(big.Int).SetBytes(e).Int64()
		if exponent < 3 || exponent > 1<<31-1 || exponent%2 == 0 {
			continue
		}
		keys[item.KID] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(exponent)}
	}
	return keys, nil
}

// dispatchTeams checks tenant, recipient, allowed sender and channel addressing.
func (d *Driver) dispatchTeams(ctx context.Context, activity teamsActivity) error {
	tenant := d.cfg.Credentials["tenant_id"]
	activityTenant := activity.ChannelData.Tenant.ID
	if activityTenant == "" {
		activityTenant = activity.Conversation.Tenant
	}
	if activity.Type != "message" || activity.ChannelID != "msteams" ||
		activity.ServiceURL != d.cfg.Credentials["service_url"] ||
		activityTenant != tenant ||
		(activity.Conversation.Tenant != "" && activity.Conversation.Tenant != tenant) ||
		activity.Recipient.ID != "28:"+d.cfg.Credentials["app_id"] || activity.From.ID == activity.Recipient.ID ||
		(activity.From.Role != "" && activity.From.Role != "user") || !teamsGUID(activity.From.AADID) ||
		!teamsActivityID.MatchString(activity.ID) || activity.Timestamp.IsZero() || strings.TrimSpace(activity.Text) == "" {
		return nil
	}
	baseID, thread, hasThread := strings.Cut(activity.Conversation.ID, ";messageid=")
	if !teamsConversationID.MatchString(baseID) || (hasThread && !teamsActivityID.MatchString(thread)) {
		return nil
	}
	kind := "group"
	switch activity.Conversation.Type {
	case "personal":
		kind = "direct"
	case "channel", "groupChat":
		mentioned := false
		for _, entity := range activity.Entities {
			if entity.Type == "mention" && entity.Mentioned.ID == activity.Recipient.ID {
				mentioned = true
				break
			}
		}
		if !mentioned {
			return nil
		}
	default:
		return nil
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || endpoint.Target != baseID || !slices.Contains(endpoint.AllowedSenders, activity.From.AADID) {
			continue
		}
		origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
			return sendTeamsActivity(ctx, privateClient(ctx), d.cfg.Credentials, activity.Conversation.ID, activity.ID, oneBody(subject, text))
		}}
		return d.dispatchBotMessage(ctx, BotMessage{Text: activity.Text, Provider: "msteams", ConnectionID: d.ID().String(),
			EndpointID: endpoint.ID, MessageID: activity.ID, SentAt: activity.Timestamp.UTC(), ConversationType: kind}, origin,
			tenant+":"+activity.Conversation.ID+":"+activity.ID)
	}
	return nil
}

// sendTeamsActivity sends text to a configured Teams conversation or replies to its source activity.
func sendTeamsActivity(ctx context.Context, hc *http.Client, credentials map[string]string, conversation, replyID, text string) error {
	auth := clientcredentials.Config{ClientID: credentials["app_id"], ClientSecret: credentials["app_secret"],
		TokenURL: "https://login.microsoftonline.com/" + credentials["tenant_id"] + "/oauth2/v2.0/token",
		Scopes:   []string{teamsIssuer + "/.default"}}
	token, err := auth.Token(context.WithValue(ctx, oauth2.HTTPClient, hc))
	if err != nil {
		return err
	}
	address := strings.TrimRight(credentials["service_url"], "/") + "/v3/conversations/" + url.PathEscape(conversation) + "/activities"
	message := map[string]string{"type": "message", "text": text, "textFormat": "plain"}
	if replyID != "" {
		address += "/" + url.PathEscape(replyID)
		message["replyToId"] = replyID
	}
	req, err := jsonRequest(ctx, http.MethodPost, address, message)
	if err != nil {
		return err
	}
	token.SetAuthHeader(req)
	var result struct{ ID string }
	if err := chatJSON(hc, req, &result); err != nil {
		return err
	}
	if result.ID == "" {
		return fmt.Errorf("Teams did not accept the message")
	}
	return nil
}
