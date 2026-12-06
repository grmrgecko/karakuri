package http

import (
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grmrgecko/karakuri/pkg/middleware"
	"github.com/stretchr/testify/assert"
)

// TestFrameHeaders verifies who may frame Karakuri's pages: any page for a
// keyed dashboard view, and only the trusted origins for everything else,
// including the Flows page a Home Assistant sidebar entry shows.
func TestFrameHeaders(t *testing.T) {
	const origin = "https://ha.example.com:8123"
	const both = origin + " http://10.0.0.5:8123"
	const id = "9074196b-59d9-42f5-9ca9-9bc5c977f071"
	const anyPage = "http: https:"
	for _, tc := range []struct {
		path    string
		trusted []string
		// ancestors is the frame-ancestors source list, empty when framing is denied.
		ancestors string
	}{
		{"/embed/dashboard/" + id, []string{origin}, origin},
		{"/embed/dashboard/" + id + "?view=draft", []string{origin}, origin},
		{"/embed/dashboard/" + id, nil, ""},
		{"/embed/dashboard/" + id + "?token=kk_pin", nil, anyPage},
		{"/embed/dashboard/" + id + "?token=kk_pin", []string{origin}, anyPage},
		{"/embed/dashboard/" + id + "?token=", nil, ""},
		{"/embed/dashboard/" + id + "/edit?token=kk_pin", nil, ""},
		{"/embed/dashboard/" + id + "/edit?token=kk_pin", []string{origin}, origin},
		{"/embed%2Fdashboard/" + id + "?token=kk_pin", nil, ""},
		{"/embed/dashboard/slug?token=kk_pin", nil, ""},
		{"/dashboard/" + id + "?token=kk_pin", nil, ""},
		{"/flows", nil, ""},
		{"/flows", []string{origin}, origin},
		{"/flows", []string{origin, "http://10.0.0.5:8123"}, both},
		{"/login", []string{origin}, origin},
	} {
		t.Run(tc.path+" trusted="+strings.Join(tc.trusted, ","), func(t *testing.T) {
			trusted := func() []string { return tc.trusted }
			h := middleware.SecurityHeaders(frameHeaders(trusted, nethttp.HandlerFunc(func(w nethttp.ResponseWriter, _ *nethttp.Request) {
				w.WriteHeader(nethttp.StatusOK)
			})))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, tc.path, nil))
			if tc.ancestors != "" {
				assert.Empty(t, rec.Header().Get("X-Frame-Options"))
				assert.Equal(t, "frame-ancestors "+tc.ancestors, rec.Header().Get("Content-Security-Policy"))
			} else {
				assert.Equal(t, "DENY", rec.Header().Get("X-Frame-Options"))
				assert.Empty(t, rec.Header().Get("Content-Security-Policy"))
			}
		})
	}
}

// TestCORSOriginsIsAList locks server.cors_origins as a comma-separated list,
// the form server.trusted_proxies beside it takes. The whole setting was
// handed to the CORS layer as one origin, so naming two origins allowed
// neither and a second frontend host could not be configured. An empty
// setting still allows no origin: an empty list would allow every one.
func TestCORSOriginsIsAList(t *testing.T) {
	cases := []struct {
		name    string
		setting string
		origin  string
		want    string
	}{
		{"the only origin", "https://home.example", "https://home.example", "https://home.example"},
		{"the first of two", "https://home.example, https://panel.example", "https://home.example", "https://home.example"},
		{"the second of two", "https://home.example, https://panel.example", "https://panel.example", "https://panel.example"},
		{"an origin not listed", "https://home.example, https://panel.example", "https://other.example", ""},
		{"the wildcard", "*", "https://other.example", "*"},
		{"an empty setting", "", "https://home.example", ""},
		{"a setting of only separators", " , ", "https://home.example", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := corsHandler(tc.setting)(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, _ *nethttp.Request) {
				w.WriteHeader(nethttp.StatusNoContent)
			}))
			req := httptest.NewRequest(nethttp.MethodGet, "/api/health", nil)
			req.Header.Set("Origin", tc.origin)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			assert.Equal(t, tc.want, rec.Header().Get("Access-Control-Allow-Origin"),
				"only a listed origin is allowed, and it is answered by name")
		})
	}
}
