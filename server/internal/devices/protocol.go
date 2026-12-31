package devices

import (
	"errors"
	"sync"
	"time"

	"github.com/Akadza/LuchClock/server/internal/deviceproto"
	"github.com/Akadza/LuchClock/server/internal/journal"
)

var (
	ErrUnknownDevice = errors.New("unknown_device")
	ErrSessionRequired = errors.New("session_required")
	ErrStaleSequence = errors.New("stale_sequence")
	ErrInvalidExchange = errors.New("invalid_exchange")
	ErrJournalUnavailable = errors.New("journal_unavailable")
 ErrResultUnknown = errors.New("result_unknown")
)

type protocolSession struct {
	mu sync.Mutex
	id, bootID, firmware, source string
	sequence, uptime, eventAck uint64
	commands []CommandStatus
	settings settingsState
}

func (r *Registry) deviceIndex(id string) int {
	for i, known := range deviceIDs {
		if id == known { return i }
	}
	return -1
}

// HelloSimulated establishes a local simulated session, not device authentication.
func (r *Registry) HelloSimulated(id string, hello deviceproto.Hello) (deviceproto.HelloReply, error) {
 return r.hello(id,hello,"simulator")
}

// HelloController is called only after device transport authentication.
func (r *Registry) HelloController(id string, hello deviceproto.Hello) (deviceproto.HelloReply,error) {
 return r.hello(id,hello,"controller")
}

func (r *Registry) hello(id string, hello deviceproto.Hello, source string) (deviceproto.HelloReply,error) {
	i := r.deviceIndex(id)
	if i < 0 { return deviceproto.HelloReply{}, ErrUnknownDevice }
	if !hello.Valid() { return deviceproto.HelloReply{}, ErrInvalidExchange }
	s := &r.sessions[i]
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.id != "" && s.source != source { return deviceproto.HelloReply{},ErrSessionRequired }
	if s.id != "" && s.bootID == hello.BootID {
		if s.firmware != hello.Firmware { return deviceproto.HelloReply{}, ErrInvalidExchange }
		return deviceproto.HelloReply{Version: deviceproto.Version, SessionID: s.id}, nil
	}
	ack, err := r.store.Receipt(id, hello.BootID)
	if err != nil { return deviceproto.HelloReply{}, ErrJournalUnavailable }
	sessionID, err := deviceproto.NewID()
	if err != nil { return deviceproto.HelloReply{}, err }
	var pingID string
 if source=="simulator" {
  pingID,err=deviceproto.NewID()
  if err!=nil{return deviceproto.HelloReply{},err}
 }
	// A new boot is evidence that the old position/diagnostics are no longer
	// current. Wait for the first observation instead of displaying stale
	// values from the previous boot as live.
	r.mu.Lock()
	r.entries[i] = entry{id: id}
	r.mu.Unlock()
	for i:=range s.commands {
  if s.commands[i].pending(){s.commands[i].State="canceled"}
 }
	s.settings.reset()
 s.id,s.bootID,s.firmware,s.source=sessionID,hello.BootID,hello.Firmware,source
 s.sequence,s.uptime,s.eventAck=0,0,ack
 // Retain the local simulator's original automatic diagnostic ping for compatibility.
 if pingID!="" {s.addCommand(pingID,"ping","",time.Now(),60*time.Second)}
	return deviceproto.HelloReply{Version: deviceproto.Version, SessionID: s.id}, nil
}

// ExchangeSimulated serializes each device independently. Telemetry is latest
// value only. A durable event ACK is never sent before the SQLite commit.
func (r *Registry) ExchangeSimulated(id string, x deviceproto.Exchange) (deviceproto.Reply,error) {
 return r.exchange(id,x,"simulator")
}
func (r *Registry) ExchangeController(id string, x deviceproto.Exchange) (deviceproto.Reply,error) {
 return r.exchange(id,x,"controller")
}
func (r *Registry) exchange(id string, x deviceproto.Exchange, source string) (deviceproto.Reply,error) {
	i := r.deviceIndex(id)
	if i < 0 { return deviceproto.Reply{}, ErrUnknownDevice }
	if x.Validate() != nil { return deviceproto.Reply{}, ErrInvalidExchange }
	s := &r.sessions[i]
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.id == "" || s.source != source || s.id != x.SessionID { return deviceproto.Reply{}, ErrSessionRequired }
	if x.Sequence <= s.sequence || *x.UptimeMS < s.uptime { return deviceproto.Reply{}, ErrStaleSequence }
	s.expireCommands(time.Now())
 var completed *CommandStatus
 if x.Result!=nil {
  completed=s.findResult(x.Result)
  if completed==nil{return deviceproto.Reply{},ErrResultUnknown}
 }
	if len(x.Events) > 0 && x.Events[0].Sequence > s.eventAck+1 {
		return deviceproto.Reply{}, ErrInvalidExchange
	}
	now := time.Now()
	var records []journal.SequencedRecord
	for _, event := range x.Events {
		if event.Sequence <= s.eventAck { continue }
		records = append(records, journal.SequencedRecord{Sequence: event.Sequence, Record: deviceRecord(id, journal.Event{
			At: now, Code: event.Code, Level: event.Level, Message: event.Message,
		}, promoteControllerEvent(event.Level))})
	}
	// A temporary journal failure must not make live telemetry stale.
	sample := Telemetry{Source: s.source, Firmware: s.firmware, BootID: s.bootID,
		Sequence: x.Sequence, UptimeMS: *x.UptimeMS, MotorActive: *x.Telemetry.MotorActive}
	if x.Telemetry.RawAngle != nil { sample.RawAngle = uint16(*x.Telemetry.RawAngle) }
	r.recordSample(i, sample, !*x.Telemetry.SensorOK, x.Telemetry.Diagnostics)
	s.sequence, s.uptime = x.Sequence, *x.UptimeMS
	if len(records) != 0 {
		ack, err := r.store.AppendSequenced(id, s.bootID, records)
		if errors.Is(err, journal.ErrSequenceGap) { return deviceproto.Reply{}, ErrInvalidExchange }
		if err != nil { return deviceproto.Reply{}, ErrJournalUnavailable }
		s.eventAck = ack
	}
	reply := deviceproto.Reply{Version: deviceproto.Version, AckSequence: s.sequence, EventAck: s.eventAck, Commands: []deviceproto.Command{}}
	s.expireCommands(time.Now())
 if completed!=nil {
  // A late result is acknowledged to release the client's retry buffer but
  // cannot make an expired operation appear timely. Duplicate results are safe.
  if completed.pending(){completed.State="completed";completed.Result=x.Result.Status}
  reply.ResultAck=completed.ID
 }
 reply.Commands=s.nextCommand()
	return reply, nil
}

// ControllerSession authenticates the current boot context after transport
// authorization. OTA has its own durable job sequence independent of telemetry.
func (r *Registry) ControllerSession(id, sessionID, bootID, firmware string) bool {
 i:=r.deviceIndex(id)
 if i<0{return false}
 s:=&r.sessions[i];s.mu.Lock();defer s.mu.Unlock()
 return s.source=="controller"&&s.id!=""&&s.id==sessionID&&s.bootID==bootID&&s.firmware==firmware
}
