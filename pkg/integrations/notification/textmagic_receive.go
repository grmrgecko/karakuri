package notification

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/grmrgecko/karakuri/pkg/integrations"
	textmagic "github.com/textmagic/textmagic-rest-go-v2/v3"
)

var textMagicConsumers sync.Map

// textMagicClient binds the SDK to the saved API credentials and private transport.
func textMagicClient(ctx context.Context, hc *http.Client, credentials map[string]string) (context.Context, *textmagic.TextMagicAPIService) {
	cfg := textmagic.NewConfiguration()
	cfg.HTTPClient = hc
	auth := context.WithValue(ctx, textmagic.ContextBasicAuth, textmagic.BasicAuth{
		UserName: credentials["user_name"], Password: credentials["api_key"],
	})
	return auth, textmagic.NewAPIClient(cfg).TextMagicAPI
}

// textMagicNumberID parses a dedicated number's positive REST resource ID.
func textMagicNumberID(raw string) int32 {
	value, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || value <= 0 {
		return 0
	}
	return int32(value)
}

// receiveTextMagic polls inbound messages from the authorized Textmagic account.
func (d *Driver) receiveTextMagic(ctx context.Context) {
	contextWithAuth, api := textMagicClient(ctx, privateClient(ctx), d.cfg.Credentials)
	source, number := d.cfg.Credentials["source"], textMagicNumberID(d.cfg.Credentials["dedicated_number_id"])
	for {
		if _, taken := textMagicConsumers.LoadOrStore(source, d); !taken {
			break
		}
		d.receiveStatus(ctx, integrations.StateError, "Another notification connection is receiving for this Textmagic number")
		if !waitNotification(ctx, 10*time.Second) {
			return
		}
	}
	defer textMagicConsumers.CompareAndDelete(source, d)
	var verifiedAt time.Time
	var mark int32
	seeded := false
	for ctx.Err() == nil {
		pollCtx, cancel := context.WithTimeout(contextWithAuth, 12*time.Second)
		if time.Since(verifiedAt) > time.Minute {
			own, _, err := api.GetDedicatedNumber(pollCtx, number).Execute()
			if err != nil || own == nil || own.Id != number || internationalSMSNumber(own.GetPhone()) != source ||
				(own.Status != "A" && own.Status != "U") {
				cancel()
				d.receiveStatus(ctx, integrations.StateError, "Could not verify the Textmagic dedicated number")
				if !waitNotification(ctx, 15*time.Second) {
					return
				}
				continue
			}
			verifiedAt = time.Now()
		}
		// Establish the startup watermark before polling for new messages.
		if !seeded {
			var err error
			mark, err = seedTextMagicWatermark(pollCtx, api)
			if err != nil {
				cancel()
				d.receiveStatus(ctx, integrations.StateError, "Could not sync Textmagic incoming messages")
				if !waitNotification(ctx, 30*time.Second) {
					return
				}
				continue
			}
			seeded = true
		}
		next, overflow, err := d.pollTextMagic(pollCtx, api, mark)
		cancel()
		delay := 10 * time.Second
		switch {
		case err != nil:
			d.receiveStatus(ctx, integrations.StateError, "Could not sync Textmagic incoming messages")
			delay = 30 * time.Second
		case overflow:
			mark = next
			d.receiveStatus(ctx, integrations.StateError, "Textmagic history exceeded the receiving batch limit")
		default:
			mark = next
			d.receiveStatus(ctx, integrations.StateConnected, "")
		}
		if !waitNotification(ctx, delay) {
			return
		}
	}
}

// seedTextMagicWatermark records the newest inbox ID before receiving starts.
func seedTextMagicWatermark(ctx context.Context, api *textmagic.TextMagicAPIService) (int32, error) {
	result, _, err := api.GetAllInboundMessages(ctx).Page(1).Limit(1).OrderBy("id").Direction("desc").Execute()
	if err != nil {
		return 0, err
	}
	if result == nil || len(result.Resources) > 1 {
		return 0, fmt.Errorf("invalid Textmagic inbox page")
	}
	if len(result.Resources) == 0 {
		return 0, nil
	}
	if result.Resources[0].Id <= 0 {
		return 0, fmt.Errorf("invalid Textmagic inbox message ID")
	}
	return result.Resources[0].Id, nil
}

// pollTextMagic reads newest inbound IDs and advances after dispatching the bounded batch.
func (d *Driver) pollTextMagic(ctx context.Context, api *textmagic.TextMagicAPIService, watermark int32) (int32, bool, error) {
	var messages []textmagic.MessageIn
	overflow := true
	for page := int32(1); page <= 5; page++ {
		result, _, err := api.GetAllInboundMessages(ctx).Page(page).Limit(100).OrderBy("id").Direction("desc").Execute()
		if err != nil {
			return watermark, false, err
		}
		if result == nil || len(result.Resources) > 100 {
			return watermark, false, fmt.Errorf("invalid Textmagic inbox page")
		}
		for _, message := range result.Resources {
			if message.Id <= watermark {
				overflow = false
				break
			}
			messages = append(messages, message)
		}
		if !overflow || len(result.Resources) == 0 || page >= result.PageCount {
			overflow = false
			break
		}
	}
	slices.SortStableFunc(messages, func(a, b textmagic.MessageIn) int { return cmp.Compare(a.Id, b.Id) })
	next := watermark
	for _, message := range messages {
		next = max(next, message.Id)
		if err := d.dispatchTextMagic(ctx, message); err != nil {
			return watermark, false, err
		}
	}
	return next, overflow, nil
}

// dispatchTextMagic matches both SMS numbers before starting a flow.
func (d *Driver) dispatchTextMagic(ctx context.Context, message textmagic.MessageIn) error {
	sender, receiver := internationalSMSNumber(message.Sender), internationalSMSNumber(message.GetReceiver())
	if message.Id <= 0 || message.MessageTime.IsZero() || message.Text == "" || sender == "" || sender == receiver ||
		receiver != d.cfg.Credentials["source"] {
		return nil
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || endpoint.Target != sender {
			continue
		}
		id := strconv.FormatInt(int64(message.Id), 10)
		origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
			return sendTextMagic(ctx, privateClient(ctx), d.cfg.Credentials, sender, oneBody(subject, text))
		}}
		return d.dispatchBotMessage(ctx, BotMessage{Text: message.Text, Provider: "textmagic", ConnectionID: d.ID().String(),
			EndpointID: endpoint.ID, MessageID: id, SentAt: message.MessageTime.UTC(), ConversationType: "sms"},
			origin, receiver+":"+id)
	}
	return nil
}

// sendTextMagic checks the provider's resolved sender before using a fixed number.
func sendTextMagic(ctx context.Context, hc *http.Client, credentials map[string]string, target, text string) error {
	ctx, api := textMagicClient(ctx, hc, credentials)
	message := textmagic.SendMessageRequest{Phones: &target, Text: &text}
	if source := credentials["source"]; source != "" {
		preview, _, err := api.GetMessagePreview(ctx).Phones(target).From(source).Text(text).Execute()
		if err != nil {
			return err
		}
		if preview == nil || len(preview.Messages) != 1 {
			return fmt.Errorf("Textmagic did not preview the configured sender")
		}
		choice := preview.Messages[0]
		from, to := choice.GetSender(), choice.GetReceiver()
		if value := choice.GetFromNumber(); value != "" {
			from = value
		}
		if to == "" {
			to = choice.GetPhone()
		}
		if internationalSMSNumber(from) != source || internationalSMSNumber(to) != target {
			return fmt.Errorf("Textmagic would substitute the configured sending number")
		}
		message.From = &source
	}
	response, _, err := api.SendMessage(ctx).SendMessageInputObject(message).Execute()
	if err != nil {
		return err
	}
	if credentials["source"] != "" && (response == nil || response.Type != "message" || (response.Id <= 0 && response.GetMessageId() <= 0)) {
		return fmt.Errorf("Textmagic did not accept the message")
	}
	return nil
}
