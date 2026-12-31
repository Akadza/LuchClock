package ntp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

const sample = `{"type":"a{sv}","data":[{
 "ServerName":{"type":"s","data":"ntp.internal"},
 "ServerAddress":{"type":"(iay)","data":[2,[192,168,3,2]]},
 "PollIntervalUSec":{"type":"t","data":32000000},
 "NTPMessage":{"type":"(uuuuittayttttbtt)","data":[0,4,4,2,-20,0,0,[1,2,3,4],1000000,1003500,1004500,1006000,false,1,0]}
}]}`

func TestCollect(t *testing.T) {
	now := time.Date(2026,12,31,9,0,0,0,time.UTC)
	for _,tc := range []struct {
		name, flags, props string
		markerAge time.Duration
		markerMissing bool
		want State
	}{
		{"fresh", "NTP=yes\nNTPSynchronized=yes\n",sample,30*time.Second,false,Synced},
		{"old marker despite kernel flag","NTP=yes\nNTPSynchronized=yes\n",sample,121*time.Second,false,Holdover},
		{"adaptive polling","NTP=yes\nNTPSynchronized=yes\n",strings.Replace(sample,"32000000","512000000",1),500*time.Second,false,Synced},
		{"kernel unsynced","NTP=yes\nNTPSynchronized=no\n",sample,0,false,Unsynced},
		{"disabled","NTP=no\nNTPSynchronized=yes\n",sample,0,false,Disabled},
		{"no timedated","",sample,0,false,Unknown},
		{"no timesyncd","NTP=yes\nNTPSynchronized=yes\n","",0,false,Unknown},
		{"bad json","NTP=yes\nNTPSynchronized=yes\n","{}",0,false,Unknown},
		{"missing marker","NTP=yes\nNTPSynchronized=yes\n",sample,0,true,Unknown},
		{"future marker","NTP=yes\nNTPSynchronized=yes\n",sample,-time.Second,false,Unknown},
		{"null poll","NTP=yes\nNTPSynchronized=yes\n",strings.Replace(sample,"32000000","null",1),0,false,Unknown},
	} {
		t.Run(tc.name,func(t *testing.T){
			calls:=0
			run:=func(_ context.Context,path string,args ...string)([]byte,error) {
				calls++
				switch path {
				case "/usr/bin/timedatectl":
					return []byte(tc.flags),nil
				case "/usr/bin/busctl":
					if tc.props=="" { return nil,errors.New("no daemon") }
					return []byte(tc.props),nil
				default:
					t.Fatalf("unexpected command %s",path)
					return nil,nil
				}
			}
			marker:=func()(time.Time,error){
				if tc.markerMissing { return time.Time{},errors.New("missing marker") }
				return now.Add(-tc.markerAge),nil
			}
			s:=collect(context.Background(),run,marker,func()time.Time{return now})
			if s.State!=tc.want {t.Fatalf("got %+v, want %s",s,tc.want)}
			if s.CheckedAt==nil || !s.CheckedAt.Equal(now) {t.Fatal("missing collection time")}
			if tc.name=="fresh" {
				if s.ServerAddress!="192.168.3.2" || s.PollSeconds==nil || *s.PollSeconds!=32 ||
					s.OffsetMS==nil || *s.OffsetMS!=1 || s.DelayMS==nil || *s.DelayMS!=5 || s.Stratum==nil || *s.Stratum!=2 || s.PacketSpike==nil || *s.PacketSpike || calls!=2 {
					t.Fatalf("bad properties: %+v",s)
				}
			}
			if tc.want==Disabled && calls!=1 {t.Fatal("queried disabled NTP daemon")}
		})
	}
}

func TestPacketMetricsRejectInvalidSample(t *testing.T) {
	for _,bad:=range []string{
		strings.Replace(sample,",false,1,0",",false,0,0",1),
		strings.Replace(sample,"[0,4,4,2","[3,4,4,2",1),
		strings.Replace(sample,"1006000","1000001",1),
		strings.Replace(sample,"1003500","null",1),
		strings.Replace(sample,"[0,4,4,2","[0,4,4,0",1),
	} {
		p,err:=properties([]byte(bad))
		if err!=nil {t.Fatal(err)}
		var s Status
		packetMetrics(p,&s)
		if s.DelayMS!=nil || s.OffsetMS!=nil || s.Stratum!=nil || s.PacketSpike!=nil {t.Fatalf("accepted invalid sample: %+v",s)}
	}
}

func TestCacheExpiresAndDistinguishesZero(t *testing.T) {
	now:=time.Now()
	var cache Cache
	if s:=cache.Snapshot(now);s.State!=Unknown {t.Fatal(s.State)}
	poll:=32.0
	zero:=0.0
	stamp:=now.Add(-100*time.Second)
	cache.Set(Status{State:Synced,LastSyncAt:&stamp,PollSeconds:&poll,OffsetMS:&zero},now)
	if s:=cache.Snapshot(now);s.State!=Synced || s.LastSyncAgeSeconds==nil || *s.LastSyncAgeSeconds!=100 {t.Fatalf("%+v",s)}
	if s:=cache.Snapshot(now.Add(21*time.Second));s.State!=Holdover {t.Fatal(s.State)}
	if s:=cache.Snapshot(now.Add(91*time.Second));s.State!=Unknown || s.OffsetMS!=nil || s.LastSyncAt!=nil {t.Fatalf("stale: %+v",s)}
	b,err:=json.Marshal(cache.Snapshot(now))
	if err!=nil || !strings.Contains(string(b),`"offset_ms":0`) {t.Fatalf("zero lost: %s %v",b,err)}
}

func TestTransitions(t *testing.T) {
	var tr transitions
	for i,tc:=range []struct{state State; event bool}{
		{Synced,false},{Synced,false},{Unsynced,false},{Synced,false},
		{Holdover,false},{Holdover,true},{Holdover,false},{Unknown,false},{Unknown,true},
		{Synced,false},{Synced,true},{Synced,false},
	}{
		if got:=tr.observe(tc.state);got!=tc.event {t.Fatalf("step %d: %v",i,got)}
	}
	var startup transitions
	if startup.observe(Unknown) || !startup.observe(Unknown) || startup.observe(Unknown) {t.Fatal("initial problem must be confirmed once")}
}

func TestCappedOutput(t *testing.T) {
	var b cappedBuffer
	if _,err:=b.Write(make([]byte,maxOutput));err!=nil {t.Fatal(err)}
	if _,err:=b.Write([]byte{1});err==nil {t.Fatal("unbounded output")}
}

// The actual Debian timesync1 response supplied by the towerclock operator.
// It is a valid measurement, but the systemd filter did NOT apply it.
func TestTowerclockSpike(t *testing.T) {
 raw := strings.Replace(sample,`[0,4,4,2,-20,0,0,[1,2,3,4],1000000,1003500,1004500,1006000,false,1,0]`,
  `[0,3,4,5,-23,33111,37887,[104,40,149,189],1798703383811981,1798703383813059,1798703383813061,1798703383813015,true,92,740]`,1)
 raw = strings.Replace(raw,"32000000","2048000000",1)
 now:=time.Date(2026,12,31,8,4,30,0,time.UTC)
 last:=now.Add(-2938*time.Second)
 run:=func(_ context.Context,path string,_ ...string)([]byte,error) {
  if path=="/usr/bin/timedatectl" { return []byte("NTP=yes\nNTPSynchronized=yes\n"),nil }
  return []byte(raw),nil
 }
 s:=collect(context.Background(),run,func()(time.Time,error){return last,nil},func()time.Time{return now})
 if s.PacketSpike==nil || !*s.PacketSpike || s.OffsetMS==nil || *s.OffsetMS!=0.562 ||
  s.DelayMS==nil || *s.DelayMS!=1.032 || s.Stratum==nil || *s.Stratum!=5 ||
  s.State!=Synced || s.LastSyncAt==nil || !s.LastSyncAt.Equal(last) { t.Fatalf("towerclock: %+v",s) }
 var c Cache
 c.Set(s,now)
 if got:=c.Snapshot(now);got.State!=Synced || got.LastSyncAgeSeconds==nil || *got.LastSyncAgeSeconds!=2938 {t.Fatalf("age: %+v",got)}
 b,e:=json.Marshal(s);if e!=nil || !strings.Contains(string(b),`"packet_spike":true`) {t.Fatalf("wire: %s %v",b,e)}
 // Fresh clock data must not be manufactured from a discarded sample.
 old:=now.Add(-6145*time.Second)
 s=collect(context.Background(),run,func()(time.Time,error){return old,nil},func()time.Time{return now})
 if s.State!=Holdover || s.LastSyncAt==nil || !s.LastSyncAt.Equal(old) {t.Fatalf("spike masked stale sync: %+v",s)}
}
