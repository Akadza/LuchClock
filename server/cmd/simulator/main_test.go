package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Akadza/LuchClock/server/internal/devices"
	"github.com/Akadza/LuchClock/server/internal/httpapi"
)

func TestFourControllersReuseIndependentTCPConnections(t *testing.T) {
	reg:=devices.NewRegistry()
	defer reg.Journals().Close()
	api:=httpapi.HandlerForRegistry(reg)
	var mu sync.Mutex
	peers:=map[string]map[string]int{}
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if strings.HasSuffix(r.URL.Path,"/exchange"){
			id:=strings.Split(r.URL.Path,"/")[4]
			mu.Lock()
			if peers[id]==nil { peers[id]=map[string]int{} }
			peers[id][r.RemoteAddr]++
			mu.Unlock()
		}
		api.ServeHTTP(w,r)
	}))
	defer srv.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),1300*time.Millisecond)
	defer cancel()
	if err:=run(ctx,srv.URL,200*time.Millisecond,func(s string){t.Error(s)});err!=nil{t.Fatal(err)}
	mu.Lock();defer mu.Unlock()
	if len(peers)!=4 { t.Fatalf("devices: %v",peers) }
	unique:=map[string]bool{}
	for id, addresses:=range peers{
		if len(addresses)!=1 { t.Fatalf("%s opened %v",id,addresses) }
		for addr,n:=range addresses {
			if n<3 || unique[addr]{t.Fatalf("connection %s count=%d or shared",addr,n)}
			unique[addr]=true
		}
	}
	reg.Tick()
	for i,d:=range reg.Snapshot(){
		if !d.Online || d.Telemetry==nil || d.Telemetry.Source!="simulator" ||
			d.Telemetry.RawAngle/1024!=uint16(i) || d.Telemetry.Sequence<3 { t.Fatalf("sample: %+v",d) }
		p,err:=reg.Journals().Read(d.ID)
		if err!=nil || len(p.Events)!=2 {t.Fatalf("journal %s: %+v %v",d.ID,p,err)}
	}
}

func TestSessionRecoveryAndLostReply(t *testing.T) {
	reg:=devices.NewRegistry()
	defer reg.Journals().Close()
	var api=httpapi.HandlerForRegistry(reg)
	var mu sync.Mutex
	drop:=true
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		mu.Lock()
		defer mu.Unlock()
		if drop && strings.HasSuffix(r.URL.Path,"/exchange") {
			drop=false
			rec:=httptest.NewRecorder()
			api.ServeHTTP(rec,r)
			if rec.Code!=200 { t.Errorf("first exchange: %s", rec.Body.String()) }
			http.Error(w,"lost reply",503);return
		}
		api.ServeHTTP(w,r)
	}))
	defer srv.Close()
	c,err:=newController(0);if err!=nil{t.Fatal(err)}
	client:=newClient();defer client.CloseIdleConnections()
	ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
	if err:=c.cycle(ctx,client,srv.URL);err==nil{t.Fatal("lost reply expected")}
	if err:=c.cycle(ctx,client,srv.URL);err!=nil{t.Fatal(err)}
	if c.eventAck!=1 || c.result==nil {t.Fatalf("no durable ACK or command: %+v",c)}
	if err:=c.cycle(ctx,client,srv.URL);err!=nil{t.Fatal(err)}
	if c.result!=nil{t.Fatal("command result not acknowledged")}
	mu.Lock()
	api=httpapi.HandlerForRegistry(devices.NewRegistryWithStore(reg.Journals()))
	mu.Unlock()
	if err:=c.cycle(ctx,client,srv.URL);err==nil || c.sessionID!="" {t.Fatalf("expected new session: %v",err)}
	if err:=c.cycle(ctx,client,srv.URL);err!=nil{t.Fatal(err)}
	p,err:=reg.Journals().Read(c.id)
	if err!=nil {t.Fatal(err)}
	n:=0
	for _,event:=range p.Events{if event.Code=="sim.boot"{n++}}
	if n!=1 {t.Fatalf("boot events: %d",n)}
}

func TestStalledControllerDoesNotBlockOthers(t *testing.T){
	reg:=devices.NewRegistry();defer reg.Journals().Close()
	api:=httpapi.HandlerForRegistry(reg)
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if strings.Contains(r.URL.Path,"/clock-1/"){_,_=io.Copy(io.Discard,r.Body);select{case <-r.Context().Done():case <-time.After(2*time.Second):};return}
		api.ServeHTTP(w,r)
	}))
	defer srv.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),850*time.Millisecond);defer cancel()
	if err:=run(ctx,srv.URL,200*time.Millisecond,func(string){});err!=nil{t.Fatal(err)}
	for i,d:=range reg.Snapshot(){
		if i==0 {if d.Online{t.Fatal("stalled device online")};continue}
		if !d.Online || d.Telemetry.Sequence<3 {t.Fatalf("device blocked: %+v",d)}
	}
}
