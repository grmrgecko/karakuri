# Scripting

The script node runs user code inside an isolated interpreter embedded in
Karakuri, separate from any language runtimes installed on the server host.
Scripts have no package manager, module loader, or host filesystem access. They
receive the incoming message, flow/run/global variables, a mediated HTTP
helper, and (inside server flows) bindings to call eligible flow nodes.

When a script calls another node through the node SDK, that called node runs
with the same permissions and connection access it would have on the canvas.

Each language section below is self-contained so you can jump directly to the
language you are using.

## The sandbox

| Capability | JavaScript | Python | Bash |
| --- | --- | --- | --- |
| Runtime | Built-in ECMAScript interpreter | CPython 3.12 on WebAssembly (WASI) | Built-in Bash interpreter |
| Availability | Always | When `python.wasm` is installed and `script.python_enabled` is true | Always |
| Filesystem | None | Isolated scratch directory only (no symlinks) | None (except `/dev/null`) |
| Processes | None | None | Builtins only; no external commands |
| Raw sockets | None | None | None |
| Environment | None | Four `PYTHON*` runtime variables | Message variables plus `$VARS`, `$FLOW`, and `$GLOBAL` |
| Network | `http()` helper only | `karakuri.get/post/http` only | `http` builtin only |
| Wall clock | Real system clock | Frozen at `2022-01-01` | None |

Release archives, Docker images, and default source builds bundle the 26 MB
CPython WebAssembly module. Builds created with `PYTHON_SCRIPTS=0` omit it; if
selected on such an install, Python scripts fail with a missing-module error.
To add Python support afterward, run `make runtimes` in a source checkout and
copy `build/runtimes/python.wasm` into the installation's `runtimes` directory
(or set `script.python_wasm` in `config.yaml`).

### Limits

Server-wide defaults come from the `script` section of `config.yaml`. The
script node's **Timeout** field overrides `script.timeout` per node.

| Setting | Default | Description |
| --- | --- | --- |
| `script.timeout` | `30` s | Wall-clock execution time limit (exceeding it fails the node) |
| `script.max_output` | `262144` bytes (256 KiB) | Captured console output cap (excess lines are dropped with `... output truncated`) |
| `script.max_http_requests` | `20` | Outbound HTTP requests per execution |
| `script.max_http_response` | `8388608` bytes (8 MiB) | Maximum response body read per HTTP request |
| `script.memory_limit_mb` | `256` MiB | Memory cap per script execution (applied to Python WASI) |
| `script.python_enabled` | `true` | Enable or disable Python execution in script nodes |

### Network policy

`script.network` controls where a script's built-in HTTP helper can connect
(it does not restrict nodes invoked via `nodes` / `node`):

- `full` (default): allows any HTTP/HTTPS destination reachable from the server.
- `bogons`: allows public IP addresses only. Loopback, RFC 1918 private ranges,
  link-local, CGNAT, and other reserved ranges are blocked after DNS resolution
  (including across redirects), preventing access to LAN hosts, local services,
  and cloud metadata endpoints.
- `none`: blocks all outbound HTTP helper calls.

Only `http://` and `https://` URLs are allowed, and up to four redirects are
followed (the fifth redirect is rejected).

## The node

These behaviors apply across JavaScript, Python, and Bash.

### Declaring ports

Configure **Inputs** and **Outputs** on the script node so the editor can check
port types statically. Each port requires an ID (label defaults to the ID; type
defaults to `any`). Leaving both lists empty creates one `any` input and one
`any` output.

The editor enforces port type compatibility (for example, an `object` output
cannot wire into a `string` input). Use `any` when the payload type varies at
runtime.

When multiple outputs are declared, return an object keyed by output port ID.
Each included key sends its value out that branch; omitted keys emit nothing.
Returning a non-object value when multiple outputs are declared fails the node.

### The error branch

Every script node exposes an **Error** output (`err`) unless you declare your
own output with ID `err`. Unhandled failures route to the error port if wired,
or fail the flow run otherwise. On message edges, the node's retry policy runs
first unless the script has already started executing a node call (see
[Calling nodes](#calling-nodes)).

Scripts pulled over value edges are never retried. If a pulled script fails,
the consuming node fails before running and does not use its error branch
(inside an AI tool branch, the failure returns to the model as a tool error).

### Value edges

Wiring a script's output to another node's config parameter runs the script on
demand when the consumer executes and caches the result for the rest of the
run. If a script feeds three parameters in one run, it runs once.

Pulled scripts can invoke only pure nodes (nodes without side effects). Calling
an action node from a pulled script fails before that action runs.

### Calling nodes

Scripts executed by the server flow engine can call eligible catalog nodes via
the `nodes` global (JavaScript and Python) or the `node` builtin (Bash). Every
eligible node is addressable by its canonical ID (such as `base64-encode`) and
by an unambiguous lowerCamelCase alias (such as `base64Encode`):

```js
const a = nodes["base64-encode"](config, { in: msg });
const b = nodes.base64Encode(config, { in: msg });
const c = nodes.call("base64-encode", config, { in: msg });
```

Signature in JavaScript and Python:

```text
nodes.<type>(config, inputs?, options?) -> outputs
nodes.call(type, config, inputs?, options?) -> outputs
```

To pass `options` without `inputs`, pass `undefined`/`null` in JavaScript or
`None` in Python. In Bash, run `node <type> <config-json> [inputs-json
[options-json]]` or `node call <type> ...`.

- `config` (required, `{}` if empty): object using the node's config field IDs.
- `inputs` (optional): object mapping input port IDs to full message objects
  (for example, `{ in: msg }`).
- `options` (optional):
  - `id`: stable invocation ID, required for stateful nodes and unaudited
    contributed nodes. Avoid deriving it from line numbers or loop indices if
    state needs to persist across restarts.
  - `retry`: retry policy object (`max_attempts`, `delay_ms`, `backoff`,
    `max_delay_ms`, `jitter`) for retryable node types.
  - `params`: values for config fields normally supplied via value edges.

A successful call returns a map from each ordinary output port ID to an array
of output messages (empty array if nothing emitted), preserving payload, topic,
metadata, and message grouping. Error ports are omitted because failures raise
errors instead:

```js
const encoded = nodes.base64Encode(
  { property: "payload", target: "payload", encoding: "standard", padding: true },
  { in: msg },
);
return encoded.out[0]?.payload;
```

Calls run synchronously inside the engine without triggering downstream graph
edges. Karakuri validates config and inputs, checks connection access, applies
call-level retries, and records every call in run history. Each call is capped
at 1,000 messages and 1 MiB of JSON result data.

Failed calls throw `NodeCallError` in JavaScript and Python, or print a JSON
error object and exit nonzero in Bash. Error details include `nodeType` /
`node_type`, `invocationId` / `invocation_id`, `sequence`, `attempts`,
`retryable`, `retryAfterMs` / `retry_after_ms`, `details`, and `fatal`
(validation errors report `0` attempts). Catch the error to handle fallbacks,
or let it propagate to fail the script node:

```js
try {
  return nodes.haGetState({ connection: ha, entity_id: "light.kitchen" }).out[0]?.payload;
} catch (error) {
  console.error("state read failed", error.nodeType, error.attempts, error.message);
  return { state: "unknown" };
}
```

Once a script begins executing any node call, Karakuri disables retries on the
outer script node so earlier side effects are never replayed automatically;
configure retries on individual calls instead.

Each script execution can make at most 100 node calls (exceeding this budget
fails the script fatally even if caught). The script's wall-clock timeout
includes time spent inside node calls, including waits (separate from the flow's
run timeout, which excludes durable waits).

Triggers, annotations, link and subflow routers, nested script nodes, fan-in
nodes (`join`, `batch`, `aggregate`), and nodes with non-JSON/non-base64 ports
cannot be called from scripts. Calling an unavailable plugin or agent node type
fails immediately.

Called nodes can read and write run, flow, and global variables. When the
script finishes, Karakuri merges only the keys the script itself modified so
writes performed by called nodes remain intact unless overwritten by the
script. Called nodes see the script's initial variable snapshot, not pending
writes made by the script before the call.

### Editor completion and checks

The flow editor provides autocompletion, signature help, hover docs, and static
diagnostics for `nodes` / `node` calls across JavaScript, Python, and Bash,
generated from the installed node catalog and each node's payload schema. You
can save drafts with diagnostics, while test runs and deployment reject
statically invalid calls. Computed configurations that cannot be checked
statically are validated right before the call runs.

Node SDK helpers and diagnostics are available in server flow script nodes
only; MQTT device scripts, remote-agent scripts, and other editors do not have
them.

### Testing a script

Click **Test** in the script editor to run your code against an editable JSON
input:

```json
{
  "payload": { "example": 1 },
  "topic": "sensors/office",
  "meta": {}
}
```

Include `input`, `vars`, `flow`, or `global` properties to populate named ports
or variable scopes. Test runs use the real sandbox, limits, and network policy,
with two differences: variable writes are displayed without being persisted,
and `nodes` / `node` calls are unavailable. To test a script that invokes
nodes, use an isolated flow-node test (`test_flow_node`) or a flow test run.

### Variable scopes

All three languages expose four variable scopes (default key `payload`, default
scope `msg`):

| Scope | Lifetime | Notes |
| --- | --- | --- |
| `msg` | Current message | Dot paths starting with `topic` or `meta` access those envelope fields; other paths access `payload`. |
| `run` | Current run | Shared across parallel branches (`vars` object). |
| `flow` | Across runs of this flow | Persisted in the database. |
| `global` | Across all flows | Persisted in the database. |

Writes to `flow` and `global` are committed when the script exits successfully
(last-writer-wins if two runs update the same key concurrently). If the script
throws, exits nonzero, or times out, its variable writes are discarded. Once
the script completes cleanly, its writes persist even if the returned value
later fails output-port validation.

---

## JavaScript

JavaScript runs in an embedded ECMAScript interpreter. Your code executes as
the body of a function, so top-level `return` statements work.

### What is available

Modern JavaScript syntax and builtins: `let`/`const`, arrow functions, template
literals, classes, destructuring, spread, `Map`/`Set`, generators, `Symbol`,
`BigInt`, optional chaining (`?.`), nullish coalescing (`??`), `Object.entries`,
`Array.prototype.flat`, `String.prototype.padStart`, `JSON`, `Math`, `Date`
(real system clock), `RegExp`, and `encodeURIComponent`.

Not available: `require`/`import`, `fetch`, `setTimeout`/`setInterval`,
`process`, `Buffer`, `atob`/`btoa`, `TextEncoder`, and `structuredClone`.

Execution is synchronous with no event loop. `await` is a syntax error, and
`http()` blocks until the response arrives.

Predefined globals: `msg`, `payload`, `topic`, `meta`, `input`, `vars`, `flow`,
`global`, `get`, `set`, `http`, `console`, and (in server flows) `nodes`.

### The message

```js
payload          // payload on the first input port
topic            // message topic
meta             // metadata object
msg              // { payload, topic, meta }
input.threshold  // payload on an input port named "threshold"
```

All declared inputs appear in `input` by port ID, and unwired ports are
`undefined`:

```js
const limit = Number(input.threshold ?? 30);
```

These variables are read-only snapshots; mutating `payload` or `msg.payload`
does not modify the outgoing message unless you return it or use `set()`.

### Returning a value

Return a value to set the outgoing payload. Returning `undefined` (or omitting
`return`) passes the incoming payload through unchanged:

```js
return { celsius: reading, hot: reading > 30 };
```

With multiple outputs declared, return an object keyed by port ID:

```js
// Outputs: "hot", "cold"
return reading > 30 ? { hot: reading } : { cold: reading };
```

Values serialize as JSON (objects, arrays, strings, numbers, booleans, and
`null`; functions, class instances, and cyclic references are not supported).
If you both call `set("payload...", ...)` and return a value, the returned
value wins.

### Variables

```js
const count = get("count", "flow") || 0;   // scope defaults to "msg"
set("count", count + 1, "flow");
const temp = get("payload.temperature");
set("payload.tag", "seen");                // modifies outgoing message
set("count", null, "flow");                // null deletes the key
```

You can also read and assign directly on `vars`, `flow`, and `global`:

```js
flow.count = (flow.count || 0) + 1;
```

### HTTP

```js
const res = http("https://api.example.com/status");
const res2 = http({
  method: "POST",
  url: "https://api.example.com/items",
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify({ name: "thing" }),
});
const res3 = http("https://api.example.com/items", { method: "DELETE" });
```

Responses have `{ status, ok, headers, body, error }`, with lowercase header
names, text `body`, and `ok: true` for 2xx status codes. Failed or blocked
requests return an object with `error` populated instead of throwing:

```js
if (res.error) throw new Error("request failed: " + res.error);
const data = res.json();   // throws if body is not valid JSON
```

### Logging

`console.log`, `.info`, `.warn`, `.error`, and `.debug` record directly to the
node's run history (objects serialize as JSON).

### Binary payloads

Binary payloads arrive as base64 strings because the JavaScript sandbox
exchanges values as JSON. Because `atob` and `Buffer` are unavailable in the
JavaScript sandbox, either use Python when you need to inspect raw bytes inside
a script, or pass the base64 string out of the script and declare the output
port type as `binary` (or decode it in a downstream `base64` node).

### Failure

Throwing an exception or exceeding the timeout fails the node. Syntax error
line numbers map directly to your script.

```js
if (!payload.id) throw new Error("payload has no id");
```

### Example

```js
const reading = Number(payload.temperature ?? 0);
const limit = Number(input.threshold ?? 30);

if (reading > limit) {
  const res = http({
    method: "POST",
    url: "https://api.example.com/alert",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ topic, reading }),
  });
  if (res.error) throw new Error("alert failed: " + res.error);
  console.log("alerted", res.status);
}

set("last_reading", reading, "flow");
return { reading, limit, over: reading > limit };
```

---

## Python

Python scripts run in CPython 3.12 compiled to WebAssembly (WASI) with the
standard pure-Python library and no access to host sockets, processes, or
files.

### What is available

Standard pure-Python modules including `json`, `re`, `datetime`, `math`,
`base64`, `hashlib`, `uuid`, `random`, `collections`, `itertools`, `functools`,
`decimal`, `statistics`, `csv`, `io`, and `textwrap`.

Not available: `socket` (raises `OSError`), `subprocess`, `threading`,
`urllib` (fails on connect), and host filesystem paths. Use `karakuri.get`,
`karakuri.post`, and `karakuri.http` for HTTP requests.

**Frozen clock**: WASI runs with a frozen clock, so `time.time()` and
`datetime.now()` always start at `2022-01-01` and only tick by microseconds.
Read real timestamps from the incoming message, variables, or an upstream node.

**Shadowed builtins**: `input`, `vars`, `get`, and `set` are bound to Karakuri
message and variable helpers. Access the Python builtins via `builtins.input`,
`builtins.vars`, and `builtins.set`. Server flow scripts also receive `nodes`.

### The message

```python
payload                     # payload on the first input port
topic                       # message topic
meta                        # metadata dict
msg                         # {"payload": ..., "topic": ..., "meta": ...}
input["threshold"]          # payload on an input port named "threshold"
```

Unwired input ports are omitted from `input`:

```python
limit = float(input.get("threshold", 30))
```

These objects are snapshots; rebinding `payload` does not change the outgoing
message unless assigned to `result` or updated with `set()`.

### Calling nodes

Server flow scripts receive `nodes` as a global and at `karakuri.nodes`. Use
item lookup for canonical names, attributes for aliases, or `nodes.call` for
dynamic names:

```python
import karakuri

config = {
    "property": "payload",
    "target": "payload",
    "encoding": "standard",
    "padding": True,
}
encoded = nodes.base64Encode(config, {"in": msg})
canonical = nodes["base64-encode"](config, {"in": msg})
same = nodes.call("base64-encode", config, {"in": msg})
result = encoded["out"][0]["payload"]
```

Inputs and outputs are dicts of full messages; every ordinary output port maps
to a list of messages. Pass `None` for inputs when supplying options alone.
Binary payloads stay base64 strings.

Failed calls raise `karakuri.NodeCallError` with attributes `message`,
`node_type`, `invocation_id`, `sequence`, `attempts`, `retryable`,
`retry_after_ms`, `details`, and `fatal`:

```python
try:
    state = nodes.haGetState({
        "connection": "home-assistant-uuid",
        "entity_id": "light.kitchen",
    })
    result = state["out"][0]["payload"]
except karakuri.NodeCallError as error:
    print(error.node_type, error.attempts, error.message)
    result = {"state": "unknown"}
```

An uncaught exception fails the script, and call-budget errors fail fatally
even if caught. Standalone script tests, MQTT device scripts, and remote-agent
scripts do not receive `nodes`.

### Returning a value

Assign to `result`, or define a `handle(msg)` function and return from it.
Leaving `result` unset passes the incoming payload through unchanged:

```python
result = {"celsius": reading, "hot": reading > 30}
```

```python
def handle(msg):
    return {"topic": msg["topic"]}
```

For multiple declared outputs, assign a dict keyed by port ID:

```python
# Outputs: "hot", "cold"
result = {"hot": reading} if reading > 30 else {"cold": reading}
```

JSON-native types (`dict`, `list`, `str`, `int`, `float`, `bool`, `None`)
serialize directly; other objects convert to strings. `result` takes precedence
over `set("payload...", ...)`.

### Variables

```python
count = get("count", "flow") or 0     # scope defaults to "msg"
set("count", count + 1, "flow")
temp = get("payload.temperature")
set("payload.tag", "seen")            # modifies outgoing message
set("count", None, "flow")            # None deletes the key
```

You can also read and write `vars`, `flow`, and `global` directly as dicts
(import `karakuri.global_` if referencing it via the module, since `global` is
a Python keyword):

```python
flow["count"] = flow.get("count", 0) + 1
```

### HTTP

```python
import karakuri

res = karakuri.get("https://api.example.com/status")
res = karakuri.post("https://api.example.com/items", {"name": "thing"})   # JSON body
res = karakuri.http("PUT", url, headers={"X-Key": "..."}, body="raw text")
```

`Response` provides `status`, `ok` (2xx), lowercase `headers`, text `body`, and
`json()`. Network and policy errors raise `karakuri.HTTPError`:

```python
try:
    res = karakuri.get(url)
    data = res.json()
except karakuri.HTTPError as err:
    raise RuntimeError("request failed: %s" % err)
```

### Logging

`print()` writes to the node's run history.

### Binary payloads

Binary payloads arrive as base64 text and can be decoded directly with Python's
`base64` module:

```python
import base64
raw = base64.b64decode(payload)
result = base64.b64encode(raw).decode()
```

### Failure

Raising an unhandled exception or hitting the timeout fails the node.
Tracebacks include only your script frames.

```python
if "id" not in payload:
    raise ValueError("payload has no id")
```

### Example

```python
import karakuri

reading = float(payload.get("temperature", 0))
limit = float(input.get("threshold", 30))

if reading > limit:
    try:
        res = karakuri.post("https://api.example.com/alert", {"topic": topic, "reading": reading})
        print("alerted", res.status)
    except karakuri.HTTPError as err:
        raise RuntimeError("alert failed: %s" % err)

set("last_reading", reading, "flow")
result = {"reading": reading, "limit": limit, "over": reading > limit}
```

---

## Bash

Bash scripts run in an embedded Bash interpreter that never spawns external
processes.

### What is available

Full Bash syntax and shell builtins: functions, arrays, arithmetic, `[[ ]]`,
`case`, loops, parameter expansion (`${v^^}`, `${v:1:2}`, `${#v}`, `${v/a/b}`),
brace expansion, command substitution, pipes, redirects, heredocs, `trap`,
`local`, `echo`, `printf`, `read`, `test`, `export`, and `exit`.

External commands (`cat`, `date`, `sed`, `awk`, `grep`, `jq`, `curl`, `sleep`,
`base64`, etc.) are blocked. `/dev/null` is the only openable path, `$PATH` and
`$HOME` are empty, `$PWD` is `/`, globs match nothing, and file tests like
`[ -e path ]` always return false.

Sandbox builtins provided for Bash scripts:

| Builtin | Description |
| --- | --- |
| `log <message>` | Writes to the run log (stderr) without affecting stdout |
| `http <method> <url> [body] [header:value ...]` | Makes an HTTP request; writes body to stdout and status code to stderr |
| `jsonget <path> [json]` | Extracts a dot path from a JSON string (or stdin if omitted). Numeric segments index arrays; integers print exact digits |
| `getvar [-s <scope>] [name]` | Prints a variable value |
| `setvar [-s <scope>] <name> [value]` | Writes a variable (valid JSON values are stored decoded) |
| `node <type> <config> [inputs] [options]` | Server flows only: calls an eligible node and prints its JSON result or error |

### The message

```bash
$PAYLOAD   # payload on the first input port as JSON (also passed on stdin)
$TOPIC     # message topic
$META      # metadata object as JSON
$INPUT     # all connected input ports as JSON keyed by port ID
$MSG       # complete first input message as JSON
```

Parse JSON values with `jsonget` (reads stdin when the second argument is
omitted):

```bash
reading=$(jsonget temperature "$PAYLOAD")
reading=$(jsonget temperature)              # reads from stdin
limit=$(jsonget threshold "$INPUT")
[ -z "$limit" ] && limit=30
```

Scalars print without quotes; objects and arrays print as JSON. Missing paths
print nothing.

### Calling nodes

Server flow scripts provide the `node` builtin. Pass the canonical node type or
alias (or `node call <type>` for dynamic names), followed by JSON arguments for
config, inputs, and options:

```bash
config='{"property":"payload","target":"payload","encoding":"standard","padding":true}'
inputs="{\"in\":$MSG}"
encoded=$(node base64Encode "$config" "$inputs")
canonical=$(node base64-encode "$config" "$inputs")
same=$(node call base64-encode "$config" "$inputs")
jsonget out.0.payload "$encoded"
```

Pass `{}` for inputs when supplying options alone. Successful calls print the
output object and exit `0`; failed calls print a JSON error object (`name`,
`message`, `node_type`, `invocation_id`, `sequence`, `attempts`, `retryable`,
optional `retry_after_ms`, optional `details`, `fatal`) and exit nonzero:

```bash
state_config='{"connection":"home-assistant-uuid","entity_id":"light.kitchen"}'
if state=$(node haGetState "$state_config"); then
  jsonget out.0.payload "$state"
else
  attempts=$(jsonget attempts "$state")
  node_type=$(jsonget node_type "$state")
  log "$node_type failed after $attempts attempts"
  printf '{"state":"unknown"}\n'
fi
```

Handling the nonzero exit status recovers from the error (call-budget errors
remain fatal even when handled). When `node` is enabled, node calls must run as
simple foreground commands (not in background jobs or pipelines), and dynamic
shell constructs that hide command names from static checks (computed or
escaped command names, command wrappers, aliases, `shopt`, `eval`, `trap`, and
duplicate function definitions) are rejected before execution. Standalone
tests, device scripts, and remote-agent scripts do not receive `node`.

### Returning a value

Stdout becomes the outgoing payload: parsed as JSON if valid, or kept as
trimmed text otherwise. Printing nothing passes the incoming payload through
unchanged:

```bash
printf '{"celsius": %s, "hot": %s}\n' "$reading" "$hot"
```

With multiple outputs declared, print a JSON object keyed by port ID:

```bash
# Outputs: "hot", "cold"
# Strip decimals for Bash integer comparisons.
if [ "${reading%%.*}" -gt 30 ]; then
  printf '{"hot": %s}\n' "$reading"
else
  printf '{"cold": %s}\n' "$reading"
fi
```

Always use `log` (stderr) for debug messages so stdout stays clean.

### Variables

```bash
count=$(getvar -s flow count)        # scope defaults to msg
[ -z "$count" ] && count=0
setvar -s flow count $((count+1))
temp=$(getvar payload.temperature)
setvar payload.tag seen              # modifies outgoing message
setvar -s flow count                 # omitting value deletes the key
```

`$VARS`, `$FLOW`, and `$GLOBAL` hold read-only JSON snapshots of those scopes
for use with `jsonget`; write changes with `setvar`.

### HTTP

```bash
body=$(http GET https://api.example.com/status)
body=$(http POST https://api.example.com/items '{"name":"thing"}' Content-Type:application/json)
```

The response body prints to stdout and the HTTP status to stderr, so `$(http
...)` captures only the body. Failed or blocked requests exit nonzero:

```bash
body=$(http GET "$url") || exit 1
```

### Logging

Use `log <message>` or write to stderr to record entries in the run log.

### Binary payloads

Binary payloads arrive as base64 text in `$PAYLOAD`. Because `base64` is not
available in the Bash sandbox, either use Python to process raw bytes, or pass
the base64 string out and set the output port type to `binary` (or decode it
with a downstream `base64` node).

### Failure

Exiting nonzero or timing out fails the node. Mid-script command failures do
not abort the script automatically unless checked (or `set -e` is enabled):

```bash
[ -n "$reading" ] || { log "payload has no temperature"; exit 1; }
```

### Example

```bash
reading=$(jsonget temperature "$PAYLOAD")
[ -z "$reading" ] && reading=0
limit=$(jsonget threshold "$INPUT")
[ -z "$limit" ] && limit=30

# Strip decimals for Bash integer comparisons.
if [ "${reading%%.*}" -gt "${limit%%.*}" ]; then
  http POST https://api.example.com/alert \
    "{\"topic\":\"$TOPIC\",\"reading\":$reading}" \
    Content-Type:application/json > /dev/null || exit 1
  log "alerted for $reading"
fi

setvar -s flow last_reading "$reading"
printf '{"reading": %s, "limit": %s}\n' "$reading" "$limit"
```
