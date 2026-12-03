package hanodes

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/grmrgecko/karakuri/pkg/engine"
	"github.com/grmrgecko/karakuri/pkg/integrations/homeassistant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// detailedConn is a connection that tells caught-up changes apart.
type detailedConn struct {
	*fakeConn
	handler chan func(homeassistant.StateChange)
}

func (c *detailedConn) SubscribeStateChangesDetailed(h func(homeassistant.StateChange)) (func(), error) {
	c.handler <- h
	return func() {}, nil
}

// detailedEC serves the detailed connection.
type detailedEC struct {
	*fakeEC
	conn *detailedConn
}

func (e *detailedEC) Connection(string) (any, error) { return e.conn, nil }

// TestStateTriggerCaughtUp covers FR-024: a caught-up change fires once with
// the mark, and a trigger told to ignore caught-up changes does not fire.
func TestStateTriggerCaughtUp(t *testing.T) {
	change := homeassistant.StateChange{EntityID: "binary_sensor.door", CaughtUp: true,
		Old: json.RawMessage(`{"state":"off"}`), New: json.RawMessage(`{"state":"on"}`)}
	for _, tc := range []struct {
		name  string
		cfg   string
		fires bool
	}{
		{"reported with the mark", `{"connection":"c","entity_id":"binary_sensor.door"}`, true},
		{"ignored when asked", `{"connection":"c","entity_id":"binary_sensor.door","ignore_caught_up":true}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := &detailedConn{fakeConn: &fakeConn{}, handler: make(chan func(homeassistant.StateChange), 1)}
			ec := &detailedEC{fakeEC: &fakeEC{cfg: tc.cfg}, conn: conn}
			emits := make(chan *engine.Msg, 2)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go func() { _ = StateNode{}.Start(ctx, ec, func(m *engine.Msg) { emits <- m }) }()
			var h func(homeassistant.StateChange)
			select {
			case h = <-conn.handler:
			case <-time.After(2 * time.Second):
				require.FailNow(t, "the trigger never subscribed")
			}
			h(change)
			select {
			case m := <-emits:
				require.True(t, tc.fires, "fired although caught-up changes are ignored")
				assert.Equal(t, true, m.Payload.(map[string]any)["caught_up"])
				assert.Equal(t, true, m.Meta["caught_up"])
			case <-time.After(150 * time.Millisecond):
				assert.False(t, tc.fires, "a caught-up change never fired")
			}
		})
	}
}

// snapshotConn holds the initial read while tests deliver a live event first.
type snapshotConn struct {
	*detailedConn
	started chan struct{}
	states  chan []homeassistant.Entity
}

func (c *snapshotConn) ReadStateSnapshot(ctx context.Context) ([]homeassistant.Entity, error) {
	close(c.started)
	select {
	case states := <-c.states:
		return states, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// snapshotEC provides the delayed reader and live event handler.
type snapshotEC struct {
	*fakeEC
	conn *snapshotConn
}

func (e *snapshotEC) Connection(string) (any, error) { return e.conn, nil }

// TestInitialSnapshotDoesNotRevertLiveState delivers a live change while an
// earlier snapshot is in flight and verifies that only the live value wins.
func TestInitialSnapshotDoesNotRevertLiveState(t *testing.T) {
	conn := &snapshotConn{
		detailedConn: &detailedConn{fakeConn: &fakeConn{}, handler: make(chan func(homeassistant.StateChange), 1)},
		started:      make(chan struct{}), states: make(chan []homeassistant.Entity),
	}
	cfg := `{"connection":"c","entity_id":"light.hall,light.porch","emit_initial":true}`
	ec := &snapshotEC{fakeEC: &fakeEC{cfg: cfg}, conn: conn}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	emitted := make(chan *engine.Msg, 4)
	finished := make(chan error, 1)
	go func() { finished <- (StateNode{}).Start(ctx, ec, func(m *engine.Msg) { emitted <- m }) }()
	select {
	case <-conn.started:
	case <-ctx.Done():
		t.Fatal("the trigger did not request its snapshot")
	}
	h := <-conn.handler
	h(homeassistant.StateChange{EntityID: "light.hall", Old: json.RawMessage(`{"state":"off"}`), New: json.RawMessage(`{"state":"on"}`)})
	conn.states <- []homeassistant.Entity{{EntityID: "light.hall", State: "off"}, {EntityID: "light.porch", State: "on"}}
	select {
	case m := <-emitted:
		assert.Equal(t, "light.hall", m.Topic)
		assert.Equal(t, "on", m.Payload.(map[string]any)["new"])
		assert.NotContains(t, m.Meta, "initial")
	case <-ctx.Done():
		t.Fatal("no live observation")
	}
	select {
	case m := <-emitted:
		assert.Equal(t, "light.porch", m.Topic)
		assert.Equal(t, true, m.Meta["initial"])
	case <-ctx.Done():
		t.Fatal("no initial observation")
	}
	cancel()
	require.NoError(t, <-finished)
	assert.Empty(t, emitted)
}
