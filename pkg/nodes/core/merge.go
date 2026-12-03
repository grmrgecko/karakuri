package core

import (
	"context"

	"github.com/grmrgecko/karakuri/pkg/engine"
	"github.com/grmrgecko/karakuri/pkg/flow"
)

// MergeNode forwards every arriving message through a shared output.
type MergeNode struct{}

func (MergeNode) Meta() engine.NodeMeta {
	return engine.NodeMeta{
		Type: flow.NodeTypeMerge, Label: "Merge", Folder: flow.FolderLogic, Icon: "las la-code-branch",
		Description: "Routes independent message inputs to one output", DynamicPorts: true,
		Inputs:  flow.MergeInputs(nil),
		Outputs: []engine.PortSpec{{ID: "out", Label: "Out", Type: flow.PortAny}},
		ConfigSpec: []engine.FieldSpec{{
			ID: "input_count", Label: "Inputs", Type: flow.FieldNumber, Default: 2,
			Help: "Number of independent message inputs, from 2 to 16.",
		}},
	}
}

func (MergeNode) Execute(_ context.Context, ec engine.ExecContext, inputs map[string]*engine.Msg) (map[string][]*engine.Msg, error) {
	var messages []*engine.Msg
	for _, id := range inputOrder(ec.Ports(), inputs) {
		messages = append(messages, inputs[id])
	}
	return map[string][]*engine.Msg{"out": messages}, nil
}
