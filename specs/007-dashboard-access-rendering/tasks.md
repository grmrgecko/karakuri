# Home Assistant dashboard pins

## US4 Open Karakuri from Home Assistant

- [x] T001 [US4] Add the opt-in framing origin and scope headers to the embed route in `internal/config/` and `pkg/http/`.
- [x] T002 [US4] Add the deployed dashboard embed and copyable sharing address in `frontend/src/`.
- [x] T003 [US4] Document native pinning and the Karakuri Flows shortcut in `docs/homeassistant.md`.
- [x] T004 [US4] Verify the framing policy, build and test the components, and verify the browser behavior.

## US4 Manage pins from the Share page

- [x] T005 [US4] Add authorized Home Assistant pin endpoints and WebSocket operations.
- [x] T006 [US4] Add connection selection, sidebar appearance, pin, update, and unpin to the Share page.
- [x] T007 [US4] Update the dashboard access requirements and Home Assistant setup guide.
- [x] T008 [US4] Verify title and icon updates, unpinning, and repeat pinning in Home Assistant.

## US4 Pin keys and Share page sections

- [x] T009 [US4] Add the `embed` and `operate` API key fields and exclude pin keys from render key handling in `pkg/models/` and `pkg/api/apikey_handler.go`.
- [x] T010 [US4] Resolve pin keys into an embed grant in `pkg/middleware/auth.go`, its control in `pkg/dashscope/` and `pkg/api/dashboard_handler.go`, and its socket in `cmd/karakuri/serve.go`.
- [x] T011 [US4] Create, reuse, replace, and delete pin keys from the pin endpoints, and allow keyed embed framing in `pkg/http/router.go`.
- [x] T012 [US4] Add key mode to the API client and embedded view, the operation option, and the separate Share page sections in `frontend/src/`.
- [x] T013 [US4] Update the Home Assistant, dashboard security, and configuration guides.
- [ ] T014 [US4] Test the pin key contract and framing headers, then verify pinning, operation, and unpinning in the browser.

## US4 Trusted frame origins and the Flows pin

- [x] T015 [US4] Add `security.frame_origins`, fold `security.home_assistant_origin` into it, and validate each origin in `internal/config/`.
- [x] T016 [US4] Record each running Home Assistant connection's address and reported internal and external URLs as frame origins in `pkg/integrations/homeassistant/`.
- [x] T017 [US4] Let trusted origins frame every SPA page in `pkg/http/router.go`, and report the mixed content warning to both pin forms.
- [x] T018 [US4] Share the managed sidebar entry code between dashboard pins and the Flows pin, and add the Flows pin endpoints in `pkg/api/ha_flows_pin_handler.go`.
- [x] T019 [US4] Add the Flows pin to the Home Assistant connection's edit dialog, and the framed media cookie for signed-in pages, in `frontend/src/`.
- [x] T020 [US4] Update the Home Assistant, dashboard security, and configuration guides.
- [x] T021 [US4] Pin Flows in Home Assistant, sign in inside the frame, and confirm an untrusted page cannot frame `/flows`.

## US4 Karakuri Assist sidebar placement

- [x] T022 [US4] Serve the sidebar module and the `karakuri_assist/info` command from Karakuri Assist in `homeassistant/custom_components/karakuri_assist/`, and ship the module in the release archive.
- [x] T023 [US4] Read Karakuri Assist's features and save the new tab choice with the Flows pin in `pkg/integrations/homeassistant/` and `pkg/api/ha_flows_pin_handler.go`.
- [x] T024 [US4] Offer **Open in a new tab** and describe the placement in the connection's sidebar section in `frontend/src/`.
- [x] T025 [US4] Update the Home Assistant guide and the Karakuri Assist README.
- [x] T027 [US4] Register the `karakuri:kuri` icon in Karakuri Assist, default the Flows pin to it or to `mdi:transit-detour`, and refuse `karakuri:` icons without it.
- [x] T028 [US4] Make placement below Settings a saved pin option like the new tab, and turn both on for a new pin when Karakuri Assist reports them.
- [x] T026 [US4] With the updated Karakuri Assist installed, verify placement below Settings, in-place navigation, the new tab, the Kuri icon, and Custom Sidebar standing down in the browser.
