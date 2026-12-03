# Tasks for independent event routing

**Feature**: `specs/002-flow-authoring`
**Input**: spec.md and plan.md.

## Merge (US4)

**Independent check**: Run two triggers independently and route two messages
from a single run through Merge to a common downstream node.

- [ ] T001 [US4] Register Merge in `pkg/nodes/core/core.go` and derive its numbered inputs through `pkg/flow/ports.go` and `frontend/src/lib/utils/nodePorts.ts`. Preserve retained wire IDs and ordinary single-source validation.
- [ ] T002 [US4] Implement independent downstream dispatch from Merge in `pkg/engine/run.go`. Cover separate triggers, same-run ungrouped arrivals, grouped arrivals through Split/Join, and message envelope preservation in engine regressions.
- [ ] T003 [US4] Document Merge in `docs/flow-authoring.md`. Run server and frontend Makefile checks, validate a multi-trigger draft through MCP, and resize the inputs in an unsaved browser draft with settled screenshots and a console check. Restart and verify the development service.

T001 precedes T002. T003 follows both.
