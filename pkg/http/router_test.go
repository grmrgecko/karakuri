package http

import (
	nethttp "net/http"
	"net/http/httptest"
	"testing"

	"github.com/grmrgecko/karakuri/pkg/middleware"
	"github.com/stretchr/testify/assert"
)

// TestDashboardFrameHeaders verifies that only the dedicated view can be framed.
func TestDashboardFrameHeaders(t *testing.T) {
	const origin = "https://ha.example.com:8123"
	const id = "9074196b-59d9-42f5-9ca9-9bc5c977f071"
	for _, tc := range []struct {
		path   string
		origin string
		allow  bool
	}{
		{"/embed/dashboard/" + id, origin, true},
		{"/embed/dashboard/" + id + "?view=draft", origin, true},
		{"/embed/dashboard/" + id, "", false},
		{"/embed/dashboard/" + id + "/edit", origin, false},
		{"/embed%2Fdashboard/" + id, origin, false},
		{"/embed/dashboard/slug", origin, false},
		{"/dashboard/" + id, origin, false},
		{"/flows", origin, false},
		{"/login", origin, false},
	} {
		t.Run(tc.path+" origin="+tc.origin, func(t *testing.T) {
			h := middleware.SecurityHeaders(dashboardFrameHeaders(tc.origin, nethttp.HandlerFunc(func(w nethttp.ResponseWriter, _ *nethttp.Request) {
				w.WriteHeader(nethttp.StatusOK)
			})))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, tc.path, nil))
			if tc.allow {
				assert.Empty(t, rec.Header().Get("X-Frame-Options"))
				assert.Equal(t, "frame-ancestors "+origin, rec.Header().Get("Content-Security-Policy"))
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
