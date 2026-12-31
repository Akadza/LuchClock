package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Akadza/LuchClock/server/internal/adminauth"
	"github.com/Akadza/LuchClock/server/internal/deviceauth"
	"github.com/Akadza/LuchClock/server/internal/deviceproto"
	"github.com/Akadza/LuchClock/server/internal/devices"
)

func TestSettingsBody(t *testing.T) {
	for _, raw := range []string{
		`{"op":"save","op":"apply"}`,
		`{"op":"save","OP":"apply"}`,
		`{"snapshot_id":"a","ſnapshot_id":"b"}`,
		`{"values":{"x":1,"\u0078":2}}`,
		`{"values":{"x":null}}`,
		`{"values":{"x":4294967296}}`,
		`{"values":{"x":-1}}`,
		`{"values":{"x":1.5}}`,
		`{"values":{"x":0},"motor":true}`,
		`{"values":{"x":0}} {}`,
		`null`,
	} {
		req := httptest.NewRequest("PUT", "/", strings.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		if readSettingsBody(w, req, &devices.SettingsWrite{}) || w.Code != 400 {
			t.Fatalf("accepted %q", raw)
		}
	}
}

// Real middleware, two listeners and a real registry, without ESP hardware.
func TestControllerSettingsRoundTrip(t *testing.T) {
	root := t.TempDir()
	const addr = "192.168.3.86"
	const origin = "http://" + addr
	const controller = addr + ":8443"
	const path = "/api/v1/devices/clock-1/settings"
	dir := filepath.Join(root, "devices")
	if err := deviceauth.Initialize(dir, controller); err != nil {
		t.Fatal(err)
	}
	creds, err := deviceauth.Load(filepath.Join(dir, "runtime", "devices.json"))
	if err != nil {
		t.Fatal(err)
	}
	enroll, err := deviceauth.LoadEnrollment(filepath.Join(dir, "enrollment", "clock-1.json"), "clock-1")
	if err != nil {
		t.Fatal(err)
	}
	adminFile := filepath.Join(root, "admins.json")
	const password = "test-settings-password"
	if err := adminauth.SetPassword(adminFile, "operator", password); err != nil {
		t.Fatal(err)
	}
	admins, err := adminauth.Load(adminFile)
	if err != nil {
		t.Fatal(err)
	}
	manager := adminauth.New(admins)
	cookie, err := manager.Login("192.168.3.50", "operator", password)
	if err != nil {
		t.Fatal(err)
	}
	reg := devices.NewRegistry()
	defer reg.Journals().Close()
	lan, err := ParseLANAccess(addr+":80", "192.168.3.0/24")
	if err != nil {
		t.Fatal(err)
	}
	tlsLAN, err := ParseLANAccess(controller, "192.168.3.0/24")
	if err != nil {
		t.Fatal(err)
	}
	web, esp := lan.AdminHandler(reg, manager), tlsLAN.ControllerHandler(reg, creds)
	browser := func(method, body, session, from string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		req.RemoteAddr = "192.168.3.50:50000"
		req.Header.Set("Origin", from)
		req.Header.Set("X-LuchClock", "dashboard")
		req.Header.Set("Content-Type", "application/json")
		if session != "" {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
		}
		w := httptest.NewRecorder()
		web.ServeHTTP(w, req)
		return w
	}
	post := func(route, body, key string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("POST", "https://"+controller+"/api/v1/controllers/clock-1/"+route, strings.NewReader(body))
		req.RemoteAddr = "192.168.3.51:51000"
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		esp.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d %s", route, w.Code, want, w.Body)
		}
		return w
	}
	if browser("GET", "", "", origin).Code != 401 || browser("PUT", "{}", "", origin).Code != 401 ||
		browser("PUT", "{}", cookie, "http://elsewhere").Code != 403 ||
		browser("GET", "", cookie, origin).Code != 503 {
		t.Fatal("administrator, origin or online checks failed")
	}
	post("settings/poll", "{}", "", 401)
	post("settings/result", "{}", "", 401)
	hello := post("hello", `{"protocol_version":1,"boot_id":"0123456789abcdef0123456789abcdef","firmware_version":"test/1"}`, enroll.Token, 200)
	var h deviceproto.HelloReply
	if err := json.Unmarshal(hello.Body.Bytes(), &h); err != nil {
		t.Fatal(err)
	}
	seq := 0
	exchange := func() string {
		seq++
		body := fmt.Sprintf(`{"protocol_version":1,"session_id":"%s","sequence":%d,"uptime_ms":10,"telemetry":{"raw_angle":10,"motor_active":false,"sensor_ok":true}}`, h.SessionID, seq)
		return post("exchange", body, enroll.Token, 200).Header().Get("X-LuchClock-Settings")
	}
	if exchange() != "" {
		t.Fatal("unsolicited settings flag")
	}
	poll := fmt.Sprintf(`{"session_id":"%s"}`, h.SessionID)
	post("settings/poll", `{"session_id":"old"}`, enroll.Token, 409)
	if got := strings.TrimSpace(post("settings/poll", poll, enroll.Token, 200).Body.String()); got != "{}" {
		t.Fatalf("unsolicited settings: %q", got)
	}
	begin := func(method, body, op string) (devices.SettingsJob, <-chan *httptest.ResponseRecorder) {
		t.Helper()
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- browser(method, body, cookie, origin) }()
		until := time.Now().Add(2 * time.Second)
		for !reg.SettingsPending("clock-1", h.SessionID) {
			select {
			case w := <-done:
				t.Fatalf("unexpected immediate reply %d %s", w.Code, w.Body)
			default:
			}
			if time.Now().After(until) {
				t.Fatal("no pending request")
			}
			time.Sleep(time.Millisecond)
		}
		if exchange() != "1" || browser("GET", "", cookie, origin).Code != 409 {
			t.Fatal("pending request unavailable or overwritten")
		}
		var job devices.SettingsJob
		for i := 0; i < 2; i++ {
			w := post("settings/poll", poll, enroll.Token, 200)
			var next devices.SettingsJob
			if w.Body.Len() >= 1024 || json.Unmarshal(w.Body.Bytes(), &next) != nil ||
				!deviceproto.ValidID(next.ID) || next.Op != op || next.TTLMS < 1 || next.TTLMS > 8000 || next.Values == nil ||
				i > 0 && (job.ID != next.ID || next.TTLMS > job.TTLMS) {
				t.Fatalf("job mismatch: %s", w.Body)
			}
			job = next
		}
		return job, done
	}
	ack := func(job devices.SettingsJob, rev, value int, want int) string {
		t.Helper()
		raw := fmt.Sprintf(`{"session_id":"%s","id":"%s","status":"ok","revision":%d,"saved":true,"editable":true,"fields":{"groupEnabled":[%d,0,1],"newKey":[7,2,9]}}`, h.SessionID, job.ID, rev, value)
		w := post("settings/result", raw, enroll.Token, want)
		if want == 200 && !strings.Contains(w.Body.String(), job.ID) {
			t.Fatal("wrong ack")
		}
		return raw
	}
	// The as5600 CI profile compiles the very same settings codec and
	// controller as the device. Exercise both HTTP handlers against that binary.
	if binary := os.Getenv("LUCHCLOCK_TEST_SETTINGS_WIRE"); binary != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, h.SessionID)
		input, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		output, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			input.Close()
			if err := cmd.Wait(); err != nil {
				t.Error(err)
			}
		}()
		scanner := bufio.NewScanner(output)
		round := func(method, payload, op string) devices.SettingsResult {
			t.Helper()
			job, done := begin(method, payload, op)
			var result devices.SettingsResult
			var first string
			for i := 0; i < 2; i++ {
				wire := post("settings/poll", poll, enroll.Token, 200)
				if _, err := input.Write(wire.Body.Bytes()); err != nil || !scanner.Scan() {
					t.Fatal("no reply from S3 codec", err, scanner.Err())
				}
				raw := scanner.Text()
				if len(raw) >= 1536 || json.Unmarshal([]byte(raw), &result) != nil ||
					result.ID != job.ID || result.Status != "ok" || len(result.Fields) != 16 ||
					i > 0 && raw != first {
					t.Fatalf("invalid S3 response %s", raw)
				}
				first = raw
			}
			post("settings/result", first, enroll.Token, 200)
			if reply := <-done; reply.Code != 200 {
				t.Fatal(reply.Body.String())
			}
			return result
		}
		got := round("GET", "", "read")
		for index, op := range []string{"apply", "save"} {
			values := make(map[string]uint32)
			for k, field := range got.Fields {
				values[k] = field[0]
			}
			values["correctionPolicy"] = 2
			raw, err := json.Marshal(devices.SettingsWrite{Op: op, SnapshotID: got.ID, Revision: got.Revision, Values: values})
			if err != nil {
				t.Fatal(err)
			}
			got = round("PUT", string(raw), op)
			if *got.Revision != uint32(index+2) || *got.Saved != (op == "save") || got.Fields["correctionPolicy"][0] != 2 {
				t.Fatal("S3 lost the confirmed policy")
			}
		}
	}
	read, done := begin("GET", "", "read")
	ack(read, 8, 2, 400)
	ack(read, 8, 0, 200)
	ack(read, 8, 0, 200)
	ack(read, 8, 1, 409)
	reply := <-done
	var doc SettingsDocument
	if reply.Code != 200 || json.Unmarshal(reply.Body.Bytes(), &doc) != nil || doc.SnapshotID != read.ID ||
		doc.DeviceID != "clock-1" || len(doc.Groups) != 2 || doc.Groups[1].Fields[0].Key != "newKey" || exchange() != "" {
		t.Fatalf("bad browser document %s", reply.Body)
	}
	write := fmt.Sprintf(`{"snapshot_id":"%s","revision":8,"op":"save","values":{"groupEnabled":1,"newKey":7}}`, read.ID)
	for _, bad := range []string{
		strings.Replace(write, "newKey", "motor", 1),
		strings.Replace(write, ":7", ":10", 1),
		strings.Replace(write, "save", "start", 1),
	} {
		if got := browser("PUT", bad, cookie, origin); got.Code != 400 {
			t.Fatalf("invalid write returned %d %s", got.Code, got.Body)
		}
	}
	save, done := begin("PUT", write, "save")
	if save.Values["groupEnabled"] != 1 || save.Revision != 8 {
		t.Fatal("write values lost")
	}
	ack(save, 8, 1, 400)
	ack(save, 9, 0, 400)
	ack(save, 9, 1, 200)
	reply = <-done
	if reply.Code != 200 || json.Unmarshal(reply.Body.Bytes(), &doc) != nil || doc.SnapshotID != save.ID ||
		doc.Revision != 9 || !doc.Saved || browser("PUT", write, cookie, origin).Code != 409 {
		t.Fatal("save confirmation or stale snapshot check failed")
	}
}
