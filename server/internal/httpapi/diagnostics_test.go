package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/Akadza/LuchClock/server/internal/deviceproto"
	"github.com/Akadza/LuchClock/server/internal/devices"
)

func TestDiagnosticIngressSnapshotAndNewBoot(t *testing.T) {
	reg := devices.NewRegistry()
	defer reg.Journals().Close()
	h := ReadOnlyLocalHandler(reg)
	post := func(route string, body any, status int) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {t.Fatal(err)}
		req := httptest.NewRequest("POST","http://127.0.0.1:8080/api/v1/simulator/clock-1/"+route,bytes.NewReader(data))
		req.RemoteAddr="127.0.0.1:40000";req.Header.Set("Content-Type","application/json")
		rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
		if rec.Code!=status{t.Fatalf("%s status=%d want=%d %s",route,rec.Code,status,rec.Body.String())}
		return rec
	}
	hello:=deviceproto.Hello{Version:1,BootID:"0123456789abcdef0123456789abcdef",Firmware:"test"}
	var reply deviceproto.HelloReply
	if err:=json.Unmarshal(post("hello",hello,200).Body.Bytes(),&reply);err!=nil{t.Fatal(err)}
	ok,motor,raw,uptime:=true,false,100,uint64(123)
	position,reference,difference:=0,3,-3
	sample:=deviceproto.Sample{RawAngle:&raw,SensorOK:&ok,MotorActive:&motor,
		Diagnostics:&deviceproto.Diagnostics{PositionSeconds:&position,TargetSeconds:&reference,ErrorSeconds:&difference,
			Magnet:"ok",ActiveFaults:[]deviceproto.Fault{}}}
	x:=deviceproto.Exchange{Version:1,SessionID:reply.SessionID,Sequence:1,UptimeMS:&uptime,Telemetry:&sample}
	post("exchange",x,200)
	read:=func() devices.Device {
		t.Helper()
		rec:=httptest.NewRecorder();h.ServeHTTP(rec,httptest.NewRequest("GET","/api/v1/devices",nil))
		var snapshot deviceSnapshot
		if err:=json.Unmarshal(rec.Body.Bytes(),&snapshot);err!=nil{t.Fatal(err)}
		return snapshot.Devices[0]
	}
	d:=read()
	if !d.Online || d.Diagnostics==nil || d.Diagnostics.Detail==nil || *d.Diagnostics.Detail.PositionSeconds!=0 ||
		d.Diagnostics.Detail.ActiveFaults==nil || d.Diagnostics.MotorActive || d.Diagnostics.UptimeMS!=123 {
		t.Fatalf("diagnostic valid zero lost: %+v",d)
	}
	snapshot:=reg.Snapshot()
	*snapshot[0].Diagnostics.Detail.PositionSeconds=42
	if *reg.Snapshot()[0].Diagnostics.Detail.PositionSeconds!=0{t.Fatal("snapshot aliased registry")}
	x.Sequence++;position=43200;post("exchange",x,400)
	if read().Diagnostics.Sequence!=1{t.Fatal("invalid diagnostics mutated sample")}
	// Invalid encoder does not hide the rest of the controller's data.
	ok=false; sample.RawAngle=nil;sample.Diagnostics.PositionSeconds=nil;sample.Diagnostics.ErrorSeconds=nil
	sample.Diagnostics.Magnet="missing"
	sample.Diagnostics.ActiveFaults=[]deviceproto.Fault{{Code:"magnet_missing",Level:"error",Message:"test"}}
	post("exchange",x,200)
	d=read()
	if !d.Online || !d.SensorFault || d.Telemetry!=nil || d.Diagnostics==nil ||
		d.Diagnostics.SensorOK || len(d.Diagnostics.Detail.ActiveFaults)!=1 || d.Diagnostics.ReceivedAt.IsZero(){
		t.Fatalf("fault snapshot mismatch %+v",d)
	}
	// Missing optional details replaces the old diagnostic snapshot instead of
	// silently retaining a fault or a measurement from a prior packet.
	ok=true;sample.RawAngle=&raw;sample.Diagnostics=nil;x.Sequence++
	post("exchange",x,200)
	if d=read();d.Diagnostics==nil || d.Diagnostics.Detail!=nil || d.SensorFault {t.Fatalf("old diagnostic retained %+v",d)}
	hello.BootID="abcdef0123456789abcdef0123456789"
	post("hello",hello,200)
	if d=read();d.Online || d.Telemetry!=nil || d.Diagnostics!=nil {t.Fatalf("new boot kept old observation %+v",d)}
}
