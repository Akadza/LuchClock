package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Akadza/LuchClock/server/internal/devices"
	"github.com/Akadza/LuchClock/server/internal/ntp"
)

func TestDeviceSnapshotContainsServerTime(t *testing.T) {
	before := time.Now()
	res := httptest.NewRecorder()
	NewHandler().ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/api/v1/devices", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", res.Code)
	}
	var got struct {
		ServerTime time.Time `json:"server_time"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ServerTime.Before(before) || got.ServerTime.After(time.Now()) {
		t.Fatalf("server_time = %v, want current server time", got.ServerTime)
	}
}

func TestServerNTPInSnapshotAndJournal(t *testing.T) {
	registry := devices.NewRegistry()
	defer registry.Journals().Close()
	now := time.Now()
	var initial deviceSnapshot
	res:=httptest.NewRecorder()
	HandlerForRegistry(registry).ServeHTTP(res,httptest.NewRequest(http.MethodGet,"/api/v1/devices",nil))
	if err:=json.Unmarshal(res.Body.Bytes(),&initial);err!=nil || initial.ServerNTP.State!=ntp.Unknown {
		t.Fatalf("initial NTP: %+v, %v",initial.ServerNTP,err)
	}
	registry.SetServerNTP(ntp.Status{State:ntp.Holdover,CheckedAt:&now},now)
	registry.RecordNTPTransition(ntp.Holdover)
	registry.Tick()
	res=httptest.NewRecorder()
	HandlerForRegistry(registry).ServeHTTP(res,httptest.NewRequest(http.MethodGet,"/api/v1/devices",nil))
	var after deviceSnapshot
	if err:=json.Unmarshal(res.Body.Bytes(),&after);err!=nil || after.ServerNTP.State!=ntp.Holdover || after.ServerRevision==0 {
		t.Fatalf("after: %+v, %v",after,err)
	}
	page,err:=registry.Journals().Read(devices.ServerJournal)
	if err!=nil || len(page.Events)!=1 || page.Events[0].Code!="ntp_holdover" || page.Events[0].Level!="warning" {
		t.Fatalf("journal: %+v %v",page,err)
	}
	if len(after.Devices)!=4 || after.Devices[0].Online { t.Fatal("NTP changed device telemetry") }
}
