package main

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Akadza/LuchClock/server/internal/devices"
	"github.com/Akadza/LuchClock/server/internal/httpapi"
)

func TestFaultScenario(t *testing.T) {
	for _, tc := range []struct {
		index int
		elapsed int
		fault string
		offline bool
	}{
		{0,10,"",false},{1,4,"",false},{1,10,"magnet_missing",false},
		{1,20,"i2c_fault",false},{1,25,"",false},{2,10,"",true},{2,22,"",false},
		{3,10,"motor_stalled",false},{3,30,"time_unsynced",false},{3,40,"",false},
	} {
		s := simulatedState(time.Duration(tc.elapsed)*time.Second,tc.index*1024,scenarioFaults)
		if s.fault!=tc.fault || s.offline!=tc.offline {t.Fatalf("%+v => %+v",tc,s)}
		d := simulatedDiagnostics(s)
		if err:=d.Validate(s.sensorOK);err!=nil {t.Fatalf("%+v: %v",tc,err)}
		if (len(d.ActiveFaults)>0)!=(tc.fault!="") {t.Fatalf("fault snapshot %+v",d)}
	}
	a:=simulatedState(10*time.Second,3072,scenarioFaults)
	b:=simulatedState(20*time.Second,3072,scenarioFaults)
	if a.rawAngle!=b.rawAngle || a.targetAngle==b.targetAngle || !b.motorActive {
		t.Fatal("stall scenario does not distinguish motor and observed movement")
	}
	c,err:=newController(1);if err!=nil{t.Fatal(err)}
	c.observeFault("magnet_missing")
	c.observeFault("magnet_missing")
	c.observeFault("i2c_fault")
	c.observeFault("")
	if len(c.events)!=5 || c.events[4].Sequence!=5 || c.events[4].Level!="info" {
		t.Fatalf("unexpected transitions %+v",c.events)
	}
}

func TestDiagnosticFaultExchangeAndRecovery(t *testing.T) {
	reg:=devices.NewRegistryWithEventLimit(2)
	defer reg.Journals().Close()
	srv:=httptest.NewServer(httpapi.HandlerForRegistry(reg))
	defer srv.Close()
	c,err:=newController(1);if err!=nil{t.Fatal(err)}
	client:=newClient();defer client.CloseIdleConnections()
	ctx,cancel:=context.WithTimeout(context.Background(),3*time.Second);defer cancel()
	send:=func(elapsed time.Duration) {
		t.Helper()
		state:=simulatedState(elapsed,c.offset,scenarioFaults)
		c.observeFault(state.fault)
		if err:=c.exchange(ctx,client,srv.URL,c.start.Add(elapsed),state,simulatedDiagnostics(state));err!=nil{t.Fatal(err)}
	}
	send(time.Second)
	send(10*time.Second)
	if d:=reg.Snapshot()[1];!d.Online || !d.SensorFault || d.Telemetry!=nil ||
		d.Diagnostics==nil || d.Diagnostics.Detail.Magnet!="missing" ||
		d.Diagnostics.Detail.PositionSeconds!=nil || len(d.Diagnostics.Detail.ActiveFaults)!=1 {
		t.Fatalf("fault status %+v",d)
	}
	first:=reg.Journals().Revision(c.id)
	for i:=0;i<5;i++{send(time.Duration(11+i/2)*time.Second)}
	if rev:=reg.Journals().Revision(c.id);rev!=first{t.Fatal("repeated snapshot inserted events")}
	send(20*time.Second)
	send(26*time.Second)
	d:=reg.Snapshot()[1]
	if !d.Online || d.SensorFault || d.Telemetry==nil || d.Diagnostics.Detail.Magnet!="ok" ||
		len(d.Diagnostics.Detail.ActiveFaults)!=0 || d.Diagnostics.Detail.ActiveFaults==nil {
		t.Fatalf("recovered %+v",d)
	}
	overview,err:=reg.Journals().Read(devices.ServerJournal)
	if err!=nil || len(overview.Events)!=2 {t.Fatalf("promoted faults %+v %v",overview,err)}
}

func TestSimulatedOutageSkipsExchangesThenResumes(t *testing.T) {
	reg:=devices.NewRegistry()
	defer reg.Journals().Close()
	srv:=httptest.NewServer(httpapi.HandlerForRegistry(reg))
	defer srv.Close()
	c,err:=newController(2);if err!=nil{t.Fatal(err)}
	c.start=time.Now().Add(-21600*time.Millisecond)
	ctx,cancel:=context.WithTimeout(context.Background(),1500*time.Millisecond);defer cancel()
	c.run(ctx,srv.URL,scheduleOptions{mode:modeAdaptive,scenario:scenarioFaults,interval:200*time.Millisecond},func(string){})
	if c.skipped<1 || c.acknowledged<2 || c.failures!=0 || !reg.Snapshot()[2].Online {
		t.Fatalf("recovery skipped=%d ack=%d failures=%d",c.skipped,c.acknowledged,c.failures)
	}
}
