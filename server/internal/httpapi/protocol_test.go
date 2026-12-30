package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Akadza/LuchClock/server/internal/deviceproto"
	"github.com/Akadza/LuchClock/server/internal/devices"
)

func TestVersionedExchange(t *testing.T) {
	reg:=devices.NewRegistry()
	defer reg.Journals().Close()
	h:=ReadOnlyLocalHandler(reg)
	post:=func(path string, value any, want int) *httptest.ResponseRecorder{
		t.Helper()
		data,err:=json.Marshal(value);if err!=nil{t.Fatal(err)}
		req:=httptest.NewRequest(http.MethodPost,"http://127.0.0.1:8080/api/v1/simulator/"+path,bytes.NewReader(data))
		req.RemoteAddr="127.0.0.1:34567"
		req.Header.Set("Content-Type","application/json")
		rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
		if rec.Code!=want{t.Fatalf("%s: %d want %d: %s",path,rec.Code,want,rec.Body.String())}
		return rec
	}
	boot:="0123456789abcdef0123456789abcdef"
	hello:=deviceproto.Hello{Version:1,BootID:boot,Firmware:"simulator/1"}
	post("clock-5/hello",hello,404)
	var answer deviceproto.HelloReply
	if err:=json.Unmarshal(post("clock-1/hello",hello,200).Body.Bytes(),&answer);err!=nil{t.Fatal(err)}
	if again:=post("clock-1/hello",hello,200);!strings.Contains(again.Body.String(),answer.SessionID){t.Fatal("hello not idempotent")}
	ok,motor,angle,uptime:=true,false,4095,uint64(10)
	x:=deviceproto.Exchange{Version:1,SessionID:answer.SessionID,Sequence:1,UptimeMS:&uptime,Telemetry:&deviceproto.Sample{RawAngle:&angle,SensorOK:&ok,MotorActive:&motor},
		Events:[]deviceproto.Event{{Sequence:1,Code:"arbitrary.event",Level:"error",Message:"test"}}}
	post("clock-2/exchange",x,409)
	var reply deviceproto.Reply
	if err:=json.Unmarshal(post("clock-1/exchange",x,200).Body.Bytes(),&reply);err!=nil{t.Fatal(err)}
	if reply.EventAck!=1 || reply.AckSequence!=1 || len(reply.Commands)!=1 || reply.Commands[0].Kind!="ping"{t.Fatalf("reply: %+v",reply)}
	if reg.Journals().Revision(devices.ServerJournal)!=1{t.Fatal("error not promoted")}
	post("clock-1/exchange",x,409)
	x.Sequence++
	x.Result=&deviceproto.Result{CommandID:reply.Commands[0].ID,Status:"ok"}
	if err:=json.Unmarshal(post("clock-1/exchange",x,200).Body.Bytes(),&reply);err!=nil{t.Fatal(err)}
	if reply.ResultAck!=x.Result.CommandID || len(reply.Commands)!=0 || reg.Journals().Revision("clock-1")!=2{t.Fatalf("ACK or duplicate: %+v",reply)}
	x.Events=nil;x.Result=nil
	for i:=0;i<20;i++{x.Sequence++;post("clock-1/exchange",x,200)}
	if reg.Journals().Revision("clock-1")!=2{t.Fatal("telemetry polluted journal")}
	x.Sequence++;ok=false;post("clock-1/exchange",x,400)
	x.Telemetry.RawAngle=nil;post("clock-1/exchange",x,200)
	if d:=reg.Snapshot()[0];!d.Online || !d.SensorFault || d.Telemetry!=nil{t.Fatalf("fault: %+v",d)}
	hello.BootID="abcdef0123456789abcdef0123456789"
	post("clock-1/hello",hello,200)
	x.Sequence++;post("clock-1/exchange",x,409)
}

func TestProtocolIngressRestrictions(t *testing.T){
	reg:=devices.NewRegistry();defer reg.Journals().Close()
	h:=ReadOnlyLocalHandler(reg)
	for _,tc:=range []struct{host,peer,origin,media,body string;status int}{
		{"127.0.0.1:8080","192.168.3.8:34567","","application/json","{}",403},
		{"evil.example","127.0.0.1:34567","","application/json","{}",403},
		{"127.0.0.1:8080","127.0.0.1:34567","http://evil.example","application/json","{}",403},
		{"127.0.0.1:8080","127.0.0.1:34567","","text/plain","{}",415},
		{"127.0.0.1:8080","127.0.0.1:34567","","application/json",strings.Repeat(" ",deviceproto.MaxBody+1),413},
		{"127.0.0.1:8080","127.0.0.1:34567","","application/json",`{} {}`,400},
		{"127.0.0.1:8080","127.0.0.1:34567","","application/json",`{"unknown":1}`,400},
	}{
		req:=httptest.NewRequest("POST","http://"+tc.host+"/api/v1/simulator/clock-1/hello",strings.NewReader(tc.body))
		req.RemoteAddr=tc.peer;req.Header.Set("Origin",tc.origin);req.Header.Set("Content-Type",tc.media)
		rec:=httptest.NewRecorder();h.ServeHTTP(rec,req)
		if rec.Code!=tc.status{t.Errorf("%+v: %d",tc,rec.Code)}
	}
	lan:=handlerForRegistry(reg,false,func(*http.Request)bool{return true},"admin")
	req:=httptest.NewRequest("POST","/api/v1/simulator/clock-1/hello",strings.NewReader("{}"))
	rec:=httptest.NewRecorder();lan.ServeHTTP(rec,req)
	if rec.Code==200{t.Fatal("LAN accepted local simulator")}
}
