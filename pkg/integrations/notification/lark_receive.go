package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	lark "github.com/go-lark/lark/v2"
	"github.com/grmrgecko/karakuri/pkg/integrations"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	larkevent "github.com/larksuite/oapi-sdk-go/v3/event"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"
)

var (
	larkChatID    = regexp.MustCompile(`^oc_[A-Za-z0-9]{1,128}$`)
	larkOpenID    = regexp.MustCompile(`^ou_[A-Za-z0-9]{1,128}$`)
	larkMessageID = regexp.MustCompile(`^om_[A-Za-z0-9]{1,128}$`)
	larkConsumers sync.Map
)

// larkReceiveLog keeps provider request and response data out of server logs.
type larkReceiveLog struct{}

func (larkReceiveLog) Debug(context.Context, ...any) {}
func (larkReceiveLog) Info(context.Context, ...any)  {}
func (larkReceiveLog) Warn(context.Context, ...any)  {}
func (larkReceiveLog) Error(context.Context, ...any) {}

// larkReceivingChat extracts the chat ID shared by regular sends and replies.
func larkReceivingChat(target string) string {
	var receiver struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	if json.Unmarshal([]byte(target), &receiver) != nil || receiver.Type != "chat_id" || !larkChatID.MatchString(receiver.ID) {
		return ""
	}
	return receiver.ID
}

// receiveLark owns an authenticated long connection for the life of the driver.
func (d *Driver) receiveLark(ctx context.Context) {
	app := d.cfg.Credentials["app_id"]
	for {
		if _, taken := larkConsumers.LoadOrStore(app, d); !taken {
			break
		}
		d.receiveStatus(ctx, integrations.StateError, "Another notification connection is receiving for this Lark app")
		if !waitNotification(ctx, 5*time.Second) {
			return
		}
	}
	defer larkConsumers.CompareAndDelete(app, d)
	hc := privateClient(ctx)
	events := dispatcher.NewEventDispatcher("", "").OnP2MessageReceiveV1(func(eventCtx context.Context, event *larkim.P2MessageReceiveV1) error {
		err := d.dispatchLark(eventCtx, event)
		if err != nil {
			d.receiveStatus(ctx, integrations.StateError, "Could not record the Lark message")
		} else {
			d.receiveStatus(ctx, integrations.StateConnected, "")
		}
		return err
	})
	events.InitConfig(larkevent.WithLogger(larkReceiveLog{}))
	for ctx.Err() == nil {
		client := larkws.NewClient(app, d.cfg.Credentials["app_secret"],
			larkws.WithDomain(lark.DomainLark), larkws.WithHttpClient(hc), larkws.WithEventHandler(events),
			larkws.WithLogger(larkReceiveLog{}), larkws.WithAutoReconnect(false),
			larkws.WithOnReady(func() { d.receiveStatus(ctx, integrations.StateConnected, "") }))
		if err := client.Start(ctx); ctx.Err() == nil {
			message := "Lark event connection closed"
			if err != nil {
				message = "Could not maintain the Lark event connection"
			}
			d.receiveStatus(ctx, integrations.StateError, message)
		}
		if !waitNotification(ctx, 5*time.Second) {
			return
		}
	}
}

// dispatchLark matches the app, tenant, chat and approved user before admitting text.
func (d *Driver) dispatchLark(ctx context.Context, event *larkim.P2MessageReceiveV1) error {
	if event == nil || event.EventV2Base == nil || event.EventV2Base.Header == nil ||
		event.EventV2Base.Header.AppID != d.cfg.Credentials["app_id"] || event.EventV2Base.Header.TenantKey != d.cfg.Credentials["tenant_key"] ||
		event.Event == nil || event.Event.Sender == nil || event.Event.Message == nil {
		return nil
	}
	sender, message := event.Event.Sender, event.Event.Message
	value := larkcore.StringValue
	if value(sender.SenderType) != "user" || sender.SenderId == nil || value(message.MessageType) != "text" {
		return nil
	}
	user, chat, id := value(sender.SenderId.OpenId), value(message.ChatId), value(message.MessageId)
	kind := value(message.ChatType)
	millis, err := strconv.ParseInt(value(message.CreateTime), 10, 64)
	if err != nil || millis <= 0 || !larkMessageID.MatchString(id) || (kind != "p2p" && kind != "group") {
		return nil
	}
	var content struct {
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(value(message.Content)), &content) != nil || content.Text == "" {
		return nil
	}
	thread := value(message.ThreadId) != ""
	if kind == "p2p" {
		kind = "direct"
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || larkReceivingChat(endpoint.Target) != chat || !slices.Contains(endpoint.AllowedSenders, user) {
			continue
		}
		origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
			return d.replyLark(ctx, privateClient(ctx), id, thread, oneBody(subject, text))
		}}
		return d.dispatchBotMessage(ctx, BotMessage{Text: content.Text, Provider: "lark",
			ConnectionID: d.ID().String(), EndpointID: endpoint.ID, MessageID: id, SentAt: time.UnixMilli(millis).UTC(),
			ConversationType: kind}, origin, event.EventV2Base.Header.TenantKey+":"+id)
	}
	return nil
}

// replyLark answers the source message in the same chat or topic.
func (d *Driver) replyLark(ctx context.Context, hc *http.Client, messageID string, thread bool, text string) error {
	client := lark.NewChatBot(d.cfg.Credentials["app_id"], d.cfg.Credentials["app_secret"],
		lark.WithHTTPClient(larkClient{hc}), lark.WithLogger(silentLarkLog{}), lark.WithDomain(lark.DomainLark))
	message := lark.NewMsgBuffer(lark.MsgText).Text(text).BindReply(messageID).ReplyInThread(thread).Build()
	response, err := client.ReplyMessage(ctx, message)
	if err != nil {
		return err
	}
	if response == nil || response.Code != 0 || response.Data.MessageID == "" {
		return fmt.Errorf("Lark did not accept the reply")
	}
	return nil
}
