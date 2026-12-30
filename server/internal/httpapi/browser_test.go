package httpapi

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// Chrome owns its profile in multiple subprocesses. Killing only the browser
// process can leave children briefly writing into the temporary directory.
// Terminate it gracefully, with a bounded fallback, and wait for cleanup.
func browserCommand(t *testing.T, ctx context.Context, chrome string, args ...string) *exec.Cmd {
	t.Helper()
	profile, err := os.MkdirTemp("", "luchclock-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		deadline := time.Now().Add(5 * time.Second)
		for {
			err := os.RemoveAll(profile)
			if err == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Errorf("remove Chrome profile: %v", err)
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
	args = append([]string{"--headless", "--disable-gpu", "--no-first-run",
		"--user-data-dir=" + profile, "--window-size=1280,720"}, args...)
	cmd := exec.CommandContext(ctx, chrome, args...)
	cmd.Cancel = func() error {
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = 5 * time.Second
	return cmd
}
