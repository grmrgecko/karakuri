# AI nodes

Karakuri's AI nodes split model selection, prompt execution, tools, and memory
into separate composable nodes connected by typed wires. An **AI Model** node
selects a provider and model (`ai-model`), **Tool** and **MCP Tools** nodes
define callable tools (`ai-tool`), an **AI Memory** node attaches conversation
history and recall (`ai-memory`), and an **AI Agent** or **AI Basic Chain**
node runs the prompt. Typed sockets prevent mismatched wiring at edit time.

## Provider connections

Add AI providers once under **Settings > Connections** using the **AI
Provider** connection kind, then reuse them across flows. Selecting a provider
fills **Base URL** with its default endpoint unless you already typed a custom
URL, and clicking **Test** verifies connectivity by listing available models.
Plugins can register additional providers.

| Provider | Intended for | Notes |
| --- | --- | --- |
| OpenAI | `api.openai.com` or a ChatGPT subscription | Supports an API key or ChatGPT account sign-in (below). Custom base URLs must implement the Responses API (`/responses`); use **OpenAI-compatible server** for chat-completions endpoints. |
| OpenAI-compatible server | LM Studio, llama-swap, vLLM, LocalAI, OpenRouter (`https://openrouter.ai/api/v1`) | Defaults to `http://localhost:9292/v1`. Include any version prefix (such as `http://localhost:1234/v1` for LM Studio). API key is optional. |
| Anthropic | `api.anthropic.com` | API key required. Does not provide an embeddings API. |
| Google Gemini | `generativelanguage.googleapis.com` | API key required. |
| Ollama | Local or remote Ollama server | Defaults to `http://localhost:11434/v1` (`/v1` is appended automatically if omitted). |
| Hermes Agent | Local or remote Hermes profile gateway | API key required. Hermes manages its own tools and memory, so Hermes models cannot be wired to Karakuri Tools or Memory sockets. |

Every AI provider connection has an optional **Context window** setting. Leave
it blank to auto-detect where supported; set it explicitly for Ollama, which
otherwise silently truncates to `num_ctx`. See
[Context compaction](#context-compaction).

MCP servers use their own **MCP** connection kind because they supply tools
instead of language models.

### Model limits

Karakuri ships a catalog of context windows and maximum output token limits per
provider and model, and refreshes it hourly from `ai.model_catalog_url` in
`config.yaml` (see [Server configuration](configuration.md)). OpenAI,
Anthropic, Gemini, and known OpenAI-compatible gateways (such as OpenRouter)
are matched automatically; local servers are usually absent from the catalog.

When **Max tokens** is left blank on an **AI Model** node, Karakuri requests
the model's cataloged output limit (or 32,000 tokens if unlisted), reduced when
needed so prompt plus reply fit inside the context window (never below 1,024
tokens). Set **Max tokens** explicitly to override this. OpenAI connections
authenticated with a ChatGPT subscription let OpenAI choose the reply limit.

### Signing in with a ChatGPT account

Under the OpenAI provider, set **Authentication** to **ChatGPT account
(Codex)** to bill requests against a ChatGPT Plus or Pro subscription. Click
**Sign in with ChatGPT** to complete login in a new tab, or click **Import
Codex auth file** and paste `~/.codex/auth.json` when interactive browser login
is unavailable. Saving tests the session before closing, encrypts the tokens at
rest, and renews them automatically. The model picker lists models available to
the subscription (`gpt-5`, `gpt-5-codex`, etc.). If the server stays offline
long enough for the session to expire, edit the connection and sign in again.

## The AI Model node

**AI Model** selects a provider connection, model ID, sampling parameters
(temperature, max tokens), and reasoning settings, outputting an `ai-model`
value. The model dropdown autocompletes from the provider's model list
(refreshed every few minutes), and also accepts typed model IDs for unlisted
models. One **AI Model** node can wire into multiple agents so you can swap
models in one place.

- **Reasoning effort** chooses a provider's named reasoning level.
- **Reasoning budget** sets an explicit thinking token budget for older
  Anthropic models and Gemini 2.5.

Configure either effort or budget, never both. Anthropic requires the thinking
budget to be smaller than max tokens; if **Max tokens** is unset and the budget
meets or exceeds the cataloged limit, Karakuri adds 4,096 tokens on top.
Reasoning state carries across tool-call rounds. Unsupported effort levels or
budgets fail the call explicitly without silent fallback.

Anthropic reasoning requests omit `temperature` because Anthropic rejects
sampling controls alongside thinking. Karakuri also omits `temperature` for
Claude models newer than Opus 4.6 that reject it, while continuing to send it
to older Claude models and non-Claude models behind gateways.

**Context window**, **Automatic compaction** (enabled by default), and
**Compaction buffer** (a percentage like `20%` or a token count) control
[context compaction](#context-compaction) for this model, overriding the
connection's context window setting.

## The AI Agent node

**AI Agent** sends a prompt or conversation to an **AI Model** and runs any
tool calls the model requests until it produces a final reply. Wiring **Tools**
or **Memory** rejects models whose provider does not support Karakuri tools
(Hermes models work when both sockets are unwired).

- **Model**: required permanent `ai-model` socket (one wire).
- **Tools**: optional permanent `ai-tool` socket accepting any number of wires.
- **Input mode**:
  - **Prompt**: renders one configured user-message template with `{{ }}`
    expressions.
  - **Transcript**: renders a configured list of User, Assistant, Tool, and
    System messages with `{{ }}` expressions.
  - **Input**: reads the incoming message payload directly (a string becomes a
    user message; an array of `{role, text}` objects or an object's `transcript`
    field becomes the conversation, ignoring any incoming system entries so the
    node's **System prompt** always governs). Incoming transcript text is never
    re-evaluated for `{{ }}` expressions.
  The Input mode selector and configured Prompt/Transcript fields cannot be
  exposed as value parameter sockets.
- **Attach binary payload as image**: attaches the incoming message's binary
  payload (such as a camera frame or screenshot) as an image using its declared
  MIME type (`meta.mime`, `meta.content_type`, or `meta.format`). Bytes without
  a declared MIME type fail the node.
- **Images**: permanent `image` socket accepting any number of wires from
  **Image** parser nodes (in the **Parsers** folder), sent in wire order after
  any attached binary payload. Refer to images by position in your prompt (for
  example, "image 1 is the driveway camera, image 2 is the porch").
- **Response format**: setting **JSON** requests a JSON object and decodes the
  output port as `object`. If the first reply is invalid JSON, Karakuri sends
  the parse error back to the model for one repair attempt.
- **Response schema** (JSON mode): validates the JSON reply against a JSON
  Schema (enforced natively on OpenAI-compatible providers and on Gemini when
  no tools are attached, included in the system prompt elsewhere, and always
  checked by Karakuri for types, `required`, `properties`, `items`, and `enum`).
  Replies that still fail after one repair attempt route to `error`.
- **Max iterations**: caps tool-loop rounds so a looping model fails instead of
  spending unbounded tokens.

Tool execution failures are returned to the model as tool error results so the
model can recover; they do not fail the agent node. Provider failures (bad API
key, missing model, unreachable host) fail the node onto `error` and are
retryable.

The final answer becomes the output payload. Metadata includes `model`,
accumulated `usage` (input, output, `cached_input_tokens`, and
`cache_write_input_tokens` across all rounds), and `tool_calls` (arguments and
results for every call). Prompt caching is used automatically on OpenAI,
Anthropic, and Gemini when model, system prompt, tools, and prefix messages
match.

When the **Response** output port (`transcript`) is wired, it emits an object
containing:

- `transcript`: replayable message history (prior turns, rendered prompt, tool
  calls and results, and final reply, omitting the system prompt so downstream
  nodes apply their own). Readable reasoning is stored as `reasoning_summary`,
  and encrypted/signed reasoning stays in `opaque_state` (re-sent only to the
  provider that produced it).
- `responses`: raw provider responses in call order (including tool rounds and
  JSON repairs; streamed calls store their event list).
- Session/cache state such as `session_id` (Hermes) and `cache_key`.

Pass the complete **Response** object to subsequent AI nodes or back to **HA
Assist**'s Response input so session and reasoning state are preserved. Images
are recorded only as counts in transcript history so image bytes are not
duplicated across turns.

For **HA Assist**'s **AI decides** follow-up mode, configure JSON response
format with a schema requiring a `response` string and a
`continue_conversation` boolean. HA Assist speaks `response`, passes the
boolean to Home Assistant, and retains the full object for the next turn (when
streaming, text is held until the JSON object completes while tool progress
streams live).

Enabling **Stream** changes the **Response** port type from `object` to
`ai-stream`, emitting `content.delta` and provider progress events (such as
Hermes `tool.progress` events) followed by a final `response.completed` event
carrying both `output` and the complete `response` object.

### Context compaction

When a conversation approaches the model's context window, Karakuri summarizes
older turns instead of failing with a context-overflow error. Compaction
applies to **AI Agent** (including its node chat) and **Kuri**; **AI Basic
Chain** does not run compaction.

Before each model request (including tool rounds), Karakuri estimates prompt
tokens. When the prompt exceeds `window - buffer` (default buffer: 15% of the
window, raised to at least `min(16,000, window / 4)` tokens), Karakuri asks the
same model for a structured summary covering objective, requirements,
decisions, current state, next step, and key context. The most recent exchange
is preserved verbatim (up to `min(15,000, window / 4)` tokens), and the summary
replaces older turns. Compaction runs only if it can reclaim at least 1,000
tokens or 5% of the window, and never summarizes the system prompt or tool
definitions. If a provider still rejects a request for length, Karakuri
compacts once and retries; a second rejection fails the node.

The effective context window comes from the first available source:

1. **AI Model** node's **Context window**
2. **AI Provider** connection's **Context window**
3. Value reported by the provider or parsed from an overflow error (OpenRouter,
   vLLM, llama.cpp, llama-swap, and Gemini report windows; Ollama does not)
4. Bundled/updated [model limits](#model-limits) catalog

Malformed tool-call JSON arguments are never executed; Karakuri returns an
error message to the model quoting the start of the bad arguments (noting if
output truncation cut off the call) so it can retry.

Compaction token usage is added to `usage`, compaction records (`{reason,
before_tokens, after_tokens}`) appear in `meta.compactions` and on the Response
object, and streamed agents emit `context.compacted`. Providers that manage
their own conversation state (such as Hermes) are never compacted.

## Testing an AI node in chat

Click **Chat** on the title bar of an **AI Agent** or **AI Basic Chain** node
on the canvas to open a movable, resizable chat window using that node's exact
model, tools, memory, images, and response settings.

Each message you type enters on **In** as a string (available via
`{{ payload }}` in Prompt or Transcript mode, or sent directly in Input mode).
Draft edits autosave before each turn. Only the selected node, its value
inputs, and its tool branches run; downstream output/error branches do not run,
and last-run history and deployed versions are untouched. Tool calls and memory
writes are real, while flow/run variables and node stores start empty per turn.
Clicking **New chat** clears the browser conversation without deleting memories
already saved to an **AI Memory** store.

Replies stream live with expandable tool calls, a collapsed **Reasoning**
section when available, and **Context compacted** dividers (for **AI Agent**).
Clicking **Stop**, disconnecting, or hitting the 5-minute turn limit cancels
the turn and drops that partial turn from history. Chat runs the node once
without node-level retries (tool branches keep their own retry policies). Turn
off **Attach binary payload as image** when testing in chat, as the text box
cannot send binary payloads.

## The AI Basic Chain node

**AI Basic Chain** sends a single prompt or transcript to an **AI Model**
without Karakuri tools or memory. It shares Prompt, Transcript, System prompt,
Image, and JSON response controls with **AI Agent**. Use it for single-turn
requests without a tool loop, or for Hermes Agent profiles (which manage their
own skills, memory, MCP servers, and tools).

To connect a Hermes profile, enable the API server in the profile's `.env` and
restart that profile's gateway:

```dotenv
API_SERVER_ENABLED=true
API_SERVER_KEY=<a random secret>
```

Then add an **AI Provider** connection with **Provider** set to **Hermes
Agent** (default base URL `http://localhost:8642/v1`), paste the key, and test
it. Wire an **AI Model** using that connection into **AI Basic Chain** (or into
**AI Agent** with no Tools or Memory wires). When **Response** is wired,
`transcript` includes Hermes's internal tool calls (at the cost of one extra
request to Hermes), and `session_id` continues the Hermes session across turns.

## Tool nodes

Tool nodes output `ai-tool` values describing tool names, descriptions, JSON
Schemas, and execution handlers. Write clear descriptions explaining when the
model should call each tool. Tool names must be unique across all tools wired
to one agent (and unique per graph for **Tool** nodes), using 1 to 64
characters (`a-z`, `A-Z`, `0-9`, `_`, `-`):

- **MCP Tools**: exposes tools from an MCP server connection live, with
  include/exclude filters and an optional name prefix to avoid collisions
  between servers.
- **Tool**: turns any flow branch (scripts, HTTP requests, Home Assistant
  calls, remote-agent commands) into a callable tool.

## The Tool node

Configure a name, description, and **argument list** (name, type, description,
required flag), from which Karakuri builds the tool's JSON Schema.

Ports on a **Tool** node:

- **Call** (output): fires when the model invokes the tool, carrying the
  arguments object as `payload`. Wire your tool branch downstream from here.
- **Return** (bottom input): wire the branch's final node back into **Return**
  to send its message back to the model as the tool result (this loop is valid
  in flow graphs).
- **Argument outputs** (`arg:<id>`): one typed value output per declared
  argument. Wire them into parameter ports on nodes inside the tool branch
  (valid only inside that branch), or read `payload.<arg>` in a script.

Returning a binary payload with a declared image MIME type sends the image
directly to the model (for example, wrapping an agent screenshot node as a
vision tool); untyped binary payloads return an error to the model.

Concurrent tool calls are isolated from each other and recorded node-by-node in
run history. An unhandled error inside a tool branch is returned to the model
as the tool's error result instead of failing the flow run; wire a node's
`error` port into **Return** if you want to format errors yourself. **Timeout**
caps each call and reports `timed out` to the model if **Return** is not
reached. Deployment requires both **Call** and **Return** wired and a unique
tool name.

## Memory

Create named memory stores under **Settings > Memory** to persist conversation
transcripts and long-term facts across runs and flows.

Recall blends keyword matching, vector similarity, importance, and recency
decay (controlled by the store's halflife). Vector similarity requires an
embedding connection and model (OpenAI, OpenAI-compatible, Ollama, or Gemini;
Anthropic has no embeddings API). Keyword search finds new entries immediately,
while embeddings index asynchronously within seconds. Changing the embedding
model re-indexes existing entries in the background; if an embedding call
fails, entries remain keyword-searchable and retry on the next store load.

**AI Memory** emits an `ai-memory` value for an **AI Agent**'s **Memory**
socket:

- **Session**: template rendered against the incoming message (such as
  `{{ payload.user }}`) to isolate conversations per user or room, or leave
  empty for a shared session. Session-only memories never leak across sessions.
- **Transcript window**: number of prior turns replayed ahead of the new prompt
  (always aligned to start on a user turn; oldest turns trim first when
  transcript caps are reached).
- **Recalled memories**: number of relevant facts injected into the system
  prompt with timestamps. Enable **Recall from conversations** to search past
  transcripts as well.
- **Diversify results** (`rerank`): considers extra candidates and removes
  near-duplicate memories while preserving relevance scores. Also applies to
  the agent's built-in `recall` tool.
- **Offer remember and recall tools**: exposes built-in `remember` (text,
  importance, tags, session-only) and `recall` (query, limit) tools directly to
  the agent.
- **Save conversations**: appends each prompt and final answer to the session
  transcript.

Agent metadata includes `memory` (store, session, and recalled count). You can
browse, search, edit, and delete memories or clear sessions under **Settings >
Memory** (clearing the default unnamed session removes its transcript while
keeping global facts).

Two standalone flow nodes access memory stores without an agent:

- **Remember** (`memory-remember`): saves text with optional session,
  importance, tags, and TTL (hours), passing the incoming message through.
- **Recall** (`memory-recall`): searches a store (with optional **Diversify
  results**) and emits matching memories as `[{text, score, kind, importance,
  created_at, tags?, session?}]`.

## The MCP Call node

**MCP Call** invokes a single tool on an MCP connection directly inside a flow
without a language model. Arguments support `{{ }}` expressions, and tool
failures route to the node's `error` output.

## Guardrails

**AI Guardrail** checks text and routes it; **AI Sanitize** redacts sensitive
matches. Both inspect the **Text** template (such as `{{ payload.prompt }}`) or
fall back to the incoming payload as text.

**AI Guardrail** routes clean text to **Pass** unchanged and flagged text to
**Fail** with `meta.guardrail.violations`
(`[{check, kind?, match?, reason?, confidence?}]`). Failing a check is normal
routing; `error` is reserved for provider errors or invalid regexes. Available
checks:

- **Blocked keywords**: case-insensitive substring matches.
- **PII**: email, phone, credit card (Luhn-verified), SSN, IP address, and IBAN
  (select specific types or leave empty for all).
- **Secret keys**: AWS keys, GitHub/Slack/OpenAI/Google tokens, JWTs, PEM keys,
  `password:`/`api_key=` assignments, and high-entropy strings (tuned via
  **Secrets sensitivity**; matched secrets are masked in violation records).
- **URLs**: restricts schemes (default `https, http`) and allowed domains (plus
  subdomains; `evilexample.com` will not match `example.com`).
- **Custom patterns**: Go regular expressions, one per line.
- **Model-scored checks** (`jailbreak`, `nsfw`, `topic`): runs a single model
  call covering all enabled model checks and flags anything at or above
  **Confidence threshold** (default `0.7`). `topic` takes an **Allowed scope**
  description. Enabling any model check adds a required **Model** socket.

**AI Sanitize** replaces matched spans with placeholders (`[email]`,
`[secret]`, `[url]`, `[redacted]`), combining overlapping matches into the
widest span. PII and secret keys are enabled by default; URLs, keywords, and
custom patterns are opt-in. It outputs the sanitized string and records counts
in `meta.sanitized`. It never calls a language model.

## Extracting, classifying, and summarizing

These nodes run structured single-purpose tasks using a wired **Model** socket
and a **Text** template (defaulting to the payload):

- **AI Extract**: extracts declared attributes (configured with the same
  name/type/description/required editor as Tool arguments) into a JSON object
  output (`object`), with `model` and `usage` in metadata. Missing optional
  attributes are omitted; if a required attribute is absent from the text, the
  node routes to `error` instead of guessing.
- **AI Classify**: routes incoming messages unchanged to a dynamic output port
  for each entry in **Categories** (or **Other** if none fit), adding
  `meta.classification` (`category`, `confidence`, `reason`). Use
  **Instructions** to clarify boundaries when category names alone are
  ambiguous.
- **AI Summarize**: splits long text into chunks (controlled by **Chunk
  size**), summarizes each sequentially, and combines partial summaries until
  one remains (up to 64 calls and 8 combine rounds). Metadata includes model,
  total usage, chunk count, call count, and combine rounds. For short inputs
  that fit in one call, use **AI Basic Chain**.

## Retrieval-augmented generation (RAG)

To use a memory store as a document knowledge base, create a store under
**Settings > Memory** with an embedding model, **recency weight 0** (so
reference docs do not decay), and **no fact cap**.

**Ingest** packs paragraphs into chunks up to **Chunk size** (default 1,200
bytes) with **Overlap** (default 150 bytes, max half of chunk size) and tags
each chunk with **Source**. Re-ingesting the same source replaces its previous
chunks atomically (so `file-watch -> file-read -> Ingest` stays in sync without
duplicates), ingesting empty text deletes that source, and a failed ingest
leaves the previous version intact.

For PDF, DOCX, and ODT files, pipe binary bytes through the **Document** parser
node (in **Parsers**) before **Ingest**. **From file type** detects format from
`meta.mime` or the extension in `meta.path` and rejects untyped bytes. Scanned
image-only PDFs require OCR and fail with an explanatory message.

To query ingested documents:

- Wire an **AI Memory** node on that store into an **AI Agent** (turn **Save
  conversations** off if you want the knowledge base to stay read-only).
- Or use **Recall** in a flow to retrieve `[{text, score, kind, importance,
  created_at, tags?, session?}]` for custom prompts or routing.

## Wiring notes for flow graph JSON

When authoring flow graphs directly (for example via MCP):

- **Port fields**: `param:model`, `param:tools`, `param:memory`, and
  `param:images` are permanent value input ports, never listed in a node's
  `params` array. Wire them with `"kind": "value"` edges (`param:tools` and
  `param:images` accept multiple wires in order).
- **Non-parameterizable fields**: `input_mode`, `prompt`, and `transcript`
  cannot be exposed via `params`.
- **Pure value sources**: value edges must come from a `pure` node; because
  `ai-agent` is not pure, its `transcript` output cannot feed another node's
  value input directly.
- **AI Memory config**: `store` (name or UUID), `session`, `window`, `recall`,
  `recall_turns`, `rerank`, `tools`, and `save`.
- **AI Guardrail `param:model`**: exists and is required only when
  `model_checks` includes at least one of `jailbreak`, `nsfw`, or `topic`
  (comma-separated).
- **AI Classify ports**: comma-separated `categories` create output handles
  `cat:<lowercased name>` (for example, `"Urgent, Newsletter"` produces
  `cat:urgent` and `cat:newsletter`), alongside fixed `other` and `error`
  outputs.
- **Tool node wiring**: wire `out` to `param:tools` (value edge), `call` to the
  tool branch (message edge), and the branch end back to `return` (message
  edge). Each entry `{"id": "city"}` in `tool_args` exposes value output
  `arg:city` for wiring to branch nodes' `param:<field>` ports.

## Editing dashboards and flows with AI

**Kuri** is Karakuri's built-in editor assistant. Both the flow and dashboard
editors display an **Ask Kuri** button when you can read connections and at
least one enabled, connected AI provider supports Karakuri tools (Hermes is
excluded because it manages its own tools). Pick a connection and model (or
type a custom model ID); your selection persists in your user profile across
reloads and both editors.

Kuri streams replies rendered as Markdown (with raw HTML and unsafe links
stripped, plus a copy-as-Markdown button) alongside expandable tool calls and
collapsible **Reasoning** blocks. Your own messages and tool payloads display
as plain text. Opening Kuri on a flow saves pending canvas edits first, and
successful Kuri edits refresh the open editor live while keeping the canvas
usable behind the floating window. Kuri edits the active flow (including local
subgraphs; open shared subflows in their own tab) or active dashboard.

Kuri uses the same [context compaction](#context-compaction) as **AI Agent**
with a **Context compacted** divider in chat. Because Kuri's instructions and
tool schemas use about 18,000 tokens, smaller context windows (such as
32k models) compact more frequently.

Permissions and safety controls:

- Kuri acts with your exact account permissions and can edit only the currently
  open document (while still reading catalogs, connections, states, devices,
  and other accessible documents via read-only lookup tools).
- **Allow deployment and execution** is off by default and resets on **New
  chat** or model change. While off, Kuri cannot deploy, enable/disable flows,
  run tests, or send live dashboard commands (version restore is a draft edit
  and remains allowed). Even when enabled, Kuri cannot exceed your account's
  permissions, send direct device commands, edit sharing, or change
  connections.
- On dashboards, `render_dashboard` captures screenshots of the draft or
  deployed view; vision-capable models inspect the latest screenshot directly
  (earlier screenshots stay visible in chat history without being re-sent).
- Changes from the browser, MCP, and Kuri share one draft with conflict
  detection. Review Kuri's edits before deploying.

Window controls and limits:

- Drag the title bar to move or the bottom-right corner to resize (or focus
  either handle and use arrow keys with optional Shift). Position, size,
  scroll, and expanded tool calls persist until you leave or reload the page;
  `Escape` closes the window when focused and idle.
- You can compose your next message while a turn is running; your text stays in
  the box until you send it after the active turn finishes or stops.
- Clicking **Stop** cancels the in-flight request (edits already written stay
  in the draft, and partial stopped turns are omitted from future model
  context). Turns cap at 50 model rounds and 5 minutes; at the round limit or
  on error, completed steps stay in context so you can ask Kuri to continue. If
  a reply hits the output token cap, Kuri retries in smaller chunks up to three
  times in a row.

### Editor turn traces

For troubleshooting Kuri, set `mcp.assistant_trace_dir` in `config.yaml` and
restart Karakuri. Each turn writes a `0600` NDJSON file containing prompts,
instructions, tool schemas, raw provider responses (recorded before tool
execution), tool calls and results, timings, and completion status, while
omitting HTTP authorization headers. Each trace caps at 32 MiB (logging
`trace.truncated` while the turn continues). Because traces hold full
conversation and tool data, delete them manually when finished and clear
`mcp.assistant_trace_dir` afterward.
