package httpapi

import (
	"bytes"
	"crypto/x509"
	"io"
	"net/http"
	"os"
	"time"
)

const CRLEndpoint = "/pki/ca.crl"
const maxCRLBytes = 128 * 1024

// The CA atomically replaces a signed DER CRL on disk. Read it on demand so
// periodic refresh does not restart the dashboard or touch the private CA key.
func serveCRL(w http.ResponseWriter, req *http.Request, path string) {
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "CRL unavailable", http.StatusServiceUnavailable)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxCRLBytes {
		http.Error(w, "CRL unavailable", http.StatusServiceUnavailable)
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, maxCRLBytes+1))
	crl, parseErr := x509.ParseRevocationList(data)
	now := time.Now()
	if err != nil || len(data) > maxCRLBytes || parseErr != nil ||
		now.Before(crl.ThisUpdate) || !now.Before(crl.NextUpdate) {
		http.Error(w, "CRL unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/pkix-crl")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, req, "ca.crl", time.Time{}, bytes.NewReader(data))
}
