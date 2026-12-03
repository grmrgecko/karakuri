package engine_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/grmrgecko/karakuri/pkg/engine"
	"github.com/grmrgecko/karakuri/pkg/flow"
	"github.com/grmrgecko/karakuri/pkg/nodes/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMergeDispatchesIndependentMessages covers a shared branch reached from
// separate triggers, a same-run diamond and a grouped sequence.
func TestMergeDispatchesIndependentMessages(t *testing.T) {
	for _, mode := range []string{"triggers", "diamond", "split and join"} {
		t.Run(mode, func(t *testing.T) {
			col := &collector{}
			reg := engine.NewRegistry()
			core.RegisterAll(reg)
			reg.Register(triggerStub())
			reg.Register(col.node("sink"))
			eng := engine.New(engine.Options{Registry: reg})
			eng.Start()
			t.Cleanup(eng.Stop)

			g := graph([]flow.Node{gnode("t", "trigger"), gnode("m", "merge"), gnode("sink", "sink")}, nil)
			runWith := func(trigger string, payload any) {
				require.Equal(t, engine.RunStatusSucceeded, waitDone(t, startRun(t, eng, g, func(ro *engine.RunOptions) {
					ro.TriggerNodeID = trigger
					ro.InitialMsg = &engine.Msg{Payload: payload, Topic: "light", Meta: map[string]any{"source": "test"}}
				})).Status)
			}
			switch mode {
			case "triggers":
				g.Nodes = append(g.Nodes, gnode("alt", "trigger"))
				g.Edges = []flow.Edge{gedge("t", "out", "m", "in_1"), gedge("alt", "out", "m", "in_2"), gedge("m", "out", "sink", "in")}
				runWith("t", 11)
				runWith("alt", 12)
				assert.Equal(t, []int{11, 12}, col.payloads())
			case "diamond":
				reg.Register(&stubNode{
					typ: "inspect", inputs: []string{"in"}, outputs: outPorts,
					fn: func(_ context.Context, _ engine.ExecContext, inputs map[string]*engine.Msg) (map[string]*engine.Msg, error) {
						msg := inputs["in"]
						assert.Equal(t, "light", msg.Topic)
						assert.Equal(t, "test", msg.Meta["source"])
						return map[string]*engine.Msg{"out": msg}, nil
					},
				})
				g.Nodes = append(g.Nodes, gnode("a", "inspect"), gnode("b", "inspect"), gnode("after", "inspect"))
				g.Edges = []flow.Edge{
					gedge("t", "out", "a", "in"), gedge("t", "out", "b", "in"),
					gedge("a", "out", "m", "in_1"), gedge("b", "out", "m", "in_2"),
					gedge("m", "out", "after", "in"), gedge("after", "out", "sink", "in"),
				}
				runWith("t", 11)
				assert.Equal(t, []int{11, 11}, col.payloads())
			case "split and join":
				reg.Register(fanStub("fixture-split", 2))
				g.Nodes = append(g.Nodes, gnode("s", "fixture-split"), flow.Node{ID: "j", Type: "join", Config: json.RawMessage(`{"mode":"array"}`)})
				g.Edges = []flow.Edge{gedge("t", "out", "s", "in"), gedge("s", "out", "m", "in_1"), gedge("m", "out", "j", "in"), gedge("j", "out", "sink", "in")}
				runWith("t", 11)
				require.Len(t, col.seen, 1)
				assert.Equal(t, []any{0, 1}, col.seen[0])
				assert.Empty(t, col.groups[0])
			}
		})
	}
}
