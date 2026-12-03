package ai

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
)

// DefaultModelCatalogURL is the public catalog of model limits the server
// refreshes from. It lists context windows and output caps per provider.
const DefaultModelCatalogURL = "https://models.dev/api.json"

// catalogRefreshInterval spaces catalog refreshes. The catalog changes when
// providers release models, and an unchanged catalog costs one conditional
// request.
const catalogRefreshInterval = time.Hour

// catalogFetchTimeout bounds one catalog download.
const catalogFetchTimeout = time.Minute

// catalogMaxBytes bounds a downloaded catalog so a misbehaving endpoint
// cannot exhaust memory.
const catalogMaxBytes = 64 << 20

// catalogProviderIDs maps built-in providers to their catalog provider IDs.
// Providers missing here are matched by API base URL instead.
var catalogProviderIDs = map[string]string{
	ProviderOpenAI:    "openai",
	ProviderAnthropic: "anthropic",
	ProviderGemini:    "google",
}

// bundledCatalog is the compressed catalog snapshot shipped with the binary,
// used until a refresh succeeds and on servers without internet access.
// Regenerate it with `make model-catalog`.
//
//go:embed catalog_snapshot.json.gz
var bundledCatalog []byte

// ModelLimits is a model's context window and output cap in tokens. Zero
// means the catalog does not list the value.
type ModelLimits struct {
	Context int `json:"context,omitempty"`
	Output  int `json:"output,omitempty"`
}

// catalogModel is the part of a catalog model entry the server reads.
type catalogModel struct {
	Limit ModelLimits `json:"limit"`
}

// catalogProvider is the part of a catalog provider entry the server reads.
// API is the base URL of providers served through an OpenAI-compatible API.
type catalogProvider struct {
	API    string                  `json:"api,omitempty"`
	Models map[string]catalogModel `json:"models"`
}

// catalogFile is the on-disk cache: the trimmed catalog and the validator
// that lets the next refresh skip an unchanged download.
type catalogFile struct {
	ETag      string                     `json:"etag,omitempty"`
	UpdatedAt time.Time                  `json:"updated_at"`
	Providers map[string]catalogProvider `json:"providers"`
}

// modelCatalog is a loaded catalog indexed for lookup.
type modelCatalog struct {
	file  catalogFile
	byAPI map[string]string
}

// activeCatalog is the catalog lookups read; nil until first use.
var activeCatalog atomic.Pointer[modelCatalog]

// parseCatalog decodes the published catalog, keyed by provider ID, keeping
// only API base URLs and limits. A provider or model that does not decode is
// skipped rather than failing the catalog.
func parseCatalog(raw []byte) (map[string]catalogProvider, error) {
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("model catalog is not a JSON object: %w", err)
	}
	providers := make(map[string]catalogProvider, len(entries))
	for id, entry := range entries {
		var head struct {
			API    string                     `json:"api"`
			Models map[string]json.RawMessage `json:"models"`
		}
		if json.Unmarshal(entry, &head) != nil {
			continue
		}
		p := catalogProvider{API: head.API, Models: map[string]catalogModel{}}
		for modelID, rawModel := range head.Models {
			var m catalogModel
			if json.Unmarshal(rawModel, &m) != nil {
				continue
			}
			if m.Limit.Context <= 0 && m.Limit.Output <= 0 {
				continue
			}
			p.Models[modelID] = catalogModel{Limit: ModelLimits{Context: max(m.Limit.Context, 0), Output: max(m.Limit.Output, 0)}}
		}
		if len(p.Models) > 0 {
			providers[id] = p
		}
	}
	if len(providers) == 0 {
		return nil, errors.New("model catalog lists no model limits")
	}
	return providers, nil
}

// newModelCatalog indexes a catalog file by normalized API base URL.
func newModelCatalog(file catalogFile) *modelCatalog {
	c := &modelCatalog{file: file, byAPI: map[string]string{}}
	for id, p := range file.Providers {
		if key := catalogAPIKey(p.API); key != "" {
			c.byAPI[key] = id
		}
	}
	return c
}

// catalogAPIKey normalizes a base URL for matching: host and path, without
// scheme, trailing slash, or a trailing /v1.
func catalogAPIKey(base string) string {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Host == "" {
		return ""
	}
	path := strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/v1")
	return strings.ToLower(u.Host) + path
}

// lookup returns the limits listed for a model on a provider. The provider
// is found by its built-in mapping, else by base URL.
func (c *modelCatalog) lookup(provider, baseURL, model string) ModelLimits {
	id, ok := catalogProviderIDs[provider]
	if !ok {
		id = c.byAPI[catalogAPIKey(baseURL)]
	}
	p, ok := c.file.Providers[id]
	if !ok {
		return ModelLimits{}
	}
	if m, ok := p.Models[model]; ok {
		return m.Limit
	}
	// Gemini model IDs are sometimes written with their resource prefix.
	if m, ok := p.Models[strings.TrimPrefix(model, "models/")]; ok {
		return m.Limit
	}
	return ModelLimits{}
}

// WriteCatalogSnapshot trims a published catalog to the limits the server
// reads and writes it gzip-compressed in the bundled snapshot format.
func WriteCatalogSnapshot(w io.Writer, raw []byte, updatedAt time.Time) error {
	providers, err := parseCatalog(raw)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(w)
	if err := json.NewEncoder(zw).Encode(catalogFile{UpdatedAt: updatedAt.UTC(), Providers: providers}); err != nil {
		return err
	}
	return zw.Close()
}

// loadBundledCatalog decodes the snapshot shipped with the binary.
func loadBundledCatalog() (*modelCatalog, error) {
	zr, err := gzip.NewReader(bytes.NewReader(bundledCatalog))
	if err != nil {
		return nil, fmt.Errorf("bundled model catalog: %w", err)
	}
	defer zr.Close()
	var file catalogFile
	if err := json.NewDecoder(zr).Decode(&file); err != nil {
		return nil, fmt.Errorf("bundled model catalog: %w", err)
	}
	return newModelCatalog(file), nil
}

// currentCatalog returns the active catalog, loading the bundled snapshot on
// first use.
func currentCatalog() *modelCatalog {
	if c := activeCatalog.Load(); c != nil {
		return c
	}
	c, err := loadBundledCatalog()
	if err != nil {
		c = newModelCatalog(catalogFile{})
	}
	activeCatalog.CompareAndSwap(nil, c)
	return activeCatalog.Load()
}

// CatalogLimits returns the catalog limits for a model on a provider and
// base URL, or zero limits when the catalog does not list it.
func CatalogLimits(provider, baseURL, model string) ModelLimits {
	return currentCatalog().lookup(provider, baseURL, model)
}

// RunModelCatalog keeps the catalog current until ctx ends. It loads the
// cache file, then refreshes from source every hour, saving each changed
// catalog back to the cache. An empty source keeps the bundled snapshot and
// the cache. Failures are logged and the previous catalog stays in use.
func RunModelCatalog(ctx context.Context, source, cachePath string, log *zap.Logger) {
	if log == nil {
		log = zap.NewNop()
	}
	if cached, err := readCatalogFile(cachePath); err == nil {
		activeCatalog.Store(newModelCatalog(cached))
		log.Debug("model catalog loaded from cache", zap.String("path", cachePath), zap.Time("updated_at", cached.UpdatedAt))
	} else if !errors.Is(err, os.ErrNotExist) {
		log.Error("model catalog cache unreadable", zap.String("path", cachePath), zap.Error(err))
	}
	if source == "" {
		return
	}

	ticker := time.NewTicker(catalogRefreshInterval)
	defer ticker.Stop()
	for {
		if since := time.Since(currentCatalog().file.UpdatedAt); since >= catalogRefreshInterval {
			refreshCatalog(ctx, source, cachePath, log)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// refreshCatalog downloads the catalog when it changed and installs it.
func refreshCatalog(ctx context.Context, source, cachePath string, log *zap.Logger) {
	current := currentCatalog().file
	fetchCtx, cancel := context.WithTimeout(ctx, catalogFetchTimeout)
	defer cancel()
	providers, etag, err := fetchCatalog(fetchCtx, source, current.ETag)
	if err != nil {
		if ctx.Err() == nil {
			log.Error("model catalog refresh failed", zap.String("url", source), zap.Error(err))
		}
		return
	}
	next := catalogFile{ETag: etag, UpdatedAt: time.Now().UTC(), Providers: providers}
	if providers == nil {
		// Unchanged since the last download; only the refresh time moves.
		next.Providers = current.Providers
		next.ETag = current.ETag
	}
	activeCatalog.Store(newModelCatalog(next))
	if providers != nil {
		log.Info("model catalog updated", zap.Int("providers", len(providers)))
	} else {
		log.Debug("model catalog unchanged")
	}
	if cachePath != "" {
		if err := writeCatalogFile(cachePath, next); err != nil {
			log.Error("model catalog cache write failed", zap.String("path", cachePath), zap.Error(err))
		}
	}
}

// fetchCatalog downloads and parses the catalog. A nil provider map with no
// error means the server answered 304 for the given ETag.
func fetchCatalog(ctx context.Context, source, etag string) (map[string]catalogProvider, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", "application/json")
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return nil, etag, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("catalog request returned %s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, catalogMaxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(raw) > catalogMaxBytes {
		return nil, "", fmt.Errorf("catalog is larger than %d bytes", catalogMaxBytes)
	}
	providers, err := parseCatalog(raw)
	if err != nil {
		return nil, "", err
	}
	return providers, resp.Header.Get("ETag"), nil
}

func readCatalogFile(path string) (catalogFile, error) {
	var file catalogFile
	if path == "" {
		return file, os.ErrNotExist
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return file, err
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return file, err
	}
	if len(file.Providers) == 0 {
		return file, errors.New("cached model catalog lists no providers")
	}
	return file, nil
}

// writeCatalogFile replaces the cache atomically so a crash mid-write never
// leaves a truncated catalog behind.
func writeCatalogFile(path string, file catalogFile) error {
	raw, err := json.Marshal(file)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
