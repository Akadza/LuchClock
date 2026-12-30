package devices

import (
 "errors"
 "time"

 "github.com/Akadza/LuchClock/server/internal/deviceproto"
)

const maxCommandsPending = 8
const maxCommandHistory = 32
var (
 ErrCommandKind = errors.New("unsupported_command")
 ErrCommandTTL = errors.New("invalid_command_ttl")
 ErrCommandBusy = errors.New("command_queue_full")
 ErrDeviceOffline = errors.New("device_offline")
)

// CommandStatus is intentionally RAM-only in this diagnostic implementation.
// Only ping is allowed: no physical actuation, settings writes or OTA.
type CommandStatus struct {
 ID string `json:"id"`
 Kind string `json:"kind"`
 State string `json:"state"`
 CreatedAt time.Time `json:"created_at"`
 Deadline time.Time `json:"deadline"`
 Attempts int `json:"delivery_attempts"`
 Result string `json:"result,omitempty"`
 RequestedBy string `json:"requested_by,omitempty"`
 session string
}

func (c CommandStatus) pending() bool {return c.State=="queued"||c.State=="sent"}

func (s *protocolSession) expireCommands(now time.Time) {
 for i:=range s.commands {
  c:=&s.commands[i]
  if c.pending()&&!now.Before(c.Deadline){
   if c.Attempts==0 {c.State="expired"} else {c.State="timeout"}
  }
 }
}

func (s *protocolSession) compactCommands() {
 for len(s.commands)>=maxCommandHistory {
  index:=-1
  for i,c:=range s.commands {if !c.pending(){index=i;break}}
  if index<0{return}
  copy(s.commands[index:],s.commands[index+1:])
  s.commands=s.commands[:len(s.commands)-1]
 }
}

func (s *protocolSession) addCommand(id,kind,user string,now time.Time,ttl time.Duration) CommandStatus {
 s.compactCommands()
 c:=CommandStatus{ID:id,Kind:kind,State:"queued",CreatedAt:now,Deadline:now.Add(ttl),RequestedBy:user,session:s.id}
 s.commands=append(s.commands,c)
 return c
}

func (s *protocolSession) findResult(result *deviceproto.Result) *CommandStatus {
 for i:=range s.commands {
  c:=&s.commands[i]
  if c.ID==result.CommandID&&c.session==s.id&&c.Attempts>0 {
   if c.Result!=""&&c.Result!=result.Status{return nil}
   return c
  }
 }
 return nil
}

func (s *protocolSession) nextCommand() []deviceproto.Command {
 for i:=range s.commands {
  c:=&s.commands[i]
  if c.pending(){
   c.State="sent"
   c.Attempts++
   return []deviceproto.Command{{ID:c.ID,Kind:c.Kind}}
  }
 }
 return []deviceproto.Command{}
}

func (r *Registry) QueueCommand(id,kind,user string,ttl time.Duration) (CommandStatus,error) {
 i:=r.deviceIndex(id);if i<0{return CommandStatus{},ErrUnknownDevice}
 if kind!="ping"{return CommandStatus{},ErrCommandKind}
 if ttl<time.Second||ttl>60*time.Second{return CommandStatus{},ErrCommandTTL}
 s:=&r.sessions[i];s.mu.Lock();defer s.mu.Unlock()
 now:=time.Now();s.expireCommands(now)
 r.mu.RLock()
 e:=r.entries[i]
 r.mu.RUnlock()
 if s.id==""||!e.online||now.Sub(e.last.ReceivedAt)>=SimulatorFreshness{return CommandStatus{},ErrDeviceOffline}
 count:=0
 for _,c:=range s.commands {if c.pending(){count++}}
 if count>=maxCommandsPending{return CommandStatus{},ErrCommandBusy}
 cmdID,err:=deviceproto.NewID();if err!=nil{return CommandStatus{},err}
 if err:=r.store.Append(ServerRecord("command_queued","Диагностическая команда ping · "+id+" · "+user));err!=nil{
  return CommandStatus{},ErrJournalUnavailable
 }
 return s.addCommand(cmdID,kind,user,now,ttl),nil
}

func (r *Registry) Commands(id string) ([]CommandStatus,error) {
 i:=r.deviceIndex(id);if i<0{return nil,ErrUnknownDevice}
 s:=&r.sessions[i];s.mu.Lock();defer s.mu.Unlock()
 s.expireCommands(time.Now())
 return append([]CommandStatus{},s.commands...),nil
}
