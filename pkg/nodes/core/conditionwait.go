package core

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/grmrgecko/karakuri/internal/nodeutil"
	"github.com/grmrgecko/karakuri/pkg/engine"
	"github.com/grmrgecko/karakuri/pkg/flow"
)

// ConditionWaitNode observes fresh values until its condition holds or times out.
type ConditionWaitNode struct{}

func (ConditionWaitNode) Meta() engine.NodeMeta {
	return engine.NodeMeta{
		Type: "condition-wait", Label: "Condition wait", Folder: flow.FolderTime, Icon: "las la-hourglass-half",
		Description:     "Waits for a fresh value to satisfy a condition, optionally for a stable duration",
		InvocationState: flow.InvocationStateStateful,
		Inputs: []engine.PortSpec{
			{ID: "in", Label: "In", Type: flow.PortAny},
			{ID: "check", Label: "Check", Type: flow.PortAny, Kind: flow.PortKindSignal, Optional: true},
			{ID: "cancel", Label: "Cancel", Type: flow.PortAny, Kind: flow.PortKindSignal, Optional: true},
		},
		Outputs: []engine.PortSpec{
			{ID: "matched", Label: "Matched", Type: flow.PortAny, TypeFrom: "in"},
			{ID: "unmatched", Label: "Unmatched", Type: flow.PortAny, TypeFrom: "in"},
			{ID: "timeout", Label: "Timeout", Type: flow.PortAny, TypeFrom: "in"},
			flow.ErrorPort(),
		},
		ConfigSpec: append([]engine.FieldSpec{
			{ID: "value", Label: "Observed value", Type: flow.FieldJSON, Port: flow.PortAny, Help: "Optional pure source read afresh at every observation. Without a wire, the condition reads the incoming payload and live variables."},
			{ID: "condition", Label: "Condition", Type: flow.FieldExpression, Required: true, Default: "payload == true", Help: "Boolean expression against the observed value as payload. Flow and global variables are read afresh."},
			{ID: "stable_for", Label: "Held for", Type: flow.FieldDuration, Placeholder: "5m", Help: "Require matching observations for this duration. Empty matches immediately. Changes between observations cannot be detected."},
			{ID: "timeout", Label: "Timeout", Type: flow.FieldDuration, Required: true, Default: "30s"},
			{ID: "poll_interval", Label: "Poll interval", Type: flow.FieldDuration, Default: "1s", Help: "Polling continues when Check is connected. A message on Check requests a fresh observation for every active wait on this node."},
			stateKeyField(),
			{ID: "pending", Label: "While a wait is pending", Type: flow.FieldSelect, Default: "allow",
				Options: []engine.Option{{Value: "allow", Label: "Allow another wait"}, {Value: "ignore", Label: "Ignore new starts"}, {Value: "replace", Label: "Replace pending waits"}}},
			{ID: "exit_on_false", Label: "Exit on false", Type: flow.FieldBoolean,
				Help: "Send Unmatched as soon as the condition is observed false, even on the first check."},
		}, engine.MissedDeadlineFields()...),
	}
}

func (ConditionWaitNode) Execute(ctx context.Context, ec engine.ExecContext, inputs map[string]*engine.Msg) (map[string][]*engine.Msg, error) {
	active := conditionWaitsFor(ec)
	if inputs["check"] != nil {
		active.check()
		if inputs["in"] == nil && inputs["cancel"] == nil {
			return nil, ctx.Err()
		}
	}

	var cfg conditionWaitConfig
	if err := ec.Config(&cfg); err != nil {
		return nil, err
	}
	waits, _ := engine.WaitsFor(ec)
	if cancel := inputs["cancel"]; cancel != nil {
		key, err := messageStateKey(cancel, cfg.Key)
		if err != nil {
			return nil, err
		}
		active.mu.Lock()
		_, err = active.resolvePending(waits, key, strings.TrimSpace(cfg.Key) == "", "replace")
		active.mu.Unlock()
		if err != nil || inputs["in"] == nil {
			return nil, err
		}
	}

	timeout, interval, stable, err := cfg.timing()
	if err != nil {
		return nil, err
	}
	if stable > timeout {
		return nil, fmt.Errorf("held for %s is longer than the %s timeout", stable, timeout)
	}
	switch cfg.Pending {
	case "", "allow", "ignore", "replace":
	default:
		return nil, fmt.Errorf("unknown pending policy %q", cfg.Pending)
	}
	msg := inbound(ec, inputs)
	bucket, err := messageStateKey(msg, cfg.Key)
	if err != nil {
		return nil, err
	}
	started := ec.Clock().Now()
	state := conditionWaitState{Msg: storeMsg(msg), Started: started, Key: bucket}

	// Apply the pending policy and register the waiter before another run can
	// cancel it or send a check.
	active.mu.Lock()
	proceed, err := active.resolvePending(waits, bucket, strings.TrimSpace(cfg.Key) == "", cfg.Pending)
	if err != nil || !proceed {
		active.mu.Unlock()
		return nil, err
	}
	waits, key, mine, err := armExecWait(ec, started.Add(timeout), state)
	if err != nil {
		active.mu.Unlock()
		return nil, err
	}
	observer := active.register(ctx, key, mine.Token)
	active.mu.Unlock()
	return conditionObserve(ctx, ec, cfg, interval, stable, waits, key, mine, state, active, observer)
}

// conditionWaitConfig is the decoded condition wait configuration.
type conditionWaitConfig struct {
	Value        any    `json:"value"`
	Condition    string `json:"condition"`
	StableFor    string `json:"stable_for"`
	Timeout      string `json:"timeout"`
	PollInterval string `json:"poll_interval"`
	Key          string `json:"key"`
	Pending      string `json:"pending"`
	ExitOnFalse  bool   `json:"exit_on_false"`
}

// timing parses the observation settings shared by new and resumed waits.
func (cfg conditionWaitConfig) timing() (timeout, interval, stable time.Duration, err error) {
	if cfg.Condition == "" {
		return 0, 0, 0, fmt.Errorf("condition wait needs a boolean condition")
	}
	timeout, err = parseDurationDefault(cfg.Timeout, 30*time.Second)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("invalid timeout: %w", err)
	}
	interval, err = parseDurationDefault(cfg.PollInterval, time.Second)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("invalid poll interval: %w", err)
	}
	stable, err = parseDurationDefault(cfg.StableFor, 0)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("invalid held for: %w", err)
	}
	if timeout <= 0 || interval <= 0 || stable < 0 {
		return 0, 0, 0, fmt.Errorf("condition wait needs a positive timeout and poll interval and a nonnegative hold")
	}
	return timeout, interval, stable, nil
}

// conditionWaitState holds the original message, start time, and pending bucket.
// Older rows omit Key and belong to the default bucket.
type conditionWaitState struct {
	Msg     *storedMsg `json:"msg"`
	Started time.Time  `json:"started"`
	Key     string     `json:"key,omitempty"`
}

// conditionWaits coordinates signal delivery and terminal claims on one node.
type conditionWaits struct {
	mu      sync.Mutex
	waiters map[string]*conditionObserver
}

// conditionObserver controls one currently registered observation loop.
type conditionObserver struct {
	ctx    context.Context
	cancel context.CancelFunc
	wake   chan struct{}
	token  string
}

// conditionWaitsFor returns the signal registry shared by runs of one node.
func conditionWaitsFor(ec engine.ExecContext) *conditionWaits {
	return ec.NodeStore().Update("condition_waiters", func(current any, _ bool) any {
		if current != nil {
			return current
		}
		return &conditionWaits{waiters: make(map[string]*conditionObserver)}
	}).(*conditionWaits)
}

// check wakes every registered observer without changing its stored wait.
func (c *conditionWaits) check() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, w := range c.waiters {
		select {
		case w.wake <- struct{}{}:
		default:
		}
	}
}

// register installs one observer while the caller holds the registry lock.
func (c *conditionWaits) register(ctx context.Context, key, token string) *conditionObserver {
	ctx, cancel := context.WithCancel(ctx)
	w := &conditionObserver{ctx: ctx, cancel: cancel, token: token, wake: make(chan struct{}, 1)}
	c.waiters[key] = w
	return w
}

// resolvePending applies a policy while the caller holds the registry lock.
func (c *conditionWaits) resolvePending(waits engine.WaitStore, bucket string, all bool, policy string) (bool, error) {
	if policy == "" || policy == "allow" {
		return true, nil
	}
	pending := make(map[string]engine.Wait)
	if store, ok := waits.(interface{ Pending() map[string]engine.Wait }); ok {
		pending = store.Pending()
	} else {
		for key := range c.waiters {
			if w, ok := waits.Get(key); ok {
				pending[key] = w
			}
		}
	}
	for key, wait := range pending {
		var state struct{ Key string }
		if !all && (json.Unmarshal(wait.State, &state) != nil || state.Key != bucket) {
			continue
		}
		if policy == "ignore" {
			return false, nil
		}
		if _, claimed, err := waits.Claim(key, wait.Token); err != nil {
			return false, fmt.Errorf("condition wait could not be canceled: %w", err)
		} else if claimed {
			if w := c.waiters[key]; w != nil && w.token == wait.Token {
				w.cancel()
			}
		}
	}
	return true, nil
}

// Resume restores a pending wait with its original deadline and a fresh hold.
func (ConditionWaitNode) Resume(ctx context.Context, ec engine.ExecContext, key string, w engine.Wait) (map[string][]*engine.Msg, error) {
	var cfg conditionWaitConfig
	if err := ec.Config(&cfg); err != nil {
		return nil, err
	}
	_, interval, stable, err := cfg.timing()
	if err != nil {
		return nil, err
	}
	var state conditionWaitState
	if err := decodeWaitState(w, &state); err != nil {
		return nil, err
	}
	waits, _ := engine.WaitsFor(ec)
	active := conditionWaitsFor(ec)
	active.mu.Lock()
	cur, ok := waits.Get(key)
	if !ok || cur.Token != w.Token {
		active.mu.Unlock()
		return nil, nil
	}
	observer := active.register(ctx, key, w.Token)
	active.mu.Unlock()
	return conditionObserve(ctx, ec, cfg, interval, stable, waits, key, w, state, active, observer)
}

// conditionObserve observes until it can claim a terminal result for its wait.
func conditionObserve(ctx context.Context, ec engine.ExecContext, cfg conditionWaitConfig, interval, stable time.Duration, waits engine.WaitStore, key string, mine engine.Wait, state conditionWaitState, active *conditionWaits, observer *conditionObserver) (map[string][]*engine.Msg, error) {
	defer func() {
		active.mu.Lock()
		defer active.mu.Unlock()
		observer.cancel()
		if active.waiters[key] == observer {
			delete(active.waiters, key)
		}
	}()

	msg := state.Msg.msg()
	var last any
	var err error
	outcome := nodeutil.ConditionTimeout
	remaining := mine.Deadline.Sub(ec.Clock().Now())
	switch {
	case remaining > 0 && stable > remaining && !cfg.ExitOnFalse:
		// A hold restarted on resume cannot finish before this deadline.
		err = ec.Park(observer.ctx, remaining)
	case remaining > 0:
		last, outcome, err = nodeutil.ObserveCondition(observer.ctx, ec, remaining, interval, stable, observer.wake, cfg.ExitOnFalse, func(ctx context.Context) (any, bool, error) {
			value := msg.Payload
			if cfg.Value != nil {
				value = cfg.Value
			}
			if refresher, ok := ec.(engine.ParameterRefresher); ok {
				refreshed, bound, err := refresher.RefreshParameter(ctx, "value")
				if err != nil {
					return nil, false, err
				}
				if bound {
					value = refreshed
				}
			}
			observation := &engine.Msg{Payload: value, Topic: msg.Topic, Meta: nodeutil.CloneMeta(msg.Meta)}
			result, err := ec.Eval(cfg.Condition, observation)
			if err != nil {
				return nil, false, fmt.Errorf("evaluating condition: %w", err)
			}
			match, ok := result.(bool)
			if !ok {
				return nil, false, fmt.Errorf("condition returned %T; expected boolean", result)
			}
			return value, match, nil
		})
	}

	active.mu.Lock()
	defer active.mu.Unlock()
	if engine.Suspended(ctx) {
		return nil, ctx.Err()
	}
	_, claimed, claimErr := waits.Claim(key, mine.Token)
	if claimErr != nil {
		return nil, fmt.Errorf("condition wait could not be claimed: %w", claimErr)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if !claimed {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := passThrough(msg)
	out.Meta["condition_value"] = last
	out.Meta["condition_wait_ms"] = ec.Clock().Now().Sub(state.Started).Milliseconds()
	return engine.One(string(outcome), out), nil
}
