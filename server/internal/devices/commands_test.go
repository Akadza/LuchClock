package devices

import (
 "errors"
 "testing"
 "time"

 "github.com/Akadza/LuchClock/server/internal/deviceproto"
)

func TestCommandQueue(t *testing.T) {
 r:=NewRegistry();defer r.Journals().Close()
 const id="clock-1"
 if _,err:=r.QueueCommand(id,"ping","admin",time.Second);!errors.Is(err,ErrDeviceOffline){t.Fatal(err)}
 h:=deviceproto.Hello{Version:1,BootID:"0123456789abcdef0123456789abcdef",Firmware:"test/1"}
 session,err:=r.HelloController(id,h);if err!=nil{t.Fatal(err)}
 if _,err:=r.HelloSimulated(id,h);!errors.Is(err,ErrSessionRequired){t.Fatal("simulator replaced real source",err)}
 ok,motor,angle,uptime:=true,false,42,uint64(1)
 x:=deviceproto.Exchange{Version:1,SessionID:session.SessionID,UptimeMS:&uptime,Telemetry:&deviceproto.Sample{RawAngle:&angle,SensorOK:&ok,MotorActive:&motor}}
 send:=func(result *deviceproto.Result) deviceproto.Reply{
  t.Helper();x.Sequence++;x.Result=result
  reply,err:=r.ExchangeController(id,x);if err!=nil{t.Fatal(err)}
  return reply
 }
 if p:=send(nil);len(p.Commands)!=0{t.Fatal("unsolicited real command")}
 if _,err:=r.QueueCommand(id,"reboot","admin",time.Second);!errors.Is(err,ErrCommandKind){t.Fatal(err)}
 first,err:=r.QueueCommand(id,"ping","admin",time.Minute);if err!=nil{t.Fatal(err)}
 second,err:=r.QueueCommand(id,"ping","admin",time.Minute);if err!=nil{t.Fatal(err)}
 if p:=send(nil);len(p.Commands)!=1||p.Commands[0].ID!=first.ID{t.Fatal(p)}
 if p:=send(nil);len(p.Commands)!=1||p.Commands[0].ID!=first.ID{t.Fatal("not repeated",p)}
 result:=&deviceproto.Result{CommandID:first.ID,Status:"ok"}
 if p:=send(result);p.ResultAck!=first.ID||len(p.Commands)!=1||p.Commands[0].ID!=second.ID{t.Fatal(p)}
 if p:=send(result);p.ResultAck!=first.ID||len(p.Commands)!=1||p.Commands[0].ID!=second.ID{t.Fatal("lost ACK",p)}
 list,_:=r.Commands(id)
 if list[0].State!="completed"||list[0].Result!="ok"||list[0].Attempts!=2 {t.Fatal(list)}
 // Simulate deadline crossing without depending on scheduler sleeps.
 r.sessions[0].commands[1].Deadline=time.Now().Add(-time.Second)
 if p:=send(&deviceproto.Result{CommandID:second.ID,Status:"ok"});p.ResultAck!=second.ID||len(p.Commands)!=0{t.Fatal(p)}
 list,_=r.Commands(id);if list[1].State!="timeout"||list[1].Result!=""{t.Fatal(list)}
 for i:=0;i<maxCommandsPending;i++{if _,err:=r.QueueCommand(id,"ping","admin",time.Minute);err!=nil{t.Fatal(err)}}
 if _,err:=r.QueueCommand(id,"ping","admin",time.Minute);!errors.Is(err,ErrCommandBusy){t.Fatal(err)}
 h.BootID="abcdef0123456789abcdef0123456789"
 if _,err:=r.HelloController(id,h);err!=nil{t.Fatal(err)}
 list,_=r.Commands(id);for _,c:=range list{if c.pending(){t.Fatal("old boot command still pending")}}
 if _,err:=r.ExchangeController(id,x);!errors.Is(err,ErrSessionRequired){t.Fatal(err)}
}
