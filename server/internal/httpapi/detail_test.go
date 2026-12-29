package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeviceDetailRoutes(t *testing.T) {
	h := NewHandler()
	for i := 1; i <= 4; i++ {
		id := fmt.Sprintf("clock-%d", i)
		res := httptest.NewRecorder()
		h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/devices/"+id, nil))
		if res.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", id, res.Code)
		}
		if !strings.Contains(res.Body.String(), "data-device=\""+id+"\"") {
			t.Fatalf("page does not identify %s", id)
		}
	}
	for _, path := range []string{"/devices/clock-5", "/devices/unknown", "/devices/clock-1/extra"} {
		res := httptest.NewRecorder()
		h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		if res.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404", path, res.Code)
		}
	}
}
