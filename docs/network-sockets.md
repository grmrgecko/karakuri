# Network socket nodes

Create TCP, UDP, or WebSocket connections under **Settings > Connections**,
then select them in Network flow nodes. Multiple flows can share one
connection. Disabling a flow removes its subscription; disabling or editing a
connection closes its active sockets, and input triggers resubscribe once the
updated connection starts.

| Node | Role |
| --- | --- |
| TCP In | Starts a run for each framed message received on the stream. |
| TCP Out | Writes to a client peer, one incoming listener session, or all listener sessions. |
| TCP Request | Opens a dedicated socket, sends one request, and reads one bounded response. |
| UDP In | Starts a run for each incoming datagram (including empty datagrams). |
| UDP Out | Sends one datagram from the connection's bound socket. |
| WebSocket In | Starts a run for each incoming text or binary WebSocket message. |
| WebSocket Out | Writes one text or binary frame to a client peer, one listener session, or all listener sessions. |

Socket nodes execute on the Karakuri server and can reach LAN hosts. A
successful write confirms the OS transport accepted the bytes, not that the
remote device acted on them. Output and request nodes provide `out` and `error`
branches and never retry automatically, even if a retry policy is set on the
node. A failed write or broadcast may already have delivered data to some
peers.

## TCP settings and framing

- **Client** mode connects to `host:port` and reconnects after disconnects.
- **Listener** mode binds a local address and accepts incoming sessions.
- **Request only** mode stores endpoint and TLS settings without holding an
  idle connection open, for use with **TCP Request**. Neither **TCP In** nor
  **TCP Out** can use a request-only connection, and **TCP Request** cannot use
  a listener connection.

Input framing on a shared TCP connection supports four modes:

- `chunks`: each transport read emits a message with arbitrary chunk boundaries.
- `delimiter`: escaped byte sequences such as `\n`, `\r\n`, or `\x00` delimit
  frames. Enable **Include delimiter** to keep delimiter bytes in the payload;
  the frame byte cap always counts delimiter bytes.
- `fixed`: fixed frame length measured in bytes.
- `close`: an orderly EOF from the peer terminates one message.

Delimiter and fixed modes reject partial trailing frames at EOF, and frames
exceeding the byte limit close the peer connection. **TCP Out** can append
escaped delimiter bytes and close the session after sending; it does not queue
or replay writes while disconnected.

**TCP Request** opens a fresh socket per execution so concurrent calls never
mix responses. Responses end on a delimiter, fixed byte count, peer close, or
idle gap after the first response byte. A single overall timeout bounds
connect, TLS handshake, write, and read (an idle gap does not extend it).
Enable **Close write side** to half-close the send stream after writing while
reading the response. On success, the node replaces the payload and socket
metadata while keeping the incoming topic, other metadata, and message group.

## UDP settings

Choose `udp4` or `udp6` and a bind address (defaults to a loopback address with
an OS-assigned port). **UDP In** and **UDP Out** share that bound socket. Set a
default destination on the connection or a `host:port` destination on **UDP
Out** (which supports `{{ }}` expressions).

Setting **UDP Out** to reply sends back to the incoming message's
`remote_address` from the bound source port after verifying the message's
`socket_connection_id` matches. UDP is connectionless and unacknowledged: each
payload is a single datagram, oversized datagrams are dropped without
splitting, and separate datagrams are never merged.

For multicast, configure a group IP matching the address family, an optional
interface name, TTL/hop limit, and loopback setting. To receive multicast on a
non-loopback interface, bind a wildcard address such as `0.0.0.0:9000`. IPv4
broadcast requires enabling **Allow IPv4 broadcast**; IPv6 supports multicast
only.

## WebSocket settings

- **Client** mode connects to a `ws://` or `wss://` URL with optional encrypted
  headers JSON and subprotocols. Redirects are rejected. Put authentication
  headers in the headers JSON field instead of embedding credentials in the
  URL.
- **Listener** mode binds its own HTTP/HTTPS port and exact path (default
  `/ws`), separate from Karakuri's main WebSocket endpoint.

An optional listener bearer token requires `Authorization: Bearer <token>`. An
empty allowed-origins list enforces same-origin checks; add origin host
patterns to permit cross-origin browsers. Because non-browser clients often
omit the `Origin` header, configure a bearer token when authentication is
needed. Listeners negotiate configured subprotocols, and the session cap counts
in-progress HTTP/TLS handshakes alongside active sockets.

TLS accepts inline PEM CA certificates, client/server certificates, and private
keys (listener TLS requires both a certificate and key; minimum TLS 1.2).
Client TLS verifies against system roots or the custom CA, with an optional
server-name override. Private keys, client headers, and listener tokens are
encrypted at rest and returned masked; saving a masked placeholder preserves
the stored secret.

## Payloads and replies

Input and output formats support `Text` (string), `Binary` (raw bytes),
`Base64` (base64 string), and `JSON` (object, array, or scalar). Malformed
incoming JSON logs an error and drops the frame. Decoded remote JSON populates
the message payload only and cannot alter message IDs, split/join groups, or
routing. On WebSockets, `Binary` and `Base64` send binary frames while `Text`
and `JSON` send text frames. Input nodes accept a **Test payload** for draft
tests without network traffic (use base64 text for binary test payloads).

Incoming messages set these metadata fields:

| Key | Value |
| --- | --- |
| `socket_connection_id` | Connection UUID |
| `socket_session_id` | Transient TCP or WebSocket session UUID (empty for UDP and TCP Request) |
| `socket_protocol` | `tcp`, `udp`, or `websocket` |
| `remote_address` | Peer `host:port` |
| `local_address` | Local bound `host:port` |
| `socket_frame_type` | `text` or `binary` (TCP and UDP deliver raw bytes) |

Preserve these metadata keys when replying to an incoming session. Output
target modes:

- **Configured peer**: sends to a client connection's remote peer.
- **Incoming peer / session**: verifies both the connection ID and active
  session ID; stale or mismatched sessions fail cleanly without falling back to
  another peer or broadcasting.
- **All listener sessions**: broadcasts to every connected listener session
  (only when explicitly selected).

## Limits and lifecycle

- **Frame and response size**: TCP and WebSocket default to 64 KiB (up to 1 MiB
  max); TCP Request caps at its connection's limit if lower. UDP defaults to
  and caps at 65,507 bytes.
- **Sessions**: default 16, maximum 64 per connection.
- **Timeouts**: connect, write, and reconnect intervals must be positive and at
  most 120 seconds. TCP Request defaults to a 30-second overall timeout and
  200 ms idle gap.
- **Subscriptions and queues**: up to 64 subscriptions per connection, each
  buffering up to 32 frames and 4 MiB. When a flow falls behind, full queues
  drop new frames and log an error so slow flows never stall socket reads.
  Standard per-flow concurrent-run limits also apply.

Editing or replacing a connection discards queued frames and retires all
session IDs. Canceling a run interrupts in-flight writes and closes its TCP
Request socket. Active sockets, subscriptions, and queues do not survive a
server restart.
