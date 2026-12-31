// Package ntp observes the host's existing time synchronization service.
// It neither sets the clock nor implements an NTP client.
package ntp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"
)

const (
	Interval = 30 * time.Second
	maxAge = 3 * Interval
	commandTimeout = 4 * time.Second
	maxOutput = 32 * 1024
)

type State string

const (
	Unknown State = "unknown"
	Disabled State = "disabled"
	Unsynced State = "unsynced"
	Holdover State = "holdover"
	Synced State = "synced"
)

// Optional fields are absent when the source cannot establish them. A cached
// snapshot is immutable once published. Packet metrics are observations, not
// a guarantee of absolute clock accuracy.
type Status struct {
	State State `json:"state"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	Enabled *bool `json:"enabled,omitempty"`
	KernelSynced *bool `json:"kernel_synced,omitempty"`
	Provider string `json:"provider,omitempty"`
	ServerName string `json:"server_name,omitempty"`
	ServerAddress string `json:"server_address,omitempty"`
	PollSeconds *float64 `json:"poll_seconds,omitempty"`
	LastSyncAt *time.Time `json:"last_sync_at,omitempty"`
	LastSyncAgeSeconds *int64 `json:"last_sync_age_seconds,omitempty"`
	OffsetMS *float64 `json:"offset_ms,omitempty"`
	DelayMS *float64 `json:"delay_ms,omitempty"`
	Stratum *uint32 `json:"stratum,omitempty"`
	PacketSpike *bool `json:"packet_spike,omitempty"`
}

type cached struct {
	status Status
	observed time.Time // includes monotonic clock
}

type Cache struct {
	value atomic.Pointer[cached]
}

func (c *Cache) Set(s Status, observed time.Time) {
	c.value.Store(&cached{status: s, observed: observed})
}

func (c *Cache) Snapshot(now time.Time) Status {
	v := c.value.Load()
	if v == nil || now.Sub(v.observed) > maxAge || now.Before(v.observed) {
		return Status{State: Unknown}
	}
	s := v.status
	if s.LastSyncAt != nil {
		age := now.Sub(*s.LastSyncAt)
		if age < 0 {
			s.LastSyncAt, s.LastSyncAgeSeconds = nil, nil
			if s.State == Synced || s.State == Holdover { s.State = Unknown }
		} else {
			seconds := int64(age / time.Second)
			s.LastSyncAgeSeconds = &seconds
			if s.State == Synced && s.PollSeconds != nil && age.Seconds() > staleAfter(*s.PollSeconds) {
				s.State = Holdover
			}
		}
	}
	return s
}

type cappedBuffer struct { buffer bytes.Buffer }

func (b *cappedBuffer) Write(p []byte) (int,error) {
	if len(p) > maxOutput-b.buffer.Len() {
		return 0, errors.New("NTP diagnostic output too large")
	}
	return b.buffer.Write(p)
}

func command(ctx context.Context, path string, args ...string) ([]byte,error) {
	cmd := exec.CommandContext(ctx,path,args...)
	cmd.Env = append(os.Environ(),"LC_ALL=C")
	var out cappedBuffer
	cmd.Stdout,cmd.Stderr = &out,io.Discard
	if err := cmd.Run(); err != nil { return nil,err }
	return out.buffer.Bytes(),nil
}

type variant struct {
	Type string `json:"type"`
	Data json.RawMessage `json:"data"`
}

func properties(raw []byte) (map[string]variant,error) {
	var envelope struct {
		Type string `json:"type"`
		Data []map[string]variant `json:"data"`
	}
	if err := json.Unmarshal(raw,&envelope); err != nil { return nil,err }
	if envelope.Type != "a{sv}" || len(envelope.Data) != 1 || envelope.Data[0] == nil {
		return nil,errors.New("unexpected D-Bus property response")
	}
	return envelope.Data[0],nil
}

func readProperty[T any](p map[string]variant, name, signature string) (*T,bool) {
	v,ok := p[name]
	if !ok || v.Type != signature || len(v.Data) == 0 || bytes.Equal(bytes.TrimSpace(v.Data),[]byte("null")) {
		return nil,false
	}
	var result T
	if json.Unmarshal(v.Data,&result) != nil { return nil,false }
	return &result,true
}

func parseBool(raw []byte, key string) *bool {
	for _,line := range strings.Split(string(raw),"\n") {
		if line == key+"=yes" { v:=true; return &v }
		if line == key+"=no" { v:=false; return &v }
	}
	return nil
}

func staleAfter(poll float64) float64 {
	// Three missed polls, with a two-minute minimum during startup.
	if poll*3 < 120 { return 120 }
	return poll*3
}

func classify(s Status, now time.Time) State {
	if s.Enabled != nil && !*s.Enabled { return Disabled }
	if s.Enabled == nil || s.KernelSynced == nil { return Unknown }
	if !*s.KernelSynced { return Unsynced }
	if s.Provider != "systemd-timesyncd" || s.LastSyncAt == nil || s.PollSeconds == nil ||
		(s.ServerName == "" && s.ServerAddress == "") || s.LastSyncAt.After(now) { return Unknown }
	if now.Sub(*s.LastSyncAt).Seconds() > staleAfter(*s.PollSeconds) { return Holdover }
	return Synced
}

func parseServerAddress(p map[string]variant) string {
	v,ok := readProperty[[]json.RawMessage](p,"ServerAddress","(iay)")
	if !ok || len(*v)!=2 { return "" }
	var family int
	var address []int
	if json.Unmarshal((*v)[0],&family)!=nil || json.Unmarshal((*v)[1],&address)!=nil { return "" }
	if !(family==2 && len(address)==4 || family==10 && len(address)==16) { return "" }
	ip:=make(net.IP,len(address))
	for i,n:=range address { if n<0 || n>255 { return "" }; ip[i]=byte(n) }
	return ip.String()
}

// Parse the typed timesync1.Manager NTPMessage structure, in microseconds.
// Use signed differences with an explicit range guard before subtraction.
func packetMetrics(p map[string]variant,s *Status) {
	v,ok:=readProperty[[]json.RawMessage](p,"NTPMessage","(uuuuittayttttbtt)")
	if !ok || len(*v)!=15 { return }
	get:=func(i int)(uint64,bool){
		var n uint64
		if bytes.Equal(bytes.TrimSpace((*v)[i]),[]byte("null")) || json.Unmarshal((*v)[i],&n)!=nil { return 0,false }
		return n,true
	}
	leap,a:=get(0); stratum,b:=get(3)
	t1,c:=get(8); t2,d:=get(9); t3,e:=get(10); t4,f:=get(11); count,g:=get(13)
	var spike bool
	flag:=!bytes.Equal(bytes.TrimSpace((*v)[12]),[]byte("null")) && json.Unmarshal((*v)[12],&spike)==nil
	const maxTimestamp = uint64(1<<62)
	if !(a&&b&&c&&d&&e&&f&&g&&flag) || leap>2 || stratum<1 || stratum>15 || count==0 ||
		t1==0 || t2==0 || t3==0 || t4==0 || t1>maxTimestamp || t2>maxTimestamp || t3>maxTimestamp || t4>maxTimestamp || t4<t1 || t3<t2 { return }
	delay:=float64((int64(t4)-int64(t1))-(int64(t3)-int64(t2)))/1000
	if delay<0 { return }
	offset:=(float64(int64(t2)-int64(t1))+float64(int64(t3)-int64(t4)))/2000
	level:=uint32(stratum)
	// systemd exposes the last response even when its clock filter rejected
	// it as a spike. Keep the raw measurement, and mark it explicitly.
	// Never advance LastSyncAt or derive the sync state from this packet.
	s.DelayMS,s.OffsetMS,s.Stratum,s.PacketSpike=&delay,&offset,&level,&spike
}

func collect(ctx context.Context, run func(context.Context,string,...string)([]byte,error), marker func()(time.Time,error), now func()time.Time) Status {
	ctx,cancel:=context.WithTimeout(ctx,commandTimeout)
	defer cancel()
	s:=Status{State:Unknown}
	if raw,err:=run(ctx,"/usr/bin/timedatectl","show","--no-pager","-p","NTP","-p","NTPSynchronized"); err==nil {
		s.Enabled=parseBool(raw,"NTP")
		s.KernelSynced=parseBool(raw,"NTPSynchronized")
	}
	if s.Enabled!=nil && *s.Enabled {
		raw,err:=run(ctx,"/usr/bin/busctl","--system","--json=short","--no-pager","--auto-start=no","--timeout=2s","call",
			"org.freedesktop.timesync1","/org/freedesktop/timesync1","org.freedesktop.DBus.Properties","GetAll","s","org.freedesktop.timesync1.Manager")
		if err==nil {
			if p,err:=properties(raw); err==nil {
				s.Provider="systemd-timesyncd"
				if name,ok:=readProperty[string](p,"ServerName","s"); ok && len(*name)<=255 { s.ServerName=*name }
				s.ServerAddress=parseServerAddress(p)
				if poll,ok:=readProperty[uint64](p,"PollIntervalUSec","t"); ok && *poll>0 && *poll<=uint64((24*time.Hour)/time.Microsecond) {
					seconds:=float64(*poll)/1e6
					s.PollSeconds=&seconds
				}
				if stamp,err:=marker(); err==nil && !stamp.IsZero() && !stamp.After(now()) { s.LastSyncAt=&stamp }
				packetMetrics(p,&s)
			}
		}
	}
	checked:=now()
	s.CheckedAt=&checked
	s.State=classify(s,checked)
	return s
}

func syncMarker() (time.Time,error) {
	info,err:=os.Stat("/run/systemd/timesync/synchronized")
	if err!=nil { return time.Time{},err }
	if !info.Mode().IsRegular() { return time.Time{},errors.New("not a synchronization marker") }
	return info.ModTime(),nil
}

// Changes are confirmed twice before journaling, independently of live
// diagnostics. An ordinary healthy startup is not an event.
type transitions struct {
	stable State
	pending State
	count int
}
func (t *transitions) observe(s State) bool {
	if s==t.stable { t.pending="";t.count=0;return false }
	if s!=t.pending { t.pending=s;t.count=1;return false }
	t.count++
	if t.count<2 { return false }
	previous:=t.stable
	t.stable=s;t.pending="";t.count=0
	return previous!="" || s!=Synced
}

// Run polls once at startup and then every Interval, with at most one
// in-flight collection. It exits when ctx is cancelled.
func Run(ctx context.Context, publish func(Status,time.Time), changed func(State)) {
	ticker:=time.NewTicker(Interval)
	defer ticker.Stop()
	var tracker transitions
	for {
		if ctx.Err()!=nil { return }
		s:=collect(ctx,command,syncMarker,time.Now)
		if ctx.Err()!=nil { return }
		publish(s,time.Now())
		if tracker.observe(s.State) { changed(s.State) }
		select {
		case <-ctx.Done(): return
		case <-ticker.C:
		}
	}
}
