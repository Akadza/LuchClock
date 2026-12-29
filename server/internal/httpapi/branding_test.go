package httpapi

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDashboardOptionalBranding(t *testing.T) {
	dir := t.TempDir()
	get := func(h http.Handler, path string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		return res
	}
	mux := http.NewServeMux()
	registerDashboardWithBrand(mux, dir)
	page := get(mux, "/").Body.String()
	if strings.Contains(page, "<body class=\"has-tower\">") || strings.Contains(page, "src=\"/assets/brand-logo\"") {
		t.Fatal("missing assets must not create broken image references")
	}
	if got := get(mux, "/assets/brand-logo").Code; got != http.StatusNotFound {
		t.Fatalf("missing logo status = %d", got)
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var logo, tower bytes.Buffer
	if err := png.Encode(&logo, img); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&tower, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "logo.png"), logo.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tower.jpg"), tower.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	mux = http.NewServeMux()
	registerDashboardWithBrand(mux, dir)
	for _, route := range []string{"/", "/devices/clock-1"} {
		page = get(mux, route).Body.String()
		if !strings.Contains(page, `src="/assets/brand-logo"`) || strings.Contains(page, "has-tower") {
			t.Fatalf("unexpected branding on %s", route)
		}
	}
	res := get(mux, "/assets/brand-logo")
	if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "image/png" || !bytes.Equal(res.Body.Bytes(), logo.Bytes()) {
		t.Fatal("wrong logo response")
	}
	if got := get(mux, "/assets/tower.jpg").Code; got != http.StatusNotFound {
		t.Fatalf("legacy background status = %d, want 404", got)
	}
}
