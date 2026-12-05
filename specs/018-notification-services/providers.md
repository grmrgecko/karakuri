# Planned two-way notification provider coverage

The table accounts for the 37 current catalog IDs, including Karakuri
dashboard. Each row states the proposed operating mode. A companion uses
additional provider setup or a distinct catalog entry when existing credentials
cannot run the bot. Support is advertised only after the indicated path is
verified. The order of implementation does not reduce the coverage target.

| Current service ID | Planned mode | Receive and respond |
| --- | --- | --- |
| `telegram` | Implemented | Bot API polling for DMs and permitted group messages. Reply in the original topic or to the source message when available. [Bot API](https://core.telegram.org/bots/api#getting-updates) |
| `discord` | Implemented with bot account | Gateway message events and channel/message replies. Discord OAuth2 send configurations must add bot credentials to receive. Ordinary guild text requires Message Content access. Show what the installed bot can receive. [Gateway](https://docs.discord.com/developers/events/gateway#privileged-intents), [replies](https://docs.discord.com/developers/resources/message#create-message) |
| `slack` | Implemented with Socket Mode app | Bot token, app ID and Socket Mode app token. DMs, permitted channel text or app mentions, and replies using the original thread. [Socket Mode](https://docs.slack.dev/apis/events-api/using-socket-mode/), [thread replies](https://docs.slack.dev/reference/methods/chat.postMessage/) |
| `matrix` | Implemented for unencrypted rooms | Sync joined rooms and send room and thread replies. Ship encrypted rooms only with a verified maintained crypto implementation and persistent device identity. Reject undecryptable events. [Client–Server API](https://spec.matrix.org/latest/client-server-api/) |
| `mattermost` | Two-way | Account WebSocket message events and REST posts with the original thread root. Check channel membership and bot permissions. [WebSocket events](https://github.com/mattermost/mattermost/blob/master/api/v4/source/introduction.yaml), [posts](https://github.com/mattermost/mattermost/blob/master/api/v4/source/posts.yaml) |
| `rocketchat` | Two-way | Supported authenticated room event subscription and message API. Verify realtime subscription availability on supported server versions. Keep configured room IDs exact even when users rename rooms. [Room stream](https://developer.rocket.chat/apidocs/stream-room-messages-realtime), [send API](https://developer.rocket.chat/apidocs/send-message) |
| `googlechat` | Two-way with Chat app | Authenticated Chat interaction events for DMs and addressed group messages. Create asynchronous replies in the verified space/thread with app authority. [Incoming auth](https://developers.google.com/workspace/chat/verify-requests-from-chat), [async replies](https://developers.google.com/workspace/chat/api/reference/rest/v1/spaces.messages/create) |
| `msteams` | Companion app | Keep the channel webhook entry. Add Teams bot app registration, authenticated activity endpoint and conversation replies. DMs and addressed channel/group messages depend on installation and permissions. [Teams agent connectivity](https://learn.microsoft.com/en-us/microsoftteams/platform/agents-in-teams/agent-connectivity) |
| `lark` | Two-way with custom app | Receive message events through the supported long connection or authenticated callback. Reply with message ID and thread behavior. [SDK stream](https://github.com/larksuite/oapi-sdk-go/blob/v3_main/doc/channel.md), [reply API](https://open.larksuite.com/document/server-docs/im-v1/message/reply) |
| `lark-webhook` | Companion app | Keep the custom webhook robot sender. Use the Lark custom app entry for receiving. [Lark app versus custom bot](https://open.larksuite.com/document/home/interactive-session-based-robot/subscribe-to-user-group-entry-events-and-send) |
| `dingding` | Companion app | Keep the custom webhook robot sender. An app robot with Stream Mode can receive chatbot messages and use the provider-authorized session reply within its window. [Stream Mode SDK](https://github.com/open-dingtalk/dingtalk-stream-sdk-go) |
| `line` | Two-way with Messaging API | Signed webhook event and short-lived reply token. Use a permitted provider push to the same conversation if documented for the configured mode. Expired tokens without a permitted alternative fail. [Signature verification](https://developers.line.biz/en/docs/messaging-api/verify-webhook-signature), [reply tokens](https://developers.line.biz/en/reference/messaging-api/#send-reply-message) |
| `line-notify` | Retired | The LINE Messaging API bot is the supported successor. [Retirement](https://notify-bot.line.me/) |
| `wechat` | Two-way with Official Account | Receive Official Account callbacks with signature and configured encryption checks. Use customer-service text replies only for approved account capabilities and within the allowed window. [Official Account customer service API](https://developers.weixin.qq.com/doc/service/api/customer/message/api_sendcustommessage) |
| `viber` | Two-way with commercial bot | Signed bot callback and text message to the original sender. Account must be approved and the recipient eligible under provider rules. [Bot API](https://developers.viber.com/docs/api/rest-bot-api/) |
| `whatsapp` | New provider implementation | Replace the unavailable stub with WhatsApp Business Cloud API using explicit business phone, access token and signed webhook. Reply under the customer-service window and platform restrictions. [WhatsApp Business Cloud API](https://developers.facebook.com/documentation/business-messaging/whatsapp/overview) |
| `twitter` | Two-way with approved X API | DM event lookup and conversation send with permissioned user credentials. Migrate to the supported DM API behind the same service ID only after send compatibility verification. [Lookup](https://docs.x.com/x-api/direct-messages/lookup/introduction), [send](https://docs.x.com/x-api/direct-messages/manage/introduction) |
| `reddit` | Restricted capability and companion | Verify approved external chat API access before promising personal Reddit Chat. Provide a distinct Devvit Modmail companion for supported community installs and replies. Modmail has its own conversation scope and cannot impersonate personal chat. [Data API access](https://developers.reddit.com/docs/guides/faq), [Modmail trigger](https://developers.reddit.com/docs/capabilities/server/trigger-events), [Modmail replies](https://developers.reddit.com/docs/api/redditapi/models/classes/ModMailService) |
| `pushbullet` | Two-way companion mode | Keep device-nickname pushes. Account stream notifications plus message lookup can receive explicitly approved chat peers. Reply to the approved peer through the Push API. Filter edits, notification mirroring and self-originated pushes. [Realtime stream](https://docs.pushbullet.com/#realtime-event-stream), [chat](https://docs.pushbullet.com/#chat) |
| `pushbullet-sms` | Conditional | Existing phone relay sends SMS. Require a supported inbound SMS feed that identifies an enrolled device and the remote sender before advertising a two-way mode. No inference from notification mirroring. [Pushbullet API](https://docs.pushbullet.com/) |
| `twilio` | Implemented with SMS number | Validate the inbound message webhook against the public callback URL and configured number. Reply through the same messaging number or an explicitly supported matching service identity. [Messaging webhooks](https://www.twilio.com/docs/usage/webhooks/messaging-webhooks) |
| `plivo` | Two-way with SMS number | Authenticate inbound message callback, match receiving number and remote sender, and send from that same number. [Messaging callbacks](https://www.plivo.com/docs/messaging/concepts/callbacks) |
| `textmagic` | Two-way with SMS number | Receive messages for a dedicated two-way number using the official API or authenticated inbound callback. Bind replies to that number and approved sender. [SMS gateway API](https://www.textmagic.com/sms-gateway-api/) |
| `amazonsns` | Companion SMS provider | SNS is the event transport. For conversations, add AWS End User Messaging SMS using an approved origination number, authenticated SNS delivery and the SMS send API. The existing topic publisher remains a topic publisher. [Inbound AWS SMS](https://docs.aws.amazon.com/end-user-messaging/latest/userguide/nx-sms-send-inbound.html) |
| `mail` | Companion mailbox | Pair SMTP sending with an authenticated IMAP inbox. Fetch newly delivered mail and reply through the saved sender with thread headers. Use the delivered mailbox, verified sender rules and explicit reply allowlist. [IMAP specification](https://datatracker.ietf.org/doc/html/rfc9051) |
| `amazonses` | Companion receipt rule | Pair SES sending with a verified inbound domain and receipt rule. Use authenticated SNS delivery or a trusted relay with access to the original message. Keep MIME and sender checks common with mailbox rules. [SES receiving options](https://docs.aws.amazon.com/ses/latest/dg/receiving-email-action.html) |
| `mailgun` | Companion inbound route | Use authenticated Mailgun routes for inbound email and the corresponding sending domain for replies. Verify message envelope and sender policy before triggering. [Mailgun inbound routes](https://documentation.mailgun.com/docs/mailgun/user-manual/receive-forward-store/routes) |
| `sendgrid` | Companion Inbound Parse | Use a dedicated inbound domain and verified Parse Webhook or authenticated relay, based on supported authentication. Send threaded responses via the configured sender. [Inbound Parse](https://www.twilio.com/docs/sendgrid/for-developers/parsing-email/inbound-email) |
| `mailtrap` | Companion mailbox | Pair production sending with a Mailtrap Inbound inbox, signed event and message API. Sandbox test inbox messages do not establish production reply authority. [Mailtrap Inbound](https://feedback.mailtrap.io/en/changelog/inbound-is-generally-available) |
| `http` | Companion bridge | Keep outbound webhook delivery. For two-way integrations, configure a signed inbound bridge plus an approved fixed response endpoint. Match bridge identity and conversation locally. Incoming data cannot nominate a URL. |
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
