package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Akadza/LuchClock/server/internal/devices"
	"github.com/Akadza/LuchClock/server/internal/journal"
)

// Exercise a real local browser, including CSP, Origin, native form validation,
// the two-step reduction and a read through a fresh SQLite connection.
func TestBrowserSavesAllJournalLimits(t *testing.T) {
	var chrome string
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser"} {
		if err := exec.Command(name, "--version").Run(); err == nil {
			chrome = name
			break
		}
	}
	if chrome == "" {
		t.Skip("Chrome unavailable")
	}
	path := filepath.Join(t.TempDir(), "browser.sqlite3")
	store, err := journal.Open(path, devices.Defaults(100))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h := HandlerForRegistry(devices.NewRegistryWithStore(store))
	result := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			page := httptest.NewRecorder()
			h.ServeHTTP(page, r)
			html := bytes.Replace(page.Body.Bytes(), []byte("</head>"),
				[]byte(`<script defer src="/smoke.js"></script></head>`), 1)
			staticAsset("text/html; charset=utf-8", html)(w, r)
		case "/smoke-result":
			w.WriteHeader(http.StatusNoContent)
			select {
			case result <- r.URL.Query().Get("status"):
			default:
			}
		case "/smoke.js":
			staticAsset("application/javascript", []byte(limitsSmoke))(w, r)
		default:
			h.ServeHTTP(w, r)
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	// An open SSE stream prevents Chrome virtual time from advancing. Report
	// completion explicitly from the page, using real time and the real stream.
	cmd := exec.CommandContext(ctx, chrome, "--headless", "--disable-gpu", "--no-first-run",
		"--user-data-dir="+t.TempDir(), "--window-size=1280,720", srv.URL)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exit := make(chan error, 1)
	go func() { exit <- cmd.Wait() }()
	select {
	case status := <-result:
		cancel()
		<-exit
		if status != "saved" {
			t.Fatalf("browser limit update failed: %s", status)
		}
	case err := <-exit:
		t.Fatalf("Chrome exited before reporting: %v (context: %v)", err, ctx.Err())
	}
	srv.CloseClientConnections()
	srv.Close()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := journal.Open(path, devices.Defaults(100))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	for i, id := range []string{"server", "clock-1", "clock-2", "clock-3", "clock-4"} {
		if got := reopened.Config().Limits[id]; got != 40+i {
			t.Errorf("%s after browser save and restart: %d", id, got)
		}
	}
}

const limitsSmoke = `
(async function () {
  const get = id => document.getElementById(id);
  const wait = async check => {
    for (let i=0; i<150; i++) {
      if (check()) return;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    throw new Error(get('limits-feedback').textContent || 'timeout');
  };
  document.body.dataset.smoke = 'loading';
  get('limits-open').click();
  await wait(() => !get('limits-fields').disabled);
  const inputs = Array.from(get('limits-fields').querySelectorAll('input'));
  if (inputs.length !== 5) throw new Error('missing limit inputs');
  inputs.forEach((input,i) => {
    input.value = 40+i;
    input.dispatchEvent(new Event('input',{bubbles:true}));
  });
  document.body.dataset.smoke = 'confirming';
  get('limits-save').click();
  if (!get('limits-feedback').textContent.includes('удалены')) throw new Error('confirmation missing');
  get('limits-save').click();
  await wait(() => !get('limits-dialog').open);
  await wait(() => get('event-status').textContent === '1 / 40');
  if (document.documentElement.scrollHeight > innerHeight) throw new Error('page overflow');
  document.body.dataset.smoke = 'saved';
})().catch(err => {document.body.dataset.smoke = err.message;})
    .finally(() => fetch('/smoke-result?status=' + encodeURIComponent(document.body.dataset.smoke)));
`
