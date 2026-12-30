// Command simulator runs four independent HTTP/1.1 controller clients.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/Akadza/LuchClock/server/internal/deviceproto"
)

const (
	serverURL = "http://127.0.0.1:8080"
	defaultInterval = 200 * time.Millisecond
	maxInterval = time.Second
)

type protocolFailure struct { status int; code string }
func (e *protocolFailure) Error() string { return fmt.Sprintf("HTTP %d: %s", e.status, e.code) }

func newClient() *http.Client {
	return &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			DialContext: (&net.Dialer{Timeout: time.Second, KeepAlive: 30*time.Second}).DialContext,
			MaxConnsPerHost: 1, MaxIdleConns: 1, MaxIdleConnsPerHost: 1,
			IdleConnTimeout: 25*time.Second, ResponseHeaderTimeout: 1500*time.Millisecond,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func post(ctx context.Context, client *http.Client, url string, input, output any) error {
	body, err := json.Marshal(input)
	if err != nil { return err }
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil { return err }
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil { return err }
	defer resp.Body.Close()
	// Reading to EOF is required for HTTP connection reuse. Bound all responses.
	raw, err := io.ReadAll(io.LimitReader(resp.Body, deviceproto.MaxBody+1))
	if err != nil { return err }
	if len(raw) > deviceproto.MaxBody { return errors.New("response too large") }
	if resp.StatusCode != http.StatusOK {
		var e struct { Error string `json:"error"` }
		_ = json.Unmarshal(raw, &e)
		return &protocolFailure{status: resp.StatusCode, code: e.Error}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(output); err != nil { return err }
	if err := decoder.Decode(new(any)); err != io.EOF { return errors.New("trailing response data") }
	return nil
}

type controller struct {
	id, bootID, sessionID string
	offset int
	start time.Time
	sequence, eventAck uint64
	events []deviceproto.Event
	result *deviceproto.Result
}

func newController(index int) (*controller,error) {
	boot, err := deviceproto.NewID()
	if err != nil { return nil,err }
	return &controller{id: fmt.Sprintf("clock-%d",index+1), bootID: boot, offset:index*1024,
		start:time.Now(), events:[]deviceproto.Event{{Sequence:1, Code:"sim.boot", Level:"info", Message:"Запущен симулятор контроллера"}}},nil
}

func (c *controller) cycle(ctx context.Context, client *http.Client, base string) error {
	path := base+"/api/v1/simulator/"+c.id
	if c.sessionID == "" {
		var hello deviceproto.HelloReply
		if err := post(ctx,client,path+"/hello",deviceproto.Hello{Version:deviceproto.Version,BootID:c.bootID,Firmware:"simulator/1"},&hello); err != nil { return err }
		if hello.Version != deviceproto.Version || !deviceproto.ValidID(hello.SessionID) { return errors.New("invalid hello reply") }
		c.sessionID=hello.SessionID
	}
	uptime:=uint64(time.Since(c.start).Milliseconds())
	angle:=int((uint64(c.offset)+uptime*16/1000)%4096)
	ok, motor := true,false
	c.sequence++
	x:=deviceproto.Exchange{Version:deviceproto.Version,SessionID:c.sessionID,Sequence:c.sequence,UptimeMS:&uptime,
		Telemetry:&deviceproto.Sample{RawAngle:&angle,SensorOK:&ok,MotorActive:&motor},Events:c.events,Result:c.result}
	var reply deviceproto.Reply
	if err:=post(ctx,client,path+"/exchange",x,&reply);err!=nil{
		var failure *protocolFailure
		if errors.As(err,&failure) && failure.status==409 && failure.code=="session_required" {
			c.sessionID=""
			c.result=nil // a diagnostic command belongs to the old server session
		}
		return err
	}
	maxAck:=c.eventAck
	if len(c.events)>0 { maxAck=c.events[len(c.events)-1].Sequence }
	if reply.Version!=deviceproto.Version || reply.AckSequence!=c.sequence || reply.EventAck<c.eventAck ||
		reply.EventAck>maxAck || len(reply.Commands)>1 ||
		(c.result!=nil && reply.ResultAck!=c.result.CommandID) || (c.result==nil && reply.ResultAck!="") {
		return errors.New("invalid exchange acknowledgement")
	}
	var next *deviceproto.Result
	for _, cmd:=range reply.Commands {
		if !deviceproto.ValidID(cmd.ID) { return errors.New("invalid command ID") }
		status:="unsupported"
		if cmd.Kind=="ping" { status="ok" }
		next=&deviceproto.Result{CommandID:cmd.ID,Status:status}
	}
	c.eventAck=reply.EventAck
	for len(c.events)>0 && c.events[0].Sequence<=c.eventAck { c.events=c.events[1:] }
	c.result=next
	return nil
}

func (c *controller) run(ctx context.Context, base string, interval time.Duration, report func(string)) {
	client:=newClient()
	defer client.CloseIdleConnections()
	delay:=time.Second
	failed:=false
	for ctx.Err()==nil {
		start:=time.Now()
		err:=c.cycle(ctx,client,base)
		if ctx.Err()!=nil { return }
		wait:=max(time.Duration(0),interval-time.Since(start))
		if err!=nil {
			if !failed { report(fmt.Sprintf("%s: %v; reconnecting",c.id,err)) }
			failed=true
			wait=delay+time.Duration(rand.IntN(250))*time.Millisecond
			delay=min(8*time.Second,delay*2)
		} else {
			if failed { report(c.id+": recovered") }
			failed=false
			delay=time.Second
		}
		timer:=time.NewTimer(wait)
		select {
		case <-ctx.Done(): timer.Stop(); return
		case <-timer.C:
		}
	}
}

func run(ctx context.Context, base string, interval time.Duration, report func(string)) error {
	var controllers [4]*controller
	for i:=range controllers {
		c,err:=newController(i)
		if err!=nil { return err }
		controllers[i]=c
	}
	var wg sync.WaitGroup
	for _,c:=range controllers {
		wg.Add(1)
		go func(){defer wg.Done();c.run(ctx,base,interval,report)}()
	}
	wg.Wait()
	return nil
}

func main() {
	interval:=flag.Duration("interval",defaultInterval,"sample interval (200ms–1000ms)")
	flag.Parse()
	if *interval<defaultInterval || *interval>maxInterval || flag.NArg()!=0 {
		log.Fatal("expected -interval between 200ms and 1000ms and no positional arguments")
	}
	ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM)
	defer stop()
	log.Printf("simulator: four independent synthetic clocks, target %s, interval %s",serverURL,*interval)
	if err:=run(ctx,serverURL,*interval,func(s string){log.Print(s)}); err!=nil { log.Fatal(err) }
}
