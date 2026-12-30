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
	if strings.Contains(page, "has-background") || strings.Contains(page, "src=\"/assets/brand-logo\"") {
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

func TestDashboardOptionalBackground(t *testing.T) {
	dir := t.TempDir()
	get := func(h http.Handler, path string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		h.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		return res
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		data []byte
		want int
	}{
		{"missing", nil, http.StatusNotFound},
		{"invalid", []byte("not an image"), http.StatusNotFound},
		{"valid", jpg.Bytes(), http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.data != nil {
				if err := os.WriteFile(filepath.Join(dir, "background.jpg"), tc.data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			mux := http.NewServeMux()
			registerDashboardWithBrand(mux, dir)
			res := get(mux, "/assets/background.jpg")
			if res.Code != tc.want {
				t.Fatalf("background status = %d, want %d", res.Code, tc.want)
			}
			if tc.want == http.StatusOK && (!bytes.Equal(res.Body.Bytes(), tc.data) || res.Header().Get("Content-Type") != "image/jpeg") {
				t.Fatal("wrong background response")
			}
			for _, route := range []string{"/", "/devices/clock-1"} {
				if got := strings.Contains(get(mux, route).Body.String(), `class="has-background"`); got != (tc.want == http.StatusOK) {
					t.Fatalf("unexpected background class on %s", route)
				}
			}
		})
	}
}

func TestDashboardFavicon(t *testing.T) {
	mux := http.NewServeMux()
	registerDashboardWithBrand(mux, t.TempDir())
	for _, route := range []string{"/", "/devices/clock-1"} {
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, route, nil))
		if !strings.Contains(res.Body.String(), `rel="icon" type="image/svg+xml" href="/assets/favicon.svg"`) {
			t.Fatal("favicon link missing on", route)
		}
	}
	res := httptest.NewRecorder()
	mux.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/assets/favicon.svg", nil))
	if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "image/svg+xml" ||
		!bytes.Equal(res.Body.Bytes(), dashboardFavicon) || !bytes.Contains(res.Body.Bytes(), []byte("<svg ")) {
		t.Fatal("invalid favicon response")
	}
}
