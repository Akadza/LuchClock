// Command simulator runs four independent HTTP/1.1 controller clients.
package main

import (
	"bytes"
	"context"
 "crypto/tls"
 "crypto/x509"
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
 "path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/Akadza/LuchClock/server/internal/deviceproto"
 "github.com/Akadza/LuchClock/server/internal/deviceauth"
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

func post(ctx context.Context, client *http.Client,url string,input,output any) error {
 return postWithToken(ctx,client,url,"",input,output)
}
func postWithToken(ctx context.Context, client *http.Client, url,token string, input, output any) error {
	body, err := json.Marshal(input)
	if err != nil { return err }
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil { return err }
	req.Header.Set("Content-Type", "application/json")
 if token!="" {req.Header.Set("Authorization","Bearer "+token)}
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
	confirmed sensorState
	confirmedAt time.Time
	acknowledged, skipped, failures uint64
	eventSequence uint64
	activeFault string
 enrollment *deviceauth.Enrollment
 roots *x509.CertPool
}

func newController(index int) (*controller,error) {
	boot, err := deviceproto.NewID()
	if err != nil { return nil,err }
	return &controller{id: fmt.Sprintf("clock-%d",index+1), bootID: boot, offset:index*1024,
		start:time.Now(), eventSequence:1, events:[]deviceproto.Event{{Sequence:1, Code:"sim.boot", Level:"info", Message:"Запущен симулятор контроллера"}}},nil
}

func (c *controller) cycle(ctx context.Context, client *http.Client, base string) error {
	now := time.Now()
	return c.exchange(ctx, client, base, now, simulatedState(now.Sub(c.start), c.offset, scenarioContinuous), nil)
}

func (c *controller) exchange(ctx context.Context, client *http.Client, base string, observedAt time.Time, state sensorState, diagnostics *deviceproto.Diagnostics) error {
	path := base+"/api/v1/simulator/"+c.id
 token:=""
 if c.enrollment!=nil{
  path="https://"+c.enrollment.Address+"/api/v1/controllers/"+c.id
  token=c.enrollment.Token
 }
	if c.sessionID == "" {
		var hello deviceproto.HelloReply
		if err := postWithToken(ctx,client,path+"/hello",token,deviceproto.Hello{Version:deviceproto.Version,BootID:c.bootID,Firmware:"simulator/1"},&hello); err != nil { return err }
		if hello.Version != deviceproto.Version || !deviceproto.ValidID(hello.SessionID) { return errors.New("invalid hello reply") }
		c.sessionID=hello.SessionID
	}
	uptime := uint64(observedAt.Sub(c.start).Milliseconds())
	var angle *int
	if state.sensorOK {
		angle = &state.rawAngle
	}
	c.sequence++
	batch := c.events[:min(len(c.events),deviceproto.MaxEvents)]
	x:=deviceproto.Exchange{Version:deviceproto.Version,SessionID:c.sessionID,Sequence:c.sequence,UptimeMS:&uptime,
		Telemetry:&deviceproto.Sample{RawAngle:angle,SensorOK:&state.sensorOK,MotorActive:&state.motorActive,Diagnostics:diagnostics},Events:batch,Result:c.result}
	var reply deviceproto.Reply
	if err:=postWithToken(ctx,client,path+"/exchange",token,x,&reply);err!=nil{
		var failure *protocolFailure
		if errors.As(err,&failure) && failure.status==409 && failure.code=="session_required" {
			c.sessionID=""
			c.result=nil // a diagnostic command belongs to the old server session
		} else if errors.As(err,&failure) && failure.status==409 && failure.code=="result_unknown" {
   c.result=nil // bounded result history; never re-execute an old command
  }
		return err
	}
	maxAck:=c.eventAck
	if len(batch)>0 { maxAck=batch[len(batch)-1].Sequence }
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
	c.confirmed, c.confirmedAt = state, observedAt
	c.acknowledged++
	return nil
}

func (c *controller) run(ctx context.Context, base string, options scheduleOptions, report func(string)) {
	client := newClient()
 if c.enrollment!=nil{
  client.Transport.(*http.Transport).TLSClientConfig=&tls.Config{RootCAs:c.roots,MinVersion:tls.VersionTLS12,NextProtos:[]string{"http/1.1"}}
 }
 defer client.CloseIdleConnections()
	delay := time.Second
	failed := false
	wasOffline := false
	for ctx.Err() == nil {
		start := time.Now()
		state := simulatedState(start.Sub(c.start), c.offset, options.scenario)
		extended := options.diagnostics || options.scenario == scenarioFaults
		if extended && options.scenario == scenarioContinuous {
			state.motorActive = true
		}
		c.observeFault(state.fault)
		if state.offline {
			if !wasOffline {
				client.CloseIdleConnections()
				report(c.id + ": simulated network outage")
			}
			wasOffline = true
			c.skipped++
			timer := time.NewTimer(options.interval)
			select {
			case <-ctx.Done(): timer.Stop(); return
			case <-timer.C:
			}
			continue
		}
		pending := wasOffline || failed || c.sessionID == "" || len(c.events) > 0 || c.result != nil
		if wasOffline {
			report(c.id + ": simulated network restored")
			wasOffline = false
		}
		wait := options.interval
		if shouldExchange(options.mode, start, c.confirmedAt, state, c.confirmed, pending) {
			var diagnostics *deviceproto.Diagnostics
			if extended {
				diagnostics = simulatedDiagnostics(state)
			}
			err := c.exchange(ctx, client, base, start, state, diagnostics)
			if ctx.Err() != nil {
				return
			}
			wait = max(time.Duration(0), options.interval-time.Since(start))
			if err != nil {
				c.failures++
				if !failed {
					report(fmt.Sprintf("%s: %v; reconnecting", c.id, err))
				}
				failed = true
				wait = delay + time.Duration(rand.IntN(250))*time.Millisecond
				delay = min(8*time.Second, delay*2)
			} else {
				if failed {
					report(c.id + ": recovered")
				}
				failed = false
				delay = time.Second
			}
		} else {
			c.skipped++
		}
		if !failed {
			wait = nextPoll(options.mode, time.Now(), c.confirmedAt, wait)
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// Fixed continuous mode preserves the baseline from the v1 rollout.
func run(ctx context.Context, base string, interval time.Duration, report func(string)) error {
	return runWithOptions(ctx, base, scheduleOptions{mode:modeFixed, scenario:scenarioContinuous, interval:interval}, report, nil)
}

func runWithOptions(ctx context.Context, base string, options scheduleOptions, report, summary func(string)) error {
	if err := options.validate(); err != nil {
		return err
	}
	var controllers [4]*controller
	for i := range controllers {
		c, err := newController(i)
		if err != nil {
			return err
		}
		if options.enrollmentDir!="" {
   e,err:=deviceauth.LoadEnrollment(filepath.Join(options.enrollmentDir,c.id+".json"),c.id)
   if err!=nil{return err}
   roots:=x509.NewCertPool()
   if !roots.AppendCertsFromPEM([]byte(e.CA)){return errors.New("invalid enrollment CA")}
   c.enrollment=&e;c.roots=roots
  }
  controllers[i] = c
	}
	var wg sync.WaitGroup
	for _, c := range controllers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.run(ctx, base, options, report)
		}()
	}
	wg.Wait()
	if summary != nil {
		for _, c := range controllers {
			summary(fmt.Sprintf("%s: exchange_attempts=%d acknowledged=%d skipped_polls=%d failures=%d",
				c.id, c.sequence, c.acknowledged, c.skipped, c.failures))
		}
	}
	return nil
}

func main() {
	interval := flag.Duration("interval", defaultInterval, "fast interval (200ms–1000ms)")
	mode := flag.String("mode", modeFixed, "exchange mode: fixed or adaptive")
	scenario := flag.String("scenario", scenarioContinuous, "synthetic motion: continuous, step or faults")
	diagnostics := flag.Bool("diagnostics", false, "send extended diagnostic snapshots (requires updated server; automatic for faults)")
	enrollment:=flag.String("enrollment-dir","","optional four private enrollment JSON files for HTTPS device simulation")
 duration := flag.Duration("duration", 0, "optional run duration, e.g. 30m (0 = until interrupted)")
	flag.Parse()
	options := scheduleOptions{mode:*mode, scenario:*scenario, interval:*interval, diagnostics:*diagnostics,enrollmentDir:*enrollment}
	if err := options.validate(); err != nil {
		log.Fatal(err)
	}
	if flag.NArg() != 0 || *duration < 0 {
		log.Fatal("expected no positional arguments and a nonnegative -duration")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *duration)
		defer cancel()
	}
	target:=serverURL
 if *enrollment!=""{target="configured HTTPS device listener"}
 log.Printf("simulator: four independent synthetic clocks, target %s, mode=%s scenario=%s interval=%s",target,*mode,*scenario,*interval)
	if err := runWithOptions(ctx, serverURL, options, func(s string) { log.Print(s) }, func(s string) { log.Print(s) }); err != nil {
		log.Fatal(err)
	}
}
