package httpapi

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Akadza/LuchClock/server/internal/devices"
)

func TestCRLServedAndRefreshed(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil { t.Fatal(err) }
	now := time.Now().Truncate(time.Second)
	ca := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test CA"},
		NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour),
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		IsCA: true, BasicConstraintsValid: true, SubjectKeyId: []byte{1,2,3,4},
	}
	certDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &key.PublicKey, key)
	if err != nil { t.Fatal(err) }
	ca, err = x509.ParseCertificate(certDER)
	if err != nil { t.Fatal(err) }
	path := filepath.Join(t.TempDir(), "ca.crl")
	writeCRL := func(number int64, last, next time.Time) []byte {
		t.Helper()
		der, err := x509.CreateRevocationList(rand.Reader, &x509.RevocationList{
			Number: big.NewInt(number), ThisUpdate: last, NextUpdate: next,
		}, ca, key)
		if err != nil { t.Fatal(err) }
		if err := os.WriteFile(path, der, 0600); err != nil { t.Fatal(err) }
		return der
	}
	reg := devices.NewRegistry()
	defer reg.Journals().Close()
	access, err := ParseLANAccess("192.168.42.10:80", "192.168.42.0/24")
	if err != nil { t.Fatal(err) }
	h := access.ViewerHandler(reg, path)
	get := func(method, peer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://192.168.42.10"+CRLEndpoint, nil)
		req.RemoteAddr = peer
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for i := int64(1); i <= 2; i++ {
		der := writeCRL(i, now.Add(-time.Minute), now.Add(time.Hour))
		resp := get("GET", "192.168.42.20:4000")
		if resp.Code != 200 || resp.Header().Get("Content-Type") != "application/pkix-crl" ||
			!bytes.Equal(resp.Body.Bytes(), der) {
			t.Fatal("invalid CRL response", resp.Code, resp.Header())
		}
		crl, err := x509.ParseRevocationList(resp.Body.Bytes())
		if err != nil || crl.CheckSignatureFrom(ca) != nil { t.Fatal("invalid signature", err) }
	}
	if got := get("HEAD", "192.168.42.20:4000").Code; got != 200 { t.Fatal("HEAD", got) }
	if got := get("GET", "192.168.43.20:4000").Code; got != 403 { t.Fatal("blocked peer", got) }
	if got := get("PUT", "192.168.42.20:4000").Code; got != 403 { t.Fatal("write", got) }
	writeCRL(3, now.Add(-time.Hour), now.Add(-time.Minute))
	if got := get("GET", "192.168.42.20:4000").Code; got != 503 { t.Fatal("expired CRL", got) }
	if err := os.WriteFile(path, []byte("not a CRL"), 0600); err != nil { t.Fatal(err) }
	if got := get("GET", "192.168.42.20:4000").Code; got != 503 { t.Fatal("invalid CRL", got) }
}
