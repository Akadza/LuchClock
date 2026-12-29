package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashboardServesEmbeddedAssets(t *testing.T) {
	h := NewHandler()
	cases := []struct {
		path, media, contains string
	}{
		{"/", "text/html", "LuchClock"},
		{"/assets/dashboard.css", "text/css", ".device-grid"},
		{"/assets/dashboard.js", "application/javascript", "new EventSource"},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			res := httptest.NewRecorder()
			h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if res.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", res.Code)
			}
			if !strings.HasPrefix(res.Header().Get("Content-Type"), tc.media) || !strings.Contains(res.Body.String(), tc.contains) {
				t.Fatalf("wrong media or missing resource for %s", tc.path)
			}
		})
	}
}
