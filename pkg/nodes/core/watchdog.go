package core

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/grmrgecko/karakuri/pkg/engine"
	"github.com/grmrgecko/karakuri/pkg/flow"
)

// WatchdogNode detects when a report source goes stale and resumes reporting.
type WatchdogNode struct{}

func (WatchdogNode) Meta() engine.NodeMeta {
	return engine.NodeMeta{
		Type: "watchdog", Label: "Watchdog", Folder: flow.FolderTime, Icon: "las la-heartbeat",
		Description: "Detects late and resumed reports", InvocationState: flow.InvocationStateStateful,
		Inputs: []engine.PortSpec{{ID: "in", Label: "In", Type: flow.PortAny}},
		Outputs: []engine.PortSpec{
			{ID: "fresh", Label: "Fresh", Type: flow.PortAny},
			{ID: "stale", Label: "Stale", Type: flow.PortAny},
			{ID: "recovered", Label: "Recovered", Type: flow.PortAny},
			flow.ErrorPort(),
		},
		ConfigSpec: []engine.FieldSpec{
			{ID: "max_age", Label: "Maximum age", Type: flow.FieldDuration, Required: true, Default: "5m"},
			stateKeyField(),
			{ID: "timestamp", Label: "Timestamp property", Type: flow.FieldString, Placeholder: "payload.last_reported",
				Help: "RFC 3339 report timestamp. Leave empty to measure age from arrival."},
			{ID: "report", Label: "Report value", Type: flow.FieldJSON, Port: flow.PortAny,
				Help: "Optional value source read on every input message. Its report replaces the payload for this evaluation."},
		},
	}
}

// watchdogState holds the report timestamp and the message needed at expiry.
// A stale row keeps only its timestamp and has no deadline.
type watchdogState struct {
	Reported time.Time  `json:"reported"`
	Msg      *storedMsg `json:"msg,omitempty"`
}

func (WatchdogNode) Execute(ctx context.Context, ec engine.ExecContext, inputs map[string]*engine.Msg) (map[string][]*engine.Msg, error) {
	var cfg struct {
		MaxAge    string `json:"max_age"`
		Key       string `json:"key"`
		Timestamp string `json:"timestamp"`
		Report    any    `json:"report"`
	}
	if err := ec.Config(&cfg); err != nil {
		return nil, err
	}
	maxAge, err := parseDurationDefault(cfg.MaxAge, 5*time.Minute)
	if err != nil || maxAge <= 0 {
		return nil, fmt.Errorf("watchdog maximum age must be a positive duration")
	}
	msg := inbound(ec, inputs)
	if cfg.Report != nil {
		msg.Payload = cfg.Report
	}
	bucket, err := messageStateKey(msg, cfg.Key)
	if err != nil {
		return nil, err
	}
	now := ec.Clock().Now()
	reported := now
	path := strings.TrimSpace(cfg.Timestamp)
	if path != "" {
		value, _ := resolveProperty(msg, path)
		text, _ := value.(string)
		reported, err = time.Parse(time.RFC3339Nano, text)
		if err != nil || reported.After(now) {
			return nil, fmt.Errorf("watchdog timestamp %q must be an RFC 3339 time at or before arrival", path)
		}
	}
	deadline := reported.Add(maxAge)
	state := watchdogState{Reported: reported}
	if deadline.After(now) {
		state.Msg = storeMsg(msg)
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, fmt.Errorf("watchdog report cannot be stored: %w", err)
	}
	key := keyedStoreKey("watchdog", bucket)
	waits, _ := engine.WaitsFor(ec)
	mu := watchdogLock(ec)

	// Decide which transition this report owns, then store its deadline.
	mu.Lock()
	cur, exists := waits.Get(key)
	var last watchdogState
	if exists {
		if err := decodeWaitState(cur, &last); err != nil {
			mu.Unlock()
			return nil, err
		}
	}
	if exists && !reported.After(last.Reported) {
		mu.Unlock()
		return nil, nil
	}
	wasStale := exists && cur.Deadline.IsZero()
	if exists && !wasStale && !cur.Deadline.After(now) {
		stale, err := watchdogExpire(ec, waits, key, cur.Token)
		if err != nil {
			mu.Unlock()
			return nil, err
		}
		if stale != nil {
			ec.Emit("stale", stale)
			wasStale = true
		}
	}

	var transition string
	wait := &engine.Wait{State: raw}
	switch {
	case !deadline.After(now):
		if !wasStale {
			transition = "stale"
		}
	case wasStale:
		transition = "recovered"
		wait.Deadline = deadline
	case !exists:
		transition = "fresh"
		wait.Deadline = deadline
	default:
		// Extend the existing waiter and replace the message it will emit.
		wait.Token, wait.RunID, wait.Deadline = cur.Token, cur.RunID, deadline
	}
	ownsDeadline := !wait.Deadline.IsZero() && wait.Token == ""
	mine, durable := waits.Update(key, func(engine.Wait, bool) *engine.Wait { return wait })
	noteNotDurable(ec, durable)
	if transition != "" {
		ec.Emit(transition, msg)
	}
	mu.Unlock()
	if !ownsDeadline {
		return nil, nil
	}
	return watchdogAwait(ctx, ec, waits, key, mine)
}

// Resume continues the original absolute expiry without re-emitting Fresh.
func (WatchdogNode) Resume(ctx context.Context, ec engine.ExecContext, key string, w engine.Wait) (map[string][]*engine.Msg, error) {
	waits, _ := engine.WaitsFor(ec)
	return watchdogAwait(ctx, ec, waits, key, w)
}

// watchdogLock serializes report and expiry transitions for this node.
func watchdogLock(ec engine.ExecContext) *sync.Mutex {
	return ec.NodeStore().Update("watchdog_lock", func(current any, _ bool) any {
		if current != nil {
			return current
		}
		return &sync.Mutex{}
	}).(*sync.Mutex)
}

// watchdogAwait keeps the arming run parked until the newest deadline.
func watchdogAwait(ctx context.Context, ec engine.ExecContext, waits engine.WaitStore, key string, mine engine.Wait) (map[string][]*engine.Msg, error) {
	mu := watchdogLock(ec)
	for {
		if err := ctx.Err(); err != nil {
			if !engine.Suspended(ctx) {
				mu.Lock()
				releaseWait(waits, key, mine.Token)
				mu.Unlock()
			}
			return nil, err
		}
		mu.Lock()
		cur, ok := waits.Get(key)
		if !ok || cur.Token != mine.Token || cur.Deadline.IsZero() {
			mu.Unlock()
			return nil, nil
		}
		remaining := cur.Deadline.Sub(ec.Clock().Now())
		if remaining <= 0 {
			msg, err := watchdogExpire(ec, waits, key, mine.Token)
			mu.Unlock()
			if msg == nil || err != nil {
				return nil, err
			}
			return engine.One("stale", msg), nil
		}
		mu.Unlock()
		if err := ec.Park(ctx, remaining); err != nil && ctx.Err() == nil {
			mu.Lock()
			releaseWait(waits, key, mine.Token)
			mu.Unlock()
			return nil, err
		}
	}
}

// watchdogExpire replaces a pending deadline with its stale timestamp while
// the caller holds the watchdog lock.
func watchdogExpire(ec engine.ExecContext, waits engine.WaitStore, key, token string) (*engine.Msg, error) {
	cur, ok := waits.Get(key)
	if !ok || cur.Token != token || cur.Deadline.IsZero() || cur.Deadline.After(ec.Clock().Now()) {
		return nil, nil
	}
	var state watchdogState
	if err := decodeWaitState(cur, &state); err != nil {
		return nil, err
	}
	msg := state.Msg.msg()
	state.Msg = nil
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, fmt.Errorf("watchdog timestamp cannot be stored: %w", err)
	}
	checkpointer, ok := waits.(interface {
		Checkpoint(key, token string, state json.RawMessage) (bool, error)
	})
	if !ok {
		return nil, fmt.Errorf("watchdog wait store cannot checkpoint expiry")
	}
	expired, err := checkpointer.Checkpoint(key, token, raw)
	if err != nil {
		return nil, fmt.Errorf("watchdog expiry could not be stored: %w", err)
	}
	if !expired {
		return nil, nil
	}
	return msg, nil
}
