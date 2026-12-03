package flow

import (
	"encoding/json"
	"fmt"
	"math"
)

// NodeTypeMerge is the independent message fan-in node.
const NodeTypeMerge = "merge"

// mergeInputCount returns zero when the configured input count is invalid.
func mergeInputCount(raw json.RawMessage) int {
	cfg := struct {
		InputCount *float64 `json:"input_count"`
	}{}
	if len(raw) != 0 && json.Unmarshal(raw, &cfg) != nil {
		return 0
	}
	if cfg.InputCount == nil {
		return 2
	}
	if *cfg.InputCount < 2 || *cfg.InputCount > 16 || math.Trunc(*cfg.InputCount) != *cfg.InputCount {
		return 0
	}
	return int(*cfg.InputCount)
}

// MergeInputs builds independently dispatched, numbered message inputs.
func MergeInputs(raw json.RawMessage) []PortSpec {
	count := mergeInputCount(raw)
	inputs := make([]PortSpec, 0, count)
	for i := 1; i <= count; i++ {
		inputs = append(inputs, PortSpec{
			ID: fmt.Sprintf("in_%d", i), Label: fmt.Sprintf("In %d", i), Type: PortAny, Optional: true,
		})
	}
	return inputs
}
