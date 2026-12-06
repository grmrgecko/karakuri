package homeassistant

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"sync"

	"github.com/google/uuid"
	"github.com/grmrgecko/karakuri/internal/config"
	"go.uber.org/zap"
)

// frameOrigins holds, per running connection, the browser origins its Home
// Assistant is reached at. Karakuri lets those origins frame its pages, so a
// sidebar entry can show them without configuring each address by hand.
var frameOrigins = struct {
	sync.RWMutex
	byConnection map[uuid.UUID][]string
}{byConnection: map[uuid.UUID][]string{}}

// FrameOrigins returns the browser origins every running Home Assistant
// connection reports, sorted and without duplicates.
func FrameOrigins() []string {
	frameOrigins.RLock()
	defer frameOrigins.RUnlock()
	origins := []string{}
	for _, list := range frameOrigins.byConnection {
		origins = append(origins, list...)
	}
	slices.Sort(origins)
	return slices.Compact(origins)
}

// setFrameOrigins records a connection's origins; nil forgets the connection.
// A canceled ctx records nothing, so a discovery that finishes after Stop
// cannot bring back the origins Stop forgot.
func setFrameOrigins(ctx context.Context, id uuid.UUID, origins []string) {
	frameOrigins.Lock()
	defer frameOrigins.Unlock()
	if ctx.Err() != nil {
		return
	}
	if origins == nil {
		delete(frameOrigins.byConnection, id)
		return
	}
	frameOrigins.byConnection[id] = origins
}

// originsOf reduces addresses to the distinct origins safe to frame Karakuri,
// skipping blanks and anything FrameOrigin refuses.
func originsOf(addresses ...string) []string {
	origins := []string{}
	for _, address := range addresses {
		parsed, err := url.Parse(address)
		if err != nil || parsed.Host == "" {
			continue
		}
		origin, ok := config.FrameOrigin(parsed.Scheme + "://" + parsed.Host)
		if ok && !slices.Contains(origins, origin) {
			origins = append(origins, origin)
		}
	}
	return origins
}

// discoverFrameOrigins adds the internal and external URLs Home Assistant is
// configured with to the connection's own address. Browsers usually reach Home
// Assistant at one of those, not at the address Karakuri connects to.
func (d *Driver) discoverFrameOrigins(ctx context.Context) {
	reply, _, err := d.command(ctx, map[string]any{"type": "get_config"}, nil)
	if err != nil {
		d.log.Debug("homeassistant frame origin discovery failed", zap.Error(err))
		return
	}
	var cfg struct {
		ExternalURL string `json:"external_url"`
		InternalURL string `json:"internal_url"`
	}
	if err := json.Unmarshal(reply.Result, &cfg); err != nil {
		d.log.Debug("homeassistant frame origin discovery failed", zap.Error(err))
		return
	}
	origins := originsOf(d.cfg.BaseURL, cfg.ExternalURL, cfg.InternalURL)
	setFrameOrigins(ctx, d.id, origins)
	d.log.Debug("homeassistant frame origins", zap.Strings("origins", origins))
}
