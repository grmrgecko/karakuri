package core

import (
	"context"
	"fmt"
	"time"

	"github.com/grmrgecko/karakuri/pkg/engine"
	"github.com/grmrgecko/karakuri/pkg/flow"
	"github.com/grmrgecko/karakuri/pkg/integrations/notification"
	"github.com/grmrgecko/karakuri/pkg/nodeapi"
)

// BotMessageNode starts a flow from an approved notification conversation.
type BotMessageNode struct{}

// Meta describes the bot trigger and its receive settings.
func (BotMessageNode) Meta() engine.NodeMeta {
	return engine.NodeMeta{
		Type: "notification-message", Label: "Bot message", Folder: flow.FolderNetwork, Category: flow.CategoryTrigger,
		Description: "Starts a run with a message from an approved conversation", Icon: "las la-comment",
		ConnectionKind: notification.Kind,
		Outputs:        []engine.PortSpec{{ID: "out", Label: "Message", Type: flow.PortObject}},
		ConfigSpec: []engine.FieldSpec{
			{ID: "connection", Label: "Notification service", Type: flow.FieldConnection, Control: "notification-receive-connection", ConnectionKind: notification.Kind, Required: true},
			{ID: "endpoint", Label: "Receiving endpoint", Type: flow.FieldString, Control: "notification-receive-endpoint", Required: true},
			{ID: "test_params", Label: "Test parameters", Type: flow.FieldJSON, Help: "Sample payload for a test run."},
		},
	}
}

// Execute forwards the delivered message or the supplied sample test payload.
func (BotMessageNode) Execute(_ context.Context, _ engine.ExecContext, inputs map[string]*engine.Msg) (map[string][]*engine.Msg, error) {
	if msg := inputs[engine.TriggerInput]; msg != nil {
		return engine.One("out", msg), nil
	}
	return nil, fmt.Errorf("bot message requires a supplied test payload or a live message")
}

// Start subscribes to the selected endpoint under the flow's run identity.
func (BotMessageNode) Start(ctx context.Context, ec engine.ExecContext, _ func(*engine.Msg)) error {
	var cfg struct {
		Connection string `json:"connection"`
		Endpoint   string `json:"endpoint"`
	}
	if err := ec.Config(&cfg); err != nil {
		return err
	}
	emitter, ok := ec.(interface {
		EmitNotification(*engine.Msg, *notification.Origin)
	})
	if !ok {
		return fmt.Errorf("bot message subscription requires a deployed trigger")
	}
	value, err := ec.Connection(cfg.Connection)
	if err != nil {
		return err
	}
	driver, ok := value.(*notification.Driver)
	if !ok {
		return fmt.Errorf("select a notification service")
	}
	return driver.Subscribe(ctx, cfg.Endpoint, func(message notification.BotMessage, origin *notification.Origin) {
		current, err := ec.Connection(cfg.Connection)
		if ctx.Err() != nil || err != nil || current != driver {
			return
		}
		payload := map[string]any{
			"text": message.Text, "provider": message.Provider, "connection_id": message.ConnectionID,
			"endpoint_id": message.EndpointID, "message_id": message.MessageID,
			"sent_at": message.SentAt.Format(time.RFC3339), "conversation_type": message.ConversationType,
		}
		if message.Subject != "" {
			payload["subject"] = message.Subject
		}
		emitter.EmitNotification(&engine.Msg{Payload: payload}, origin)
	})
}

// BotReplyNode replies to the message that started the live run.
type BotReplyNode struct{}

// Meta describes the reply action and its text template.
func (BotReplyNode) Meta() engine.NodeMeta {
	return engine.NodeMeta{
		Type: "notification-reply", Label: "Reply to bot message", Folder: flow.FolderNetwork, Icon: "las la-reply",
		Description: "Replies in the originating conversation",
		Inputs:      []engine.PortSpec{{ID: "in", Label: "In", Type: flow.PortAny}},
		Outputs:     []engine.PortSpec{{ID: "out", Label: "Out", Type: flow.PortAny, TypeFrom: "in"}, flow.ErrorPort()},
		ConfigSpec: []engine.FieldSpec{
			{ID: "subject", Label: "Subject", Type: flow.FieldString},
			{ID: "message", Label: "Message", Type: flow.FieldText, Required: true, Help: "Supports expressions such as {{ payload.text }}."},
			{ID: "timeout", Label: "Timeout (seconds)", Type: flow.FieldNumber, Default: 30},
		},
	}
}

// Execute renders the reply and uses only the run's trusted destination.
func (BotReplyNode) Execute(ctx context.Context, ec engine.ExecContext, inputs map[string]*engine.Msg) (outputs map[string][]*engine.Msg, err error) {
	defer func() {
		if err != nil {
			err = &nodeapi.ExecutionError{Message: err.Error(), Cause: err, Retryable: false}
		}
	}()
	reply, ok := ec.(interface {
		ReplyNotification(context.Context, string, string) error
	})
	if !ok {
		return nil, fmt.Errorf("reply requires a live Bot message trigger")
	}
	var cfg struct {
		Subject string `json:"subject"`
		Message string `json:"message"`
		Timeout *int   `json:"timeout"`
	}
	if err := ec.Config(&cfg); err != nil {
		return nil, err
	}
	seconds := 30
	if cfg.Timeout != nil {
		seconds = *cfg.Timeout
	}
	if seconds < 1 || seconds > 120 {
		return nil, fmt.Errorf("notification timeout must be between 1 and 120 whole seconds")
	}
	msg := inbound(ec, inputs)
	subject, err := ec.Interpolate(cfg.Subject, msg)
	if err != nil {
		return nil, err
	}
	text, err := ec.Interpolate(cfg.Message, msg)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	if err := reply.ReplyNotification(ctx, subject, text); err != nil {
		return nil, err
	}
	return engine.One("out", passThrough(msg)), nil
}
