package hanodes_test

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/grmrgecko/karakuri/pkg/connmgr"
	db "github.com/grmrgecko/karakuri/pkg/database"
	"github.com/grmrgecko/karakuri/pkg/nodes/core"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/grmrgecko/karakuri/pkg/engine"
	"github.com/grmrgecko/karakuri/pkg/flow"
	"github.com/grmrgecko/karakuri/pkg/integrations"
	"github.com/grmrgecko/karakuri/pkg/integrations/homeassistant"
	"github.com/grmrgecko/karakuri/pkg/integrations/homeassistant/hatest"
	"github.com/grmrgecko/karakuri/pkg/models"
	"github.com/grmrgecko/karakuri/pkg/nodes/hanodes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func observationEngine(t *testing.T, srv *hatest.Server, clock engine.Clock) (*engine.Engine, uuid.UUID, *homeassistant.Driver) {
	t.Helper()
	id := uuid.New()
	cfg, err := json.Marshal(homeassistant.Config{BaseURL: srv.URL, Token: testToken})
	require.NoError(t, err)
	driver, err := homeassistant.New(integrations.ConnModel{ID: id, Config: cfg}, integrations.Deps{})
	require.NoError(t, err)
	require.NoError(t, driver.Start(context.Background()))
	t.Cleanup(driver.Stop)
	waitFor(t, 5*time.Second, func() bool { return driver.Status().State == integrations.StateConnected }, "HA peer must connect")
	reg := engine.NewRegistry()
	core.RegisterAll(reg)
	hanodes.RegisterAll(reg)
	eng := engine.New(engine.Options{Registry: reg, Clock: clock, ConnResolver: func(key string) (any, error) {
		if key != id.String() {
			return nil, fmt.Errorf("unknown connection")
		}
		return driver, nil
	}})
	eng.Start()
	t.Cleanup(eng.Stop)
	return eng, id, driver.(*homeassistant.Driver)
}

// TestServiceTargetsAndFreshConfirmation covers a confirmed service call that
// observes its state and one that times out. The bare-seconds row locks that
// the confirmation durations read a number without a unit as seconds, the way
// every other duration field does; they used to fail the node with a missing
// unit error before the call went out.
func TestServiceTargetsAndFreshConfirmation(t *testing.T) {
	for _, tc := range []struct{ name, state, port, timeout, interval string }{
		{"observed", "on", "out", "100ms", "5ms"},
		{"timeout", "off", "timeout", "100ms", "5ms"},
		{"observed with bare seconds", "on", "out", "0.1", "0.005"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := hatest.New(testToken)
			defer srv.Close()
			srv.SetState("light.kitchen", "off", nil)
			eng, id, _ := observationEngine(t, srv, nil)
			cfg, _ := json.Marshal(map[string]any{"connection": id.String(), "domain": "light", "service": "turn_on", "area_id": "kitchen,lounge", "device_id": "device-a", "label_id": "night", "entity_id": "light.kitchen", "confirm": true, "confirmation_entity_id": "light.kitchen", "confirmation_value": "on", "confirmation_timeout": tc.timeout, "confirmation_interval": tc.interval})
			if tc.state == "on" {
				go func() {
					for len(srv.ServiceCalls()) == 0 {
						time.Sleep(time.Millisecond)
					}
					srv.SetState("light.kitchen", "on", nil)
				}()
			}
			result, err := eng.TestNode(context.Background(), engine.RunOptions{Graph: &flow.Graph{Nodes: []flow.Node{{ID: "call", Type: "ha-call-service", Config: cfg, Retry: &flow.RetryPolicy{MaxAttempts: 3, DelayMs: 1}}}}, StartNodeID: "call", SeedInputs: map[string]*engine.Msg{"in": {Payload: "original", Topic: "room", Meta: map[string]any{"trace": "kept"}}}})
			require.NoError(t, err)
			require.Equal(t, engine.RunStatusSucceeded, result.Status, result.Error)
			require.Len(t, result.Outputs[tc.port], 1)
			var msg engine.Msg
			require.NoError(t, json.Unmarshal(result.Outputs[tc.port][0], &msg))
			assert.Equal(t, "original", msg.Payload)
			assert.Equal(t, "kept", msg.Meta["trace"])
			calls := srv.ServiceCalls()
			require.Len(t, calls, 1, "confirmation must not resend an accepted action")
			assert.Equal(t, []any{"kitchen", "lounge"}, calls[0].Target["area_id"])
			assert.Equal(t, []any{"device-a"}, calls[0].Target["device_id"])
			assert.Equal(t, []any{"night"}, calls[0].Target["label_id"])
		})
	}
}

// TestHeldStateIsolationAndConnectionGap covers held state changes: each
// entity has its own timer, a contrary change cancels it, and a connection gap
// invalidates a pending hold. The hold is written as a bare "1", which arming
// must read as one second like every other duration field.
func TestHeldStateIsolationAndConnectionGap(t *testing.T) {
	srv := hatest.New(testToken)
	defer srv.Close()
	setupDB(t)
	integrations.RegisterKind(homeassistant.KindDef())
	conn := createConnection(t, srv.URL)
	mgr := connmgr.New(nil, nil)
	require.NoError(t, mgr.Start())
	t.Cleanup(mgr.Stop)
	driver, ok := mgr.Get(conn.ID)
	require.True(t, ok)
	waitFor(t, 5*time.Second, func() bool { return driver.Status().State == integrations.StateConnected }, "HA peer must connect")
	f := createDeployedFlow(t, conn.ID)
	var version struct{ Graph string }
	require.NoError(t, db.DB.Table("flow_versions").Select("graph").Where("id = ?", *f.DeployedVersionID).Scan(&version).Error)
	var graph flow.Graph
	require.NoError(t, json.Unmarshal([]byte(version.Graph), &graph))
	graph.Nodes[0].Config = json.RawMessage(fmt.Sprintf(`{"connection":%q,"entity_id":"light.kitchen,light.lounge","from":"off","to":"on","held_for":"1"}`, conn.ID.String()))
	raw, err := json.Marshal(graph)
	require.NoError(t, err)
	require.NoError(t, db.DB.Table("flow_versions").Where("id = ?", *f.DeployedVersionID).Update("graph", string(raw)).Error)
	clock := engine.NewFakeClock(time.Now())
	reg := engine.NewRegistry()
	core.RegisterAll(reg)
	hanodes.RegisterAll(reg)
	eng := engine.New(engine.Options{Registry: reg, Clock: clock, ConnResolver: mgr.Resolve})
	eng.Start()
	t.Cleanup(eng.Stop)
	runner := engine.NewRunner(eng, nil)
	require.NoError(t, runner.Start())
	t.Cleanup(runner.Stop)
	waitFor(t, 5*time.Second, func() bool { return srv.SubscribeCount("state_changed") >= 1 }, "state subscription must arm")
	push := func(entity, old, next string) {
		srv.PushStateChanged(entity, hatest.StateObj(entity, old, nil), hatest.StateObj(entity, next, nil))
	}
	push("light.kitchen", "off", "on")
	require.True(t, clock.BlockUntilAfterCalls(1, time.Second))
	push("light.kitchen", "on", "off") // Cancel before the from/to filter rejects this event.
	push("light.lounge", "off", "on")
	push("light.kitchen", "off", "on")
	require.True(t, clock.BlockUntilAfterCalls(3, time.Second))
	clock.Advance(time.Second)
	waitFor(t, 5*time.Second, func() bool { return zigbeeCalls(srv) == 2 }, "only the two independent matching holds may fire")
	push("light.kitchen", "on", "off")
	push("light.kitchen", "off", "on")
	require.True(t, clock.BlockUntilAfterCalls(4, time.Second))
	continuity := driver.(*homeassistant.Driver)
	generation, _ := continuity.ConnectionGeneration()
	srv.CloseClients()
	waitFor(t, 5*time.Second, func() bool {
		next, connected := continuity.ConnectionGeneration()
		return !connected || next != generation
	}, "disconnect must break event continuity")
	clock.Advance(time.Second)
	runner.Disarm(f.ID)
	assert.Equal(t, 2, zigbeeCalls(srv), "a connection gap must invalidate the pending hold")
}

func TestAcceptedServiceDoesNotRetryFailedObservation(t *testing.T) {
	srv := hatest.New(testToken)
	defer srv.Close()
	eng, id, _ := observationEngine(t, srv, nil)
	srv.FailStateReads("state database unavailable")
	cfg, _ := json.Marshal(map[string]any{"connection": id.String(), "domain": "light", "service": "turn_on", "confirm": true, "confirmation_entity_id": "light.kitchen", "confirmation_value": "on"})
	result, err := eng.TestNode(context.Background(), engine.RunOptions{Graph: &flow.Graph{Nodes: []flow.Node{{ID: "call", Type: "ha-call-service", Config: cfg, Retry: &flow.RetryPolicy{MaxAttempts: 3, DelayMs: 1}}}}, StartNodeID: "call", SeedInputs: map[string]*engine.Msg{"in": {}}})
	require.NoError(t, err)
	assert.Equal(t, engine.RunStatusFailed, result.Status)
	assert.Contains(t, result.Error, "state database unavailable")
	assert.Len(t, srv.ServiceCalls(), 1)
}

// TestScheduledHAReportsKeepWatchdogFresh reads the HA state through a value
// wire on each run, even when the sensor value and update time stay constant.
func TestScheduledHAReportsKeepWatchdogFresh(t *testing.T) {
	const entity = "sensor.luminance"
	clock := engine.NewFakeClock(time.Now().UTC())
	srv := hatest.New(testToken)
	defer srv.Close()
	eng, id, _ := observationEngine(t, srv, clock)
	start := clock.Now()
	setReport := func(at time.Time, withTimestamp bool) {
		state := hatest.StateObj(entity, "23", nil)
		state["last_changed"] = start.Format(time.RFC3339Nano)
		state["last_updated"] = start.Format(time.RFC3339Nano)
		if withTimestamp {
			state["last_reported"] = at.Format(time.RFC3339Nano)
		}
		srv.SetStateObject(entity, state)
	}
	get := flow.Node{ID: "read", Type: "ha-get-state", Config: json.RawMessage(fmt.Sprintf(`{"connection":%q,"entity_id":%q}`, id.String(), entity))}
	read := func() map[string]any {
		result, err := eng.TestNode(context.Background(), engine.RunOptions{Graph: &flow.Graph{Nodes: []flow.Node{get}}, StartNodeID: get.ID})
		require.NoError(t, err)
		require.Equal(t, engine.RunStatusSucceeded, result.Status, result.Error)
		require.Len(t, result.Outputs["out"], 1)
		var msg engine.Msg
		require.NoError(t, json.Unmarshal(result.Outputs["out"][0], &msg))
		return msg.Payload.(map[string]any)
	}
	setReport(start, false)
	assert.NotContains(t, read(), "last_reported")
	setReport(start, true)
	assert.Equal(t, start.Format(time.RFC3339Nano), read()["last_reported"])

	g := &flow.Graph{
		Nodes: []flow.Node{
			{ID: "tick", Type: "schedule"},
			get,
			{ID: "watch", Type: "watchdog", Config: json.RawMessage(`{"max_age":"5s","timestamp":"payload.last_reported","key":"payload.entity_id"}`)},
		},
		Edges: []flow.Edge{
			{ID: "tick-to-watch", Source: "tick", SourceHandle: "out", Target: "watch", TargetHandle: "in"},
			{ID: "report", Source: "read", SourceHandle: "out", Target: "watch", TargetHandle: "param:report", Kind: "value"},
		},
	}
	flowID := uuid.New()
	tick := func() *engine.RunHandle {
		h, err := eng.RunFlow(engine.RunOptions{FlowID: flowID, TriggerNodeID: "tick", Graph: g, InitialMsg: &engine.Msg{Payload: map[string]any{}}})
		require.NoError(t, err)
		return h
	}
	settled := func(h *engine.RunHandle) {
		select {
		case <-h.Done():
		case <-time.After(3 * time.Second):
			t.Fatal("watchdog run did not settle")
		}
		snap := h.Snapshot()
		require.Equal(t, engine.RunStatusSucceeded, snap.Status, snap.Error)
	}

	first := tick()
	require.True(t, clock.BlockUntilAfterCalls(1, time.Second))
	clock.Advance(2 * time.Second)
	setReport(clock.Now(), true)
	report := read()
	assert.Equal(t, start.Format(time.RFC3339Nano), report["last_updated"])
	assert.Equal(t, clock.Now().Format(time.RFC3339Nano), report["last_reported"])
	settled(tick())
	clock.Advance(3 * time.Second)
	require.True(t, clock.BlockUntilAfterCalls(2, time.Second))
	clock.Advance(2 * time.Second)
	settled(first)
	setReport(clock.Now(), true)
	recovered := tick()
	require.True(t, clock.BlockUntilAfterCalls(3, time.Second))
	clock.Advance(5 * time.Second)
	settled(recovered)
}

// TestHAStateInitialUsesCurrentState verifies that arming is sufficient to
// evaluate a matching state against a Home Assistant protocol peer.
func TestHAStateInitialUsesCurrentState(t *testing.T) {
	srv := hatest.New(testToken)
	defer srv.Close()
	srv.SetState("light.kitchen", "off", nil)
	setupDB(t)
	integrations.RegisterKind(homeassistant.KindDef())
	conn := createConnection(t, srv.URL)
	mgr := connmgr.New(nil, nil)
	require.NoError(t, mgr.Start())
	t.Cleanup(mgr.Stop)
	f := createDeployedFlow(t, conn.ID)
	var version models.FlowVersion
	require.NoError(t, db.DB.First(&version, *f.DeployedVersionID).Error)
	var g flow.Graph
	require.NoError(t, json.Unmarshal([]byte(version.Graph), &g))
	g.Nodes[0].Config = json.RawMessage(fmt.Sprintf(`{"connection":%q,"entity_id":"light.kitchen","to":"off","emit_initial":true}`, conn.ID.String()))
	raw, err := json.Marshal(g)
	require.NoError(t, err)
	require.NoError(t, db.DB.Model(&version).Update("graph", string(raw)).Error)

	reg := engine.NewRegistry()
	hanodes.RegisterAll(reg)
	eng := engine.New(engine.Options{Registry: reg, ConnResolver: mgr.Resolve})
	eng.Start()
	t.Cleanup(eng.Stop)
	runner := engine.NewRunner(eng, nil)
	require.NoError(t, runner.Start())
	t.Cleanup(runner.Stop)
	waitFor(t, 5*time.Second, func() bool { return zigbeeCalls(srv) == 1 }, "an initial state should run without a state change event")
	runner.Disarm(f.ID)
	assert.Equal(t, 1, zigbeeCalls(srv))
}
