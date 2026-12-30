package main

import (
 "context"
 "crypto/tls"
 "crypto/x509"
 "encoding/json"
 "net"
 "net/http"
 "net/http/cookiejar"
 "net/netip"
 "path/filepath"
 "strings"
 "testing"
 "time"

 "github.com/Akadza/LuchClock/server/internal/adminauth"
 "github.com/Akadza/LuchClock/server/internal/deviceauth"
 "github.com/Akadza/LuchClock/server/internal/deviceproto"
 "github.com/Akadza/LuchClock/server/internal/devices"
 "github.com/Akadza/LuchClock/server/internal/httpapi"
)

func TestDeviceTLSListener(t *testing.T) {
 addrs,err:=net.InterfaceAddrs();if err!=nil{t.Fatal(err)}
 var ip string
 for _,a:=range addrs{p,err:=netip.ParsePrefix(a.String());if err==nil&&p.Addr().Is4()&&p.Addr().IsPrivate(){ip=p.Addr().String();break}}
 if ip==""{t.Skip("no RFC1918 interface")}
 available:=func(host string)string{
  t.Helper();l,err:=net.Listen("tcp4",host+":0");if err!=nil{t.Fatal(err)}
  a:=l.Addr().String();l.Close();return a
 }
 addr,lanAddr,localAddr:=available(ip),available(ip),available("127.0.0.1")
 dir:=filepath.Join(t.TempDir(),"provision")
 if err:=deviceauth.Initialize(dir,addr);err!=nil{t.Fatal(err)}
 ingress,err:=loadDeviceIngress(addr,ip+"/32",filepath.Join(dir,"runtime"));if err!=nil{t.Fatal(err)}
 access,err:=httpapi.ParseLANAccess(lanAddr,ip+"/32");if err!=nil{t.Fatal(err)}
 adminPath:=filepath.Join(dir,"admins.json")
 if err:=adminauth.SetPassword(adminPath,"testadmin","test-admin-password");err!=nil{t.Fatal(err)}
 manager,err:=loadLANAdmin(&access,adminPath);if err!=nil{t.Fatal(err)}
 ctx,cancel:=context.WithCancel(context.Background());defer cancel()
 done:=make(chan error,1)
 go func(){done<-runWithIngress(ctx,localAddr,filepath.Join(dir,"journal.sqlite3"),100,&access,manager,ingress)}()
 for i:=0;;i++{
  res,err:=http.Get("http://"+localAddr+"/healthz")
  if err==nil{res.Body.Close();if res.StatusCode==200{break}}
  if i>100{t.Fatal("server not ready",err)}
  time.Sleep(20*time.Millisecond)
 }
 e,err:=deviceauth.LoadEnrollment(filepath.Join(dir,"enrollment","clock-1.json"),"clock-1");if err!=nil{t.Fatal(err)}
 roots:=x509.NewCertPool();if !roots.AppendCertsFromPEM([]byte(e.CA)){t.Fatal("bad CA")}
 secure:=&http.Client{Timeout:2*time.Second,Transport:&http.Transport{TLSClientConfig:&tls.Config{RootCAs:roots,MinVersion:tls.VersionTLS12}}}
 defer secure.CloseIdleConnections()
 jar,_:=cookiejar.New(nil)
 browser:=&http.Client{Timeout:2*time.Second,Jar:jar,Transport:&http.Transport{}}
 defer browser.CloseIdleConnections()
 request:=func(client *http.Client,method,base,route,body,token string,want int,out any){
  t.Helper()
  req,err:=http.NewRequest(method,base+route,strings.NewReader(body));if err!=nil{t.Fatal(err)}
  req.Header.Set("Content-Type","application/json")
  if strings.HasPrefix(base,"http://"){req.Header.Set("Origin",base);req.Header.Set("X-LuchClock","dashboard")}
  if token!=""{req.Header.Set("Authorization","Bearer "+token)}
  res,err:=client.Do(req);if err!=nil{t.Fatal(err)};defer res.Body.Close()
  if res.StatusCode!=want{t.Fatalf("%s %s: %d != %d",method,route,res.StatusCode,want)}
  if out!=nil{if err:=json.NewDecoder(res.Body).Decode(out);err!=nil{t.Fatal(err)}}
 }
 const hello=`{"protocol_version":1,"boot_id":"0123456789abcdef0123456789abcdef","firmware_version":"test/1"}`
 base:="https://"+addr
 route:="/api/v1/controllers/clock-1/"
 // The untrusted default client must reject the private CA.
 if res,err:=browser.Get(base+"/");err==nil{res.Body.Close();t.Fatal("untrusted CA accepted")}
 request(secure,"POST",base,route+"hello",hello,"",401,nil)
 var session deviceproto.HelloReply
 request(secure,"POST",base,route+"hello",hello,e.Token,200,&session)
 request(browser,"POST","http://"+localAddr,"/api/v1/simulator/clock-1/hello",hello,"",404,nil)
 request(browser,"POST","http://"+lanAddr,route+"hello",hello,"",401,nil)
 cmdPath:="/api/v1/devices/clock-1/commands"
 request(browser,"POST","http://"+lanAddr,cmdPath,`{"kind":"ping"}`,"",401,nil)
 request(browser,"GET","http://"+lanAddr,cmdPath,"","",401,nil)
 request(browser,"POST","http://"+lanAddr,"/api/v1/auth/login",`{"username":"testadmin","password":"test-admin-password"}`,"",200,nil)
 ok,motor,angle,uptime:=true,false,42,uint64(1)
 x:=deviceproto.Exchange{Version:1,SessionID:session.SessionID,UptimeMS:&uptime,Telemetry:&deviceproto.Sample{RawAngle:&angle,SensorOK:&ok,MotorActive:&motor}}
 exchange:=func()deviceproto.Reply{
  t.Helper();x.Sequence++
  b,err:=json.Marshal(x);if err!=nil{t.Fatal(err)}
  var p deviceproto.Reply
  request(secure,"POST",base,route+"exchange",string(b),e.Token,200,&p)
  return p
 }
 exchange()
 var cmd devices.CommandStatus
 request(browser,"POST","http://"+lanAddr,cmdPath,`{"kind":"ping"}`,"",200,&cmd)
 p:=exchange();if len(p.Commands)!=1||p.Commands[0].ID!=cmd.ID{t.Fatal(p)}
 x.Result=&deviceproto.Result{CommandID:cmd.ID,Status:"ok"}
 if p=exchange();p.ResultAck!=cmd.ID{t.Fatal(p)}
 var status []devices.CommandStatus
 request(browser,"GET","http://"+lanAddr,cmdPath,"","",200,&status)
 if len(status)!=1||status[0].Result!="ok"{t.Fatal(status)}
 cancel()
 select{case err:=<-done:if err!=nil{t.Fatal(err)};case <-time.After(7*time.Second):t.Fatal("shutdown timeout")}
}
