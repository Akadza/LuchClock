package main

import (
	"os/exec"
	"testing"
)

// Use real OpenSSL to exercise migration of the prior deployed CA, not a mock.
func TestLocalPKIMigration(t *testing.T) {
	for _, name := range []string{"bash", "openssl", "flock"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " unavailable")
		}
	}
	cmd := exec.Command("bash", "../../tests/local_tls_test.sh")
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("local PKI: %v\n%s", err, data)
	}
}
