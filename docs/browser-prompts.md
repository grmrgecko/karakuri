# Browser prompts

**Browser prompt** (`browser-prompt`, in the **Utility** folder) opens a
question in a remote agent user's default browser and pauses the incoming
message until someone clicks a button. Other parallel branches in the flow keep
running. When a button is clicked, the held message continues out through that
button's output port; an unwired button port ends that branch.

## Configuring a question

Select a remote agent that advertises **Open URL** and runs inside an
interactive desktop session. If `server.base_url` is not reachable from that
agent's machine, set **Browser base URL** to an `http://` or `https://` origin
with no path (for a remote host, use the server's LAN IP or DNS name instead of
`localhost`). No agent update and no Karakuri login in that browser are
required.

**Title** and **Instructions** both support `{{ }}` expressions evaluated
against the incoming message:

```markdown
# Pump needs attention

The action failed: {{meta.error}}

1. Check the cable shown below.
2. Reconnect it and choose Retry, or choose Bypass to continue without this step.

![Cable location](attachment:cable.jpg)

[Service instructions](attachment:service-guide.pdf)
```

**Instructions** opens in a Markdown editor with syntax highlighting (including
fenced JavaScript, JSON, Python, shell, and YAML blocks), line numbers,
undo/redo, Find & replace, and `Ctrl/Cmd+Enter` to save. The Write and Preview
tabs share one document and preserve your cursor and undo history.

Use **Attach image or file** (or paste/drop a file) to insert an attachment
reference at the cursor. **Embed** inserts an inline image, **Link** inserts a
download link, and **Remove** deletes the attachment along with its references.
PNG, JPEG, GIF, and WebP files embed inline (image bytes are verified against
their declared format); all other file types, including SVG and HTML, serve as
downloads.

Attachments are stored inside the node configuration, so drafts, deployed
versions, and exported flow JSON files carry them along. Limits:

- Up to 20 attachments per node (8 MiB each, 32 MiB total decoded data).
- Rendered instructions up to 64 KiB; title up to 1024 UTF-8 bytes.
- Each saved flow version stores its own copy of attachment bytes.

## Buttons and feedback

New nodes start with **Retry**, **Bypass**, and **Stop** buttons, which you can
rename, reorder, or replace (1 to 12 buttons per node; `error` is reserved for
failures). Each button's **Output ID** is its stable edge handle: renaming a
label or reordering buttons keeps edges intact, while changing an Output ID
requires rewiring and deleting a wired button invalidates its edge.

Button names carry no built-in behavior; your wiring decides what happens next.
Because each node executes at most once per run, wire a **Retry** output to a
downstream retry action or a new run (a back-edge to an already-executed node
will not re-run it). Wire **Bypass** to skip ahead, leave **Stop** unwired to
end the branch, or wire **Stop** to set a flow/global variable to suppress
future prompts.

Enable **Written feedback** to show a text input on the prompt page, and
**Require feedback** to reject empty submissions (capped at 4096 UTF-8 bytes).
Every button output preserves the incoming payload, topic, metadata, message
ID, and group, and adds `meta.browser_prompt`:

```json
{"browser_prompt":{"id":"retry","label":"Retry","text":"Cable reconnected",
 "request_id":"...","answered_at":"2026-10-06T20:00:00Z"}}
```

Any upstream failure metadata remains attached on every button output.

## Timeouts and cancellation

**Answer timeout** defaults to `15m` and accepts `1s` through `24h`. Timeouts,
invalid configuration, disconnected agents, and browser launch failures route
to the **Error** port. Launching the browser process does not guarantee the
page loaded; if the browser cannot reach the server or the user closes the tab,
the prompt eventually times out without selecting a default button.

A pending prompt does not block other runs of the flow. Canceling the run,
disabling or redeploying the flow, or restarting the server invalidates any
unanswered prompt links (pending prompts do not survive restarts). Because the
wait runs on the server, an agent disconnecting after the browser opens does
not cancel the prompt. Standalone node tests are capped at 2 minutes regardless
of **Answer timeout**.

## Prompt link security

Each prompt URL embeds a random single-use token scoped strictly to that
pending question, its attachments, and one response. It grants no Karakuri
login or other API access, and the prompt page shows no app navigation. Treat
an open prompt link like a temporary password. Answered, expired, canceled, or
unknown links return an unavailable page, attachments are served only through
that active link, and submissions with undeclared button IDs are rejected. At
most 128 prompts can be pending server-wide at once; additional requests route
to **Error**.
