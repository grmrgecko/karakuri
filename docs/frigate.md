# Frigate NVR

A Frigate NVR connection talks directly to a Frigate server over its HTTP API
and WebSocket, with no MQTT broker or Frigate-side changes needed. Frigate
continues handling recording, detection, and storage while Karakuri displays
cameras on dashboards, triggers flows on detections and reviews, and toggles
camera switches. Karakuri never stores video; it relays images, streams, and
clips from Frigate on demand.

## Connecting

Add a connection of kind **Frigate NVR** under **Settings > Connections**:

| Field | Description |
| --- | --- |
| URL | Base URL of your Frigate server, such as `http://frigate.local:5000`. Port `5000` is Frigate's internal unauthenticated port; port `8971` requires login. |
| Username, Password | Frigate credentials when connecting to an authenticated URL. The password is stored encrypted and never displayed again. |
| Skip TLS verification | Allow self-signed certificates, such as Frigate's default certificate on port `8971`. |
| CA certificate | PEM certificate to trust instead of the system root bundle. |

Clicking **Test** reports Frigate's version and camera names (for example,
`Frigate 0.18.2, 5 cameras: doorbell, house_back, house_front, kitchen,
living_room`), or the failure reason (`login refused`, `frigate requires a
login`, or a network error).

The connection maintains an open WebSocket to Frigate and polls Frigate's stats
every 15 seconds to track which cameras are receiving frames; any camera at 0
fps is marked unavailable. Cameras added to Frigate's config appear on the next
stats poll. If Frigate restarts or the network drops, the connection enters an
error state and reconnects with exponential backoff from 1 second up to 60
seconds. Authenticated sessions renew automatically when they expire.

## Cameras on dashboards

The **Camera** widget supports **NVR camera (Frigate)** as its source. Pick a
connection and camera, choose a live MJPEG stream or periodic snapshots, and
optionally enable **Draw boxes around tracked objects**. The widget requests a
live stream scaled to fit its container in height steps of 180, 360, 480, 720,
and 1080 pixels. Viewers watching the same camera with identical height, FPS,
and bounding-box settings share one upstream stream from Frigate, which closes
10 seconds after the last viewer leaves.

The **NVR Events** widget lists recent events for one camera or for all cameras
(**Every camera**), showing label, zones, score, timestamp, and a thumbnail. It
updates as events start and end, and tapping an event plays its clip.

Dashboard access stays scoped to the cameras placed on the dashboard. A Camera
widget grants access to that camera's snapshots, stream, events, and event
media; an NVR Events widget set to **Every camera** grants all cameras on that
connection. Requests for unbound cameras return 403. A camera receiving no
frames returns 503, which the widget displays as unavailable.

## Camera switches as devices

Open **Settings > Devices > Add from Frigate** (or use `discover_entities` and
`add_entities` over MCP) to list each camera's `detect`, `record`, `snapshots`,
and `motion` switches. Each switch imports as a toggle device named
`<camera> <feature>` (such as `doorbell detect`) with object ID
`<camera>/<feature>`. Toggling it sends the change to Frigate and updates the
device once Frigate confirms the new state. To add all camera switches
automatically, enable auto import on the connection; see
[Device auto import](device-auto-import.md).

A camera switch reports offline when its camera receives no frames, and unknown
while Frigate is unreachable. If a camera is removed from Frigate's config, its
switches are marked missing until it returns.

Turning `detect` or `record` off stops Frigate from monitoring or recording that
camera, so only expose those switches on dashboards where you want viewers to
change them.

## Nodes

Frigate nodes are located in the **NVR** folder:

- **NVR Event** (`nvr-event`) triggers on tracked objects. Filters:

  | Field | Description |
  | --- | --- |
  | Cameras | Comma-separated camera names (empty matches all cameras). |
  | Labels | Object labels such as `person`, `car`, or `dog`. |
  | Sub label contains | Case-insensitive match against a recognized face or license plate. |
  | Zones | Matches objects in any listed zone (`start` and `update` fire when entering a zone; `end` fires if the object visited any listed zone). |
  | Minimum score | Frigate confidence threshold from `0` to `1`. |
  | Stages | `start` (tracking begins), `end` (tracking ends), or `update` (every change). Because Frigate emits multiple updates per second for moving objects, most flows filter on `start`, `end`, or specific zones. |

  Example payload:

  ```json
  { "id": "1793910167.825535-bsyysr", "camera": "doorbell", "label": "person",
    "sub_label": null, "zones": ["driveway"], "entered_zones": ["driveway"],
    "score": 0.86, "stage": "start", "start_time": "2026-10-31T15:20:55Z",
    "end_time": null, "has_clip": true, "has_snapshot": true,
    "snapshot": "/api/connections/<id>/nvr/events/<event>/snapshot",
    "thumbnail": "/api/connections/<id>/nvr/events/<event>/thumbnail",
    "clip": "/api/connections/<id>/nvr/events/<event>/clip",
    "connection_id": "<id>" }
  ```

  `zones` lists the object's current zones (or all zones it entered, on `end`),
  and `entered_zones` lists zones newly entered on this event. Media URLs route
  through Karakuri's authenticated relay.

- **NVR Review** (`nvr-review`) triggers on Frigate review items (alerts and
  detections). Filter by camera, severity (`alert`, `detection`, or `any`), and
  stage. The payload is `{id, camera, severity, objects, zones, stage,
  start_time, end_time, connection_id}`.

- **NVR Image** (`nvr-image`) fetches a camera's latest frame (optionally scaled
  by height and with bounding boxes) or a specific event's snapshot (set
  **Event** to `{{ payload.id }}` after an NVR Event trigger). The **Bytes**
  output emits the JPEG with `meta.content_type` set for notification
  attachments; the **Image** output emits a typed `image` value for an AI
  agent's **Images** socket. Unavailable cameras and unknown event IDs route to
  the node's error branch and can be retried.

Triggers fire only while connected. Karakuri does not replay Frigate events that
occurred during a disconnect.

## MCP

- `list_nvr_cameras {connection_id}` lists cameras with their zones, tracked
  objects, switches, and active frame status.
- `list_nvr_events {connection_id, cameras?, labels?, zones?, limit?}` lists
  recent events newest first, including relay media paths.
- `get_nvr_snapshot {connection_id, camera, height?, bbox?}` returns the latest
  frame as an image.
- `discover_entities` and `add_entities` import camera switches as devices.

## Limits

| Limit | Value |
| --- | --- |
| Snapshot | 5 MB, 10-second timeout |
| Thumbnail | 1 MB |
| Event list | 100 events |
| Clip | Relayed for the duration of the viewer's request as Frigate builds and streams it |
| Live stream | 1 to 10 fps (default 5); one upstream stream per unique `(camera, height, fps, bbox)` combination |
| Stats poll | Every 15 seconds |
| Reconnect backoff | 1 second, doubling up to 60 seconds |

Karakuri does not record, detect, transcode, or archive video, and does not proxy
WebRTC or go2rtc restreams.
