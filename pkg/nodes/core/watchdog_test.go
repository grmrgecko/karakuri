package core

import (
	"context"
	"testing"
	"time"

	"github.com/grmrgecko/karakuri/pkg/engine"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWatchdogExtendsOnUnchangedReports checks report age, key isolation and
// replacement of the message emitted when the report eventually expires.
func TestWatchdogExtendsOnUnchangedReports(t *testing.T) {
	clock := engine.NewFakeClock(time.Now())
	ec := newTestCtx(`{"max_age":"5s","key":"topic","timestamp":"payload.at"}`, clock)
	sample := func(key, tag string, at time.Time) map[string]*engine.Msg {
		return map[string]*engine.Msg{"in": {Topic: key, Payload: map[string]any{"value": 23, "at": at.Format(time.RFC3339Nano)}, Meta: map[string]any{"tag": tag}}}
	}
	node := WatchdogNode{}
	first := clock.Now()
	a := runAsync(node, ec, sample("a", "initial", first))
	b := runAsync(node, ec, sample("b", "initial", first))
	require.True(t, clock.BlockUntilAfterCalls(2, time.Second))
	clock.Advance(2 * time.Second)
	_, err := node.Execute(context.Background(), ec, sample("a", "latest", clock.Now()))
	require.NoError(t, err)
	_, err = node.Execute(context.Background(), ec, sample("b", "replay", first))
	require.NoError(t, err)
	_, err = node.Execute(context.Background(), ec, sample("a", "future", clock.Now().Add(time.Second)))
	require.Error(t, err)

	clock.Advance(3 * time.Second)
	staleB := b.wait(t)
	require.NoError(t, staleB.err)
	require.NotNil(t, only(staleB.out, "stale"))
	assert.Equal(t, "b", only(staleB.out, "stale").Topic)
	require.True(t, clock.BlockUntilAfterCalls(3, time.Second))
	assert.True(t, a.pending())

	clock.Advance(2 * time.Second)
	staleA := a.wait(t)
	require.NoError(t, staleA.err)
	require.NotNil(t, only(staleA.out, "stale"))
	assert.Equal(t, "latest", only(staleA.out, "stale").Meta["tag"])

	recovery := runAsync(node, ec, sample("a", "recovery", clock.Now()))
	require.True(t, clock.BlockUntilAfterCalls(4, time.Second))
	require.Len(t, ec.emitted(), 3)
	assert.Equal(t, "recovered", ec.emitted()[2].port)
	clock.Advance(5 * time.Second)
	require.NoError(t, recovery.wait(t).err)
}

// TestWatchdogResumeExpiresOnce reuses the stored token and original deadline.
func TestWatchdogResumeExpiresOnce(t *testing.T) {
	clock := engine.NewFakeClock(time.Now())
	ec := newTestCtx(`{"max_age":"5s"}`, clock)
	waits, _ := engine.WaitsFor(ec)
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(context.Canceled)
	done := make(chan error, 1)
	node := WatchdogNode{}
	go func() {
		_, err := node.Execute(ctx, ec, map[string]*engine.Msg{"in": {Payload: "report"}})
		done <- err
	}()
	require.True(t, clock.BlockUntilAfterCalls(1, time.Second))
	cancel(engine.ErrSuspended)
	require.ErrorIs(t, <-done, context.Canceled)
	w, ok := waits.Get("watchdog")
	require.True(t, ok)
	clock.Advance(6 * time.Second)
	out, err := node.Resume(context.Background(), ec, "watchdog", w)
	require.NoError(t, err)
	require.NotNil(t, only(out, "stale"))
	out, err = node.Resume(context.Background(), ec, "watchdog", w)
	require.NoError(t, err)
	assert.Empty(t, out)
	require.Len(t, ec.emitted(), 1)
}
