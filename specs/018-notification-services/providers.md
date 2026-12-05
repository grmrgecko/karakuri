# Two-way notification provider coverage

The table accounts for all 37 catalog entries. Twenty-seven entries offer
a receiving and reply mode through the same flow nodes. Each of the other
entries has a send-only, domain-specific or retired disposition. Account
permissions and supported room types apply as shown. The
[verification record](quickstart.md) distinguishes fixtures from live checks.

| Service ID | Operating mode | Receive and respond |
| --- | --- | --- |
| `telegram` | Implemented | Bot API polling for DMs and permitted group messages. Reply in the original topic or to the source message when available. [Bot API](https://core.telegram.org/bots/api#getting-updates) |
| `discord` | Implemented with bot account | Gateway message events and channel/message replies. Discord OAuth2 send configurations must add bot credentials to receive. Ordinary guild text requires Message Content access. Show what the installed bot can receive. [Gateway](https://docs.discord.com/developers/events/gateway#privileged-intents), [replies](https://docs.discord.com/developers/resources/message#create-message) |
| `slack` | Implemented with Socket Mode app | Bot token, app ID and Socket Mode app token. DMs, permitted channel text or app mentions, and replies using the original thread. [Socket Mode](https://docs.slack.dev/apis/events-api/using-socket-mode/), [thread replies](https://docs.slack.dev/reference/methods/chat.postMessage/) |
| `matrix` | Implemented for unencrypted rooms | Sync joined rooms and send room and thread replies. Ship encrypted rooms only with a verified maintained crypto implementation and persistent device identity. Reject undecryptable events. [Client–Server API](https://spec.matrix.org/latest/client-server-api/) |
| `mattermost` | Implemented with token-authenticated WebSocket | Account WebSocket message events and REST posts with the original thread root. Check channel membership and bot permissions. [WebSocket events](https://github.com/mattermost/mattermost/blob/master/api/v4/source/introduction.yaml), [posts](https://github.com/mattermost/mattermost/blob/master/api/v4/source/posts.yaml) |
| `rocketchat` | Implemented with REST history on 8.9+ | Poll unencrypted room history with thread replies and respond by room ID. Channel renames preserve routing. [Room history](https://developer.rocket.chat/apidocs/get-room-history), [send API](https://developer.rocket.chat/apidocs/send-message) |
| `googlechat` | Implemented with HTTP Chat app | Authenticated Chat interaction events for DMs and addressed group messages. Create asynchronous replies in the verified space/thread with app authority. [Incoming auth](https://developers.google.com/workspace/chat/verify-requests-from-chat), [async replies](https://developers.google.com/workspace/chat/api/reference/rest/v1/spaces.messages/create) |
| `msteams` | Implemented with a single-tenant bot | Teams Connector authenticates public-cloud activities. The installed bot receives direct and addressed group or channel text. It replies to the source activity. Existing channel webhooks send one-way. [Teams agent connectivity](https://learn.microsoft.com/en-us/microsoftteams/platform/agents-in-teams/agent-connectivity) |
| `lark` | Implemented with custom app | Authenticated long connection for text events, with app and tenant binding. Reply to the source message in its thread when present. [SDK stream](https://github.com/larksuite/oapi-sdk-go/blob/v3_main/doc/channel.md), [reply API](https://open.larksuite.com/document/server-docs/im-v1/message/reply) |
| `lark-webhook` | Companion implemented | Keep the custom webhook robot sender. Use the Lark custom app entry for receiving. [Lark app versus custom bot](https://open.larksuite.com/document/home/interactive-session-based-robot/subscribe-to-user-group-entry-events-and-send) |
| `dingding` | Implemented with enterprise app robot | Stream Mode text with direct employee or addressed group scope, and a provider-authorized session reply. Custom webhook robot sending remains available. [Stream Mode SDK](https://github.com/open-dingtalk/dingtalk-stream-sdk-go) |
| `line` | Implemented with Messaging API | Signed text webhook and a one-time reply token. Groups and rooms require sender approval. Reply with the native LINE SDK within one minute. [Signature verification](https://developers.line.biz/en/docs/messaging-api/verify-webhook-signature), [reply tokens](https://developers.line.biz/en/reference/messaging-api/#send-reply-message) |
| `line-notify` | Retired | The LINE Messaging API bot is the supported successor. [Retirement](https://notify-bot.line.me/) |
| `wechat` | Implemented with Official Account Safe Mode | Signed encrypted XML text events. Reply through the customer service API where permitted by the account and reply window. [Official Account customer service API](https://developers.weixin.qq.com/doc/service/api/customer/message/api_sendcustommessage) |
| `viber` | Implemented with commercial bot | Signed bot callback and text message to the original sender. Account must be approved and the recipient eligible under provider rules. [Bot API](https://developers.viber.com/docs/api/rest-bot-api/) |
| `whatsapp` | Implemented with WhatsApp Business Cloud | Signed direct text webhook and contextual replies from the configured business phone. Free-form sends require the customer service window. [WhatsApp Business Cloud API](https://developers.facebook.com/documentation/business-messaging/whatsapp/overview) |
| `twitter` | Implemented with approved OAuth user access | Poll unencrypted X API v2 DM events and send through the v2 API. Use a user ID for direct messages or an approved group conversation with a sender allowlist. Replies use the original conversation ID. [Lookup](https://docs.x.com/x-api/direct-messages/lookup/introduction), [send](https://docs.x.com/x-api/direct-messages/manage/introduction) |
| `reddit` | Implemented with community Modmail | Poll public participant messages in an approved community through moderator OAuth. Reply to the original Modmail thread. Personal Reddit Chat has separate provider access requirements. [Modmail API](https://www.reddit.com/dev/api/#GET_api_mod_conversations) |
| `pushbullet` | Implemented in chat mode | Poll account notes for approved contacts and check the active chat peer before replying. Device-nickname sending remains available. [Realtime stream](https://docs.pushbullet.com/#realtime-event-stream), [chat](https://docs.pushbullet.com/#chat) |
| `pushbullet-sms` | Send-only | The paired phone relay sends SMS. The public API does not expose a supported SMS inbox with verified device and conversational reply routing. [Pushbullet API](https://docs.pushbullet.com/) |
| `twilio` | Implemented with SMS number | Validate the inbound message webhook against the public callback URL and configured number. Reply through the same messaging number or an explicitly supported matching service identity. [Messaging webhooks](https://www.twilio.com/docs/usage/webhooks/messaging-webhooks) |
| `plivo` | Implemented with SMS number | Authenticate inbound message callback, match receiving number and remote sender, and send from that same number. [Messaging callbacks](https://www.plivo.com/docs/messaging/concepts/callbacks) |
| `textmagic` | Implemented with dedicated SMS number | Poll the authenticated API inbox, verify the dedicated receiving number and approve the remote number. Check the send preview resolves both original numbers before replying. [Textmagic API](https://docs.textmagic.com/) |
| `amazonsns` | Implemented with AWS SMS mode | Signed SNS notifications via a dedicated SQS queue and End User Messaging SMS from the exact receiving number. SNS topic publishing is available in the default mode. |
| `mail` | Implemented with trusted relay | Signed verified mailbox delivery and threaded SMTP replies. |
| `amazonses` | Implemented with SES receipt rule or trusted relay | Signed SNS receipt notifications via a dedicated SQS queue, SPF/DKIM alignment via SES DMARC verdict and MIME replies. |
| `mailgun` | Implemented with a Mailgun store route or trusted relay | Verify the callback signing key and private route token, fetch provider-stored MIME and enforce aligned DKIM and the recipient. Send threaded Mailgun replies with native headers. [Mailgun stored messages](https://documentation.mailgun.com/docs/mailgun/user-manual/receive-forward-store/storing-and-retrieving-messages) |
| `sendgrid` | Implemented with Inbound Parse or trusted relay | Signed raw MIME webhooks, aligned DKIM and exact SMTP envelope, or signed relay delivery. Use SendGrid mail headers to reply in the original thread. |
| `mailtrap` | Implemented with trusted relay | Pair production sending with a signed trusted relay. Replies use the configured transactional sender and thread headers. |
| `http` | Implemented with signed bridge | Receive signed text for an approved endpoint and sender. Correlate replies at the saved HTTP destination using the source sender and message ID. |
| `pagerduty` | Incident-specific | Incident callbacks and notes can form an incident workflow, with a separate event/action contract. The existing incident creation sender has no chat conversation. [Incident webhooks](https://docs.pagerduty.com/integrations/webhooks) |
| `dashboard` | Send-only | Alerts display in the viewer. Dashboard user interactions use existing dashboard actions and flow triggers. There is no messaging conversation attached to an alert. |
| `bark` | Send-only | Push delivery and client actions provide no supported incoming chat and reply path. |
| `fcm` | Send-only | Downstream app push. FCM upstream messaging was decommissioned. An app can implement its own authenticated bridge. [FCM messaging SDK](https://firebase.google.com/docs/reference/android/com/google/firebase/messaging/FirebaseMessagingService) |
| `pushover` | Send-only | Emergency acknowledgement callbacks report receipt, not user-authored messages. [Receipt and callback API](https://pushover.net/api/receipts) |
| `syslog` | Send-only | A log collector may receive records, but Syslog records do not carry conversational reply routing. |
| `webpush` | Send-only | Push subscriptions target browser service workers. A separate web app can submit a response through an authenticated bridge. [Push API](https://developer.mozilla.org/en-US/docs/Web/API/Push_API) |

## Provider-specific design gates

- Test one private or direct conversation wherever supported. For group and
  channel providers, verify sender authorization, addressing requirements,
  thread routing and denial of unapproved text. Use a provider-installed app
  where that is how the platform grants the permissions.
- Preserve the original SMS receiving identity. Test a second remote sender,
  an invalid callback signature and a provider account mismatch.
- For email, trust the configured receiving service for the delivered
  mailbox and enforce sender verification appropriate for the trigger.
  A From or Reply-To header alone is insufficient to authorize automation.
  Verify MIME bounds, no auto-response loops, and RFC 5322
  `In-Reply-To` and `References` headers. Refuse an unrelated Reply-To.
- Capabilities that depend on provider approval, changing server SDKs or
  undocumented events remain visibly conditional. Do not guess protocol
  behavior by automating consumer clients.
