# Tasks for independent event routing

**Feature**: `specs/002-flow-authoring`
**Input**: spec.md and plan.md.

## Merge (US4)

**Independent check**: Run two triggers independently and route two messages
from a single run through Merge to a common downstream node.

- [x] T001 [US4] Register Merge in `pkg/nodes/core/core.go` and derive its numbered inputs through `pkg/flow/ports.go` and `frontend/src/lib/utils/nodePorts.ts`. Preserve retained wire IDs and ordinary single-source validation.
- [x] T002 [US4] Implement independent downstream dispatch from Merge in `pkg/engine/run.go`. Cover separate triggers, same-run ungrouped arrivals, grouped arrivals through Split/Join, and message envelope preservation in engine regressions.
- [x] T003 [US4] Document Merge in `docs/flow-authoring.md`. Run server and frontend Makefile checks, validate a multi-trigger draft through MCP, and resize the inputs in an unsaved browser draft with settled screenshots and a console check. Restart and verify the development service.

T001 precedes T002. T003 follows both.

Verification covered both trigger sources independently, two arrivals within
the same run, and Split through Merge into Join. MCP accepted a graph with
four inputs and rejected a wire to a removed input. In an unsaved canvas,
changing two inputs to four and back updated the handles with no console
errors. The temporary empty flow used to open the canvas was removed.
