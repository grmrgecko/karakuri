package core

import (
	"context"
	"testing"
	"time"

	"github.com/grmrgecko/karakuri/pkg/engine"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestConditionWaitRoutesObservedHoldAndDeadline establishes matched versus
// timeout at a fake-clock deadline without spending a worker on sleep.
func TestConditionWaitRoutesObservedHoldAndDeadline(t *testing.T) {
	for _, tc := range []struct{ name, condition, port string }{
		{"held true", "payload == true", "matched"},
		{"false through deadline", "payload == false", "timeout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fc := engine.NewFakeClock(time.Now())
			ec := newTestCtx(`{"condition":"`+tc.condition+`","stable_for":"2s","timeout":"2s","poll_interval":"1s"}`, fc)
			msg := &engine.Msg{Payload: true, Topic: "room", Meta: map[string]any{"id": "keep"}}
			run := runAsync(ConditionWaitNode{}, ec, map[string]*engine.Msg{"in": msg})
			for calls := 1; calls <= 2; calls++ {
				require.True(t, fc.BlockUntilAfterCalls(calls, time.Second))
				fc.Advance(time.Second)
			}
			res := run.wait(t)
			got := only(res.out, tc.port)
			require.NotNil(t, got)
			assert.Equal(t, msg.Payload, got.Payload, "wait outcomes must preserve the original payload")
			assert.Equal(t, "keep", got.Meta["id"], "correlation metadata survives the wait")
			assert.Equal(t, true, got.Meta["condition_value"], "the last observation is available for inspection")
		})
	}
}

// TestConditionWaitCancellation prevents a downstream action after a parked
// condition run is cancelled.
func TestConditionWaitCancellation(t *testing.T) {
	fc := engine.NewFakeClock(time.Now())
	ec := newTestCtx(`{"condition":"false","timeout":"1m"}`, fc)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan nodeOutcome, 1)
	go func() {
		out, err := (ConditionWaitNode{}).Execute(ctx, ec, map[string]*engine.Msg{"in": {Payload: "keep"}})
		done <- nodeOutcome{out: out, err: err}
	}()
	require.True(t, fc.BlockUntilAfterCalls(1, time.Second))
	cancel()
	select {
	case res := <-done:
		assert.ErrorIs(t, res.err, context.Canceled)
		assert.Empty(t, res.out)
	case <-time.After(time.Second):
		require.FailNow(t, "a cancelled condition wait must return")
	}
}

// TestConditionWaitPendingPolicies checks competing starts and selected-key
// cancellation while another wait on the same node remains active.
func TestConditionWaitPendingPolicies(t *testing.T) {
	for _, policy := range []string{"ignore", "replace"} {
		t.Run(policy, func(t *testing.T) {
			clock := engine.NewFakeClock(time.Now())
			ec := newTestCtx(`{"condition":"true","stable_for":"2s","timeout":"5s","key":"topic","pending":"`+policy+`"}`, clock)
			node := ConditionWaitNode{}
			input := func(topic, payload string) map[string]*engine.Msg {
				return map[string]*engine.Msg{"in": {Topic: topic, Payload: payload}}
			}
			a := runAsync(node, ec, input("a", "first"))
			b := runAsync(node, ec, input("b", "other"))
			require.True(t, clock.BlockUntilAfterCalls(2, time.Second))
			winner := a
			if policy == "ignore" {
				out, err := node.Execute(context.Background(), ec, input("a", "ignored"))
				require.NoError(t, err)
				require.Empty(t, out)
			} else {
				winner = runAsync(node, ec, input("a", "replacement"))
				require.True(t, clock.BlockUntilAfterCalls(3, time.Second))
				res := a.wait(t)
				require.NoError(t, res.err)
				require.Empty(t, res.out)
			}
			out, err := node.Execute(context.Background(), ec, map[string]*engine.Msg{"cancel": {Topic: "b"}})
			require.NoError(t, err)
			require.Empty(t, out)
			res := b.wait(t)
			require.NoError(t, res.err)
			require.Empty(t, res.out)

			clock.Advance(2 * time.Second)
			res = winner.wait(t)
			require.NoError(t, res.err)
			msg := only(res.out, "matched")
			require.NotNil(t, msg)
			if policy == "ignore" {
				assert.Equal(t, "first", msg.Payload)
			} else {
				assert.Equal(t, "replacement", msg.Payload)
			}
		})
	}
}

// TestConditionWaitUnmatched checks the terminal output for a false observation.
func TestConditionWaitUnmatched(t *testing.T) {
	ec := newTestCtx(`{"condition":"payload == true","stable_for":"2s","exit_on_false":true}`, nil)
	out, err := (ConditionWaitNode{}).Execute(context.Background(), ec, map[string]*engine.Msg{"in": {Payload: false}})
	require.NoError(t, err)
	msg := only(out, "unmatched")
	require.NotNil(t, msg)
	assert.Equal(t, false, msg.Meta["condition_value"])
}

// TestConditionCancelBeforeResume confirms that an old pending record can be
// canceled before the worker registers its observer.
func TestConditionCancelBeforeResume(t *testing.T) {
	clock := engine.NewFakeClock(time.Now())
	ec := newTestCtx(`{"condition":"true","stable_for":"2s"}`, clock)
	waits, _ := engine.WaitsFor(ec)
	old := []byte(`{"msg":{"payload":"old"},"started":"2026-12-03T00:00:00Z"}`)
	w, _ := waits.Update("exec:legacy", func(engine.Wait, bool) *engine.Wait {
		return &engine.Wait{Deadline: clock.Now().Add(5 * time.Second), State: old}
	})
	node := ConditionWaitNode{}
	out, err := node.Execute(context.Background(), ec, map[string]*engine.Msg{"cancel": {}})
	require.NoError(t, err)
	require.Empty(t, out)
	out, err = node.Resume(context.Background(), ec, "exec:legacy", w)
	require.NoError(t, err)
	require.Empty(t, out)
}
