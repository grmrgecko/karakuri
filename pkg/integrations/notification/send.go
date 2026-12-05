package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	pagerduty "github.com/PagerDuty/go-pagerduty"
	webpush "github.com/SherClockHolmes/webpush-go"
	teams "github.com/atc0005/go-teams-notify/v2"
	"github.com/atc0005/go-teams-notify/v2/adaptivecard"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/ses"
	sestypes "github.com/aws/aws-sdk-go-v2/service/ses/types"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	dingtalksdk "github.com/blinkbean/dingtalk"
	"github.com/bwmarrin/discordgo"
	"github.com/caarlos0/go-reddit/v3/reddit"
	pushbulletsdk "github.com/cschomburg/go-pushbullet"
	"github.com/dghubble/oauth1"
	twittersdk "github.com/drswork/go-twitter/twitter"
	telegram "github.com/go-telegram/bot"
	telegrammodels "github.com/go-telegram/bot/models"
	"github.com/jordan-wright/email"
	twiliosdk "github.com/kevinburke/twilio-go"
	"github.com/line/line-bot-sdk-go/linebot"
	"github.com/mailgun/mailgun-go/v5"
	"github.com/plivo/plivo-go/v7"
	sendgridmail "github.com/sendgrid/sendgrid-go/helpers/mail"
	"github.com/slack-go/slack"
	textmagic "github.com/textmagic/textmagic-rest-go-v2/v3"
	"google.golang.org/api/chat/v1"
	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

type sendFn func(context.Context, string, string) error

// oneBody joins subject and message for a service with a single text body.
// The subject is optional, and an empty one adds no line of its own.
func oneBody(subject, message string) string {
	if subject == "" {
		return message
	}
	return subject + "\n" + message
}

// roundTripper combines an upstream request deadline with execution cancellation.
// The cancellation link must live through response-body consumption.
type roundTripper struct {
	ctx  context.Context
	base http.RoundTripper
}
type boundBody struct {
	io.ReadCloser
	finish func()
}

func (b boundBody) Close() error { defer b.finish(); return b.ReadCloser.Close() }
func (r roundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(req.Context())
	stop := context.AfterFunc(r.ctx, cancel)
	finish := func() { stop(); cancel() }
	resp, err := r.base.RoundTrip(req.Clone(ctx))
	if err != nil {
		finish()
		return nil, err
	}
	resp.Body = boundBody{ReadCloser: resp.Body, finish: finish}
	return resp, nil
}
func privateClient(ctx context.Context) *http.Client {
	return &http.Client{
		Timeout:       30 * time.Second,
		Transport:     roundTripper{ctx: ctx, base: http.DefaultTransport},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// newProviderSend prepares a send to one authorized destination.
func newProviderSend(ctx context.Context, hc *http.Client, kind string, c map[string]string, target string) (sendFn, error) {
	return newProviderSendWithHeaders(ctx, hc, kind, c, target, nil)
}

// newProviderSendWithHeaders includes trusted message headers for email replies.
func newProviderSendWithHeaders(ctx context.Context, hc *http.Client, kind string, c map[string]string, target string, headers map[string]string) (sendFn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if target == "" {
		return nil, errors.New("notification endpoint is required")
	}
	switch kind {
	case "amazonses":
		client := ses.NewFromConfig(notificationAWSConfig(c, hc))
		return func(ctx context.Context, subject, message string) error {
			if len(headers) != 0 {
				email := email.NewEmail()
				email.From, email.To, email.Subject, email.Text = c["sender_address"], []string{target}, subject, []byte(message)
				for name, value := range headers {
					email.Headers.Set(name, value)
				}
				data, err := email.Bytes()
				if err != nil {
					return err
				}
				_, err = client.SendRawEmail(ctx, &ses.SendRawEmailInput{Source: aws.String(c["sender_address"]),
					Destinations: []string{target}, RawMessage: &sestypes.RawMessage{Data: data}})
				return err
			}
			_, err := client.SendEmail(ctx, &ses.SendEmailInput{
				Source:      aws.String(c["sender_address"]),
				Destination: &sestypes.Destination{ToAddresses: []string{target}},
				Message: &sestypes.Message{
					Subject: &sestypes.Content{Data: aws.String(subject)},
					Body:    &sestypes.Body{Html: &sestypes.Content{Data: aws.String(message)}},
				},
			})
			return err
		}, nil
	case "amazonsns":
		if c["recipient_mode"] == "sms" {
			return func(ctx context.Context, subject, message string) error {
				return sendAWSSMS(ctx, hc, c, target, oneBody(subject, message))
			}, nil
		}
		client := sns.NewFromConfig(notificationAWSConfig(c, hc))
		return func(ctx context.Context, subject, message string) error {
			_, err := client.Publish(ctx, &sns.PublishInput{
				Subject: aws.String(subject), Message: aws.String(message), TopicArn: aws.String(target),
			})
			return err
		}, nil
	case "bark":
		address, err := url.JoinPath(target, "push")
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, subject, message string) error {
			req, err := jsonRequest(ctx, http.MethodPost, address, map[string]string{
				"device_key": c["device_key"], "title": subject, "body": message, "sound": "alarm.caf",
			})
			if err != nil {
				return err
			}
			req.Header.Set("Content-Type", "application/json; charset=utf-8")
			return responseJSONStatus(hc, req, nil, http.StatusOK)
		}, nil
	case "dingding":
		if c["app_id"] != "" {
			return func(ctx context.Context, subject, message string) error {
				return sendDingTalkApp(ctx, hc, c, target, oneBody(subject, message))
			}, nil
		}
		sdk := dingtalksdk.InitDingTalkWithSecret(target, c["secret"])
		return sendFn(func(ctx context.Context, subject, message string) error {
			return sdk.SendTextMessageWithCtx(ctx, oneBody(subject, message))
		}), nil
	case "discord":
		auth := "Bot " + c["token"]
		if c["auth_type"] == "oauth2" {
			auth = "Bearer " + c["token"]
		}
		session, err := discordgo.New(auth)
		if err != nil {
			return nil, err
		}
		session.Client = hc
		return func(ctx context.Context, subject, message string) error {
			_, err := session.ChannelMessageSend(target, subject+"\n"+message,
				discordgo.WithContext(ctx), discordgo.WithRetryOnRatelimit(false), discordgo.WithRestRetries(0))
			return err
		}, nil
	case "fcm":
		return newFirebaseNotifier(ctx, hc, c, target)
	case "googlechat":
		svc, err := newGoogleChatService(ctx, hc, c["credentials_json"])
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, subject, message string) error {
			_, err := svc.Spaces.Messages.Create("spaces/"+target, &chat.Message{Text: subject + "\n" + message}).Context(ctx).Do()
			return err
		}, nil
	case "http":
		return func(ctx context.Context, subject, message string) error {
			return sendHTTPNotification(ctx, hc, c, target, map[string]string{"subject": subject, "message": message})
		}, nil
	case "lark":
		return newLarkNotifier(ctx, hc, c, target, false)
	case "lark-webhook":
		return newLarkNotifier(ctx, hc, c, target, true)
	case "line":
		client, err := linebot.New(c["channel_secret"], c["channel_access_token"], linebot.WithHTTPClient(hc))
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, subject, message string) error {
			_, err := client.PushMessage(target, linebot.NewTextMessage(subject+"\n"+message)).WithContext(ctx).Do()
			return err
		}, nil
	case "line-notify":
		return nil, errors.New("LINE Notify ended service on March 31, 2025")
	case "mail":
		return newSMTPNotifier(ctx, c, target, headers)
	case "mailgun":
		client := mailgun.NewMailgun(c["api_key"])
		client.SetHTTPClient(hc)
		if c["region"] == "eu" {
			if err := client.SetAPIBase(mailgun.APIBaseEU); err != nil {
				return nil, err
			}
		}
		return func(ctx context.Context, subject, message string) error {
			mail := mailgun.NewMessage(c["domain"], c["sender_address"], subject, message, target)
			for name, value := range headers {
				mail.AddHeader(name, value)
			}
			_, err := client.Send(ctx, mail)
			return err
		}, nil
	case "mailtrap":
		address := "https://send.api.mailtrap.io/api/send"
		switch c["mode"] {
		case "bulk":
			address = "https://bulk.api.mailtrap.io/api/send"
		case "sandbox":
			address = "https://sandbox.api.mailtrap.io/api/send/" + url.PathEscape(c["inbox_id"])
		}
		return func(ctx context.Context, subject, message string) error {
			from := map[string]string{"email": c["sender_address"]}
			if name := c["sender_name"]; name != "" {
				from["name"] = name
			}
			body := map[string]any{
				"from": from, "to": []map[string]string{{"email": target}}, "subject": subject,
			}
			if len(headers) != 0 {
				body["headers"] = headers
			}
			if c["body_format"] == "text" || len(headers) != 0 {
				body["text"] = message
			} else {
				body["html"] = message
			}
			req, err := jsonRequest(ctx, http.MethodPost, address, body)
			if err != nil {
				return err
			}
			req.Header.Set("Api-Token", c["api_key"])
			return responseJSON(hc, req, nil)
		}, nil
	case "matrix":
		client, err := mautrix.NewClient(c["homeserver"], id.UserID(c["user_id"]), c["access_token"])
		if err != nil {
			return nil, err
		}
		client.Client = hc
		return func(ctx context.Context, _, message string) error {
			_, err := client.SendMessageEvent(ctx, id.RoomID(target), event.EventMessage,
				event.MessageEventContent{MsgType: event.MsgText, Body: message})
			return err
		}, nil
	case "mattermost":
		return newMattermostHTTPNotifier(ctx, hc, c, target)
	case "msteams":
		client := teams.NewTeamsClient().SetHTTPClient(hc)
		return func(ctx context.Context, subject, message string) error {
			card, err := adaptivecard.NewSimpleMessage(message, subject, c["wrap_text"] != "false")
			if err != nil {
				return err
			}
			return client.SendWithContext(ctx, target, card)
		}, nil
	case "pagerduty":
		client := pagerduty.NewClient(c["token"])
		client.HTTPClient = hc
		var priority *pagerduty.APIReference
		if id := c["priority_id"]; id != "" {
			priority = &pagerduty.APIReference{ID: id, Type: "priority_reference"}
		}
		return func(ctx context.Context, subject, message string) error {
			_, err := client.CreateIncidentWithContext(ctx, c["from_address"], &pagerduty.CreateIncidentOptions{
				Title: subject, Service: &pagerduty.APIReference{ID: target, Type: "service_reference"},
				Body:     &pagerduty.APIDetails{Type: "incident", Details: message},
				Priority: priority, Urgency: c["urgency"],
			})
			return err
		}, nil
	case "plivo":
		client, err := plivo.NewClient(c["auth_id"], c["auth_token"], &plivo.ClientOptions{HttpClient: hc})
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, subject, message string) error {
			_, err := client.Messages.Create(plivo.MessageCreateParams{Src: c["source"], Dst: target, Text: subject + "\n" + message})
			return err
		}, nil
	case "pushbullet":
		if c["recipient_mode"] == "chat" {
			return func(ctx context.Context, subject, message string) error {
				return sendPushbulletContact(ctx, hc, c["api_token"], pushbulletEmail(target), "", subject, message)
			}, nil
		}
		sdk := pushbulletsdk.NewWithClient(c["api_token"], hc)
		return sendFn(func(ctx context.Context, subject, message string) error {
			if e := ctx.Err(); e != nil {
				return e
			}
			d, e := sdk.Device(target)
			if e != nil {
				return e
			}
			return d.PushNote(subject, message)
		}), nil
	case "pushbullet-sms":
		sdk := pushbulletsdk.NewWithClient(c["api_token"], hc)
		return sendFn(func(ctx context.Context, subject, message string) error {
			if e := ctx.Err(); e != nil {
				return e
			}
			d, e := sdk.Device(c["device_nickname"])
			if e != nil {
				return e
			}
			u, e := sdk.Me()
			if e != nil {
				return e
			}
			return sdk.PushSMS(u.Iden, d.Iden, target, oneBody(subject, message))
		}), nil
	case "pushover":
		return newPushoverHTTPNotifier(hc, c["app_token"], target), nil
	case "reddit":
		client, err := reddit.NewClient(reddit.Credentials{
			ID: c["client_id"], Secret: c["client_secret"], Username: c["user_name"], Password: c["password"],
		}, reddit.WithHTTPClient(hc), reddit.WithUserAgent("Karakuri:notifications:1.0"))
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, subject, message string) error {
			_, err := client.Message.Send(ctx, &reddit.SendMessageRequest{To: target, Subject: subject, Text: message})
			return err
		}, nil
	case "rocketchat":
		return newRocketChatHTTPNotifier(hc, c, target), nil
	case "sendgrid":
		return func(ctx context.Context, subject, message string) error {
			contentType := "text/html"
			if c["body_format"] == "text" || len(headers) != 0 {
				contentType = "text/plain"
			}
			to := sendgridmail.NewPersonalization()
			to.Subject = subject
			to.AddTos(sendgridmail.NewEmail(target, target))
			mail := sendgridmail.NewV3Mail()
			mail.SetFrom(sendgridmail.NewEmail(c["sender_name"], c["sender_address"]))
			mail.AddPersonalizations(to)
			mail.AddContent(sendgridmail.NewContent(contentType, message))
			for name, value := range headers {
				mail.SetHeader(name, value)
			}
			req, err := jsonRequest(ctx, http.MethodPost, "https://api.sendgrid.com/v3/mail/send", mail)
			if err != nil {
				return err
			}
			req.Header.Set("Authorization", "Bearer "+c["api_key"])
			return responseJSONStatus(hc, req, nil, http.StatusAccepted)
		}, nil
	case "slack":
		client := slack.New(c["api_token"], slack.OptionHTTPClient(hc))
		return func(ctx context.Context, subject, message string) error {
			_, _, err := client.PostMessageContext(ctx, target, slack.MsgOptionText(subject+"\n"+message, false))
			return err
		}, nil
	case "syslog":
		return newSyslogNotifier(ctx, c, target)
	case "telegram":
		chatID, err := strconv.ParseInt(target, 10, 64)
		if err != nil {
			return nil, err
		}
		client, err := telegram.New(c["api_token"], telegram.WithHTTPClient(0, hc),
			telegram.WithSkipGetMe(), telegram.WithErrorsHandler(func(error) {}))
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, subject, message string) error {
			_, err := client.SendMessage(ctx, &telegram.SendMessageParams{
				ChatID: chatID, Text: oneBody(subject, message), ParseMode: telegrammodels.ParseMode(c["parse_mode"]),
			})
			return err
		}, nil
	case "textmagic":
		config := textmagic.NewConfiguration()
		config.HTTPClient = hc
		client := textmagic.NewAPIClient(config)
		return func(ctx context.Context, subject, message string) error {
			auth := context.WithValue(ctx, textmagic.ContextBasicAuth, textmagic.BasicAuth{
				UserName: c["user_name"], Password: c["api_key"],
			})
			text := subject + "\n" + message
			_, _, err := client.TextMagicAPI.SendMessage(auth).SendMessageInputObject(textmagic.SendMessageRequest{
				Text: &text, Phones: &target,
			}).Execute()
			return err
		}, nil
	case "twilio":
		sdk := twiliosdk.NewClient(c["account_sid"], c["auth_token"], hc)
		return sendFn(func(ctx context.Context, subject, message string) error {
			_, e := sdk.Messages.Create(ctx, url.Values{"From": {c["from_phone_number"]}, "To": {target}, "Body": {oneBody(subject, message)}})
			return e
		}), nil
	case "twitter":
		cfg := oauth1.NewConfig(c["consumer_key"], c["consumer_secret"])
		tok := oauth1.NewToken(c["access_token"], c["access_token_secret"])
		client := cfg.Client(context.WithValue(ctx, oauth1.HTTPClient, hc), tok)
		client.Timeout = hc.Timeout
		client.CheckRedirect = hc.CheckRedirect
		sdk := twittersdk.NewClient(client)
		return sendFn(func(ctx context.Context, subject, message string) error {
			if e := ctx.Err(); e != nil {
				return e
			}
			_, _, e := sdk.DirectMessages.EventsNew(&twittersdk.DirectMessageEventsNewParams{Event: &twittersdk.DirectMessageEvent{
				Type: "message_create", Message: &twittersdk.DirectMessageEventMessage{
					Target: &twittersdk.DirectMessageTarget{RecipientID: target},
					Data:   &twittersdk.DirectMessageData{Text: oneBody(subject, message)},
				},
			}})
			return e
		}), nil
	case "viber":
		return newViberHTTPNotifier(hc, c, target), nil
	case "webpush":
		var subscription webpush.Subscription
		if err := json.Unmarshal([]byte(target), &subscription); err != nil {
			return nil, err
		}
		ttl := 3600
		if raw := c["ttl"]; raw != "" {
			var err error
			ttl, err = strconv.Atoi(raw)
			if err != nil {
				return nil, err
			}
		}
		opts := &webpush.Options{
			VAPIDPublicKey: c["vapid_public_key"], VAPIDPrivateKey: c["vapid_private_key"],
			Subscriber: c["subscriber"], TTL: ttl, HTTPClient: hc,
		}
		return func(ctx context.Context, subject, message string) error {
			data, err := json.Marshal(map[string]string{"subject": subject, "message": message})
			if err != nil {
				return err
			}
			resp, err := webpush.SendNotificationWithContext(ctx, data, &subscription, opts)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
				return fmt.Errorf("provider HTTP status %d", resp.StatusCode)
			}
			return nil
		}, nil
	case "wechat":
		return newWeChatHTTPNotifier(ctx, hc, c, target)
	case "whatsapp":
		return func(ctx context.Context, subject, message string) error {
			return sendWhatsApp(hc, c, whatsappRecipient(target), "", oneBody(subject, message))
		}, nil
	default:
		return nil, fmt.Errorf("unknown notification service %q", kind)
	}
}

// notificationAWSConfig uses the saved account and avoids implicit delivery retries.
func notificationAWSConfig(c map[string]string, hc *http.Client) aws.Config {
	return aws.Config{
		Region: c["region"], HTTPClient: hc,
		Credentials: credentials.NewStaticCredentialsProvider(c["access_key_id"], c["secret_key"], ""),
		Retryer:     func() aws.Retryer { return aws.NopRetryer{} },
	}
}
