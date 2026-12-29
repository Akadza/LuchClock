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
	page = get(mux, "/").Body.String()
	if !strings.Contains(page, "src=\"/assets/brand-logo\"") || !strings.Contains(page, "<body class=\"has-tower\">") {
		t.Fatal("configured branding not included")
	}
	for _, tc := range []struct {
		path, media string
		want        []byte
	}{
		{"/assets/brand-logo", "image/png", logo.Bytes()},
		{"/assets/tower.jpg", "image/jpeg", tower.Bytes()},
	} {
		res := get(mux, tc.path)
		if res.Code != http.StatusOK || res.Header().Get("Content-Type") != tc.media || !bytes.Equal(res.Body.Bytes(), tc.want) {
			t.Fatalf("wrong asset response for %s", tc.path)
		}
	}
}
