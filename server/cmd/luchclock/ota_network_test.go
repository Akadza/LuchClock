package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Akadza/LuchClock/server/internal/adminauth"
	"github.com/Akadza/LuchClock/server/internal/deviceauth"
	"github.com/Akadza/LuchClock/server/internal/deviceproto"
	"github.com/Akadza/LuchClock/server/internal/httpapi"
	"github.com/Akadza/LuchClock/server/internal/ota"
)

// This is an integration test, not a simulator mode that could accidentally
// act on a physical controller. No live configuration, credentials or ports
// are used, and the pseudo-application must never leave the temp directory.
func TestOTANetworkLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()

	addrs, err := net.InterfaceAddrs()
	if err != nil { t.Fatal(err) }
	var ip string
	for _, addr := range addrs {
		p, e := netip.ParsePrefix(addr.String())
		if e == nil && p.Addr().Is4() && p.Addr().IsPrivate() {
			ip = p.Addr().String()
			break
		}
	}
	if ip == "" { t.Skip("real HTTPS integration requires a local RFC1918 IPv4 interface") }

	// Hold all three ephemeral sockets until their addresses are chosen.
	// runWithIngress then binds them normally; no production access rules
	// are altered. Only the test host's own source IP is accepted.
	var reserved []net.Listener
	defer func(){for _,l:=range reserved {l.Close()}}()
	reserve := func(host string) string {
		t.Helper()
		l, e := net.Listen("tcp4", net.JoinHostPort(host,"0"))
		if e != nil { t.Fatal(e) }
		reserved = append(reserved,l)
		return l.Addr().String()
	}
	localAddr, lanAddr, deviceAddr := reserve("127.0.0.1"),reserve(ip),reserve(ip)
	for _, l := range reserved { if e:=l.Close();e!=nil {t.Fatal(e)} }
	reserved=nil
	root:=t.TempDir()
	provision, otaDir := filepath.Join(root,"provision"),filepath.Join(root,"ota")
	adminPath, journalPath := filepath.Join(root,"admins.json"),filepath.Join(root,"journal.sqlite3")
	if e:=deviceauth.Initialize(provision,deviceAddr);e!=nil {t.Fatal(e)}
	if e:=adminauth.SetPassword(adminPath,"testadmin","test-admin-password");e!=nil {t.Fatal(e)}
	access,e:=httpapi.ParseLANAccess(lanAddr,ip+"/32")
	if e!=nil {t.Fatal(e)}

	// Create a structurally valid but NOT bootable ESP application fixture.
	// A temporary verifier asserts the exact expected bytes/arguments; real
	// espsecure signatures and flash/boot behavior require real ESP tests.
	image:=make([]byte,2*1024*1024)
	for i:=range image { image[i]=byte(i%251) }
	clear(image[:256])
	image[0],image[1]=0xe9,1
	binary.LittleEndian.PutUint16(image[12:14],9)
	binary.LittleEndian.PutUint32(image[28:32],256)
	binary.LittleEndian.PutUint32(image[32:36],0xabcd5432)
	copy(image[48:80],"1.2.3")
	copy(image[80:112],"luchclock")
	copy(image[144:176],"v5.5.1")
	copy(image[176:208],bytes.Repeat([]byte{0x42},32))
	image[len(image)-4096],image[len(image)-4095]=0xe7,2

	if e=os.Mkdir(otaDir,0700);e!=nil {t.Fatal(e)}
	key,e:=rsa.GenerateKey(rand.Reader,3072)
	if e!=nil {t.Fatal(e)}
	der,e:=x509.MarshalPKIXPublicKey(&key.PublicKey)
	if e!=nil {t.Fatal(e)}
	if e=os.WriteFile(filepath.Join(otaDir,"signing-public.pem"),pem.EncodeToMemory(&pem.Block{Type:"PUBLIC KEY",Bytes:der}),0600);e!=nil {t.Fatal(e)}
	imagePath:=filepath.Join(root,"fixture.bin")
	if e=os.WriteFile(imagePath,image,0600);e!=nil {t.Fatal(e)}
	verifier:=filepath.Join(root,"fixture-verifier")
	// The expected file is a sibling of the test executable, not an
	// environment variable or any user-configurable production verifier.
	script:=`#!/bin/sh
set -eu
[ "$#" -eq 6 ] && [ "$1" = verify-signature ] && [ "$2" = --version ] && [ "$3" = 2 ] && [ "$4" = --keyfile ] && [ -f "$5" ] || exit 1
cmp -s "$(dirname "$0")/fixture.bin" "$6"
`
	if e=os.WriteFile(verifier,[]byte(script),0700);e!=nil {t.Fatal(e)}

	initStore,e:=ota.Open(otaDir)
	if e!=nil {t.Fatal(e)}
	release,e:=initStore.ImportChannel(ctx,imagePath,verifier,ota.Test)
	closeErr:=initStore.Close()
	if e!=nil || closeErr!=nil {t.Fatalf("import fixture: %v / %v",e,closeErr)}
	if release.SHA256!=otaTestDigest(image) || release.Size!=int64(len(image)) {t.Fatal("imported release does not match fixture")}
	t.Log("PASS isolated import and release SHA-256")

	// Use independent HTTP/1.1 connections and per-device enrollment tokens.
	type clientDevice struct {
		id, token, boot, session, firmware, elf string
		seq uint64
		client *http.Client
	}
	var controllers [4]*clientDevice
	var allClients []*http.Client
	defer func(){for _,c:=range allClients {c.CloseIdleConnections()}}()
	var roots *x509.CertPool
	newTLSClient:=func() *http.Client {
		c:=&http.Client{Timeout:8*time.Second,Transport:&http.Transport{
			TLSClientConfig:&tls.Config{RootCAs:roots,MinVersion:tls.VersionTLS12,NextProtos:[]string{"http/1.1"}},
			DisableCompression:true,
		}}
		allClients=append(allClients,c)
		return c
	}
	for i:=range controllers {
		id:=fmt.Sprintf("clock-%d",i+1)
		enrollment,e:=deviceauth.LoadEnrollment(filepath.Join(provision,"enrollment",id+".json"),id)
		if e!=nil {t.Fatal(e)}
		if roots==nil {
			roots=x509.NewCertPool()
			if !roots.AppendCertsFromPEM([]byte(enrollment.CA)) {t.Fatal("invalid fixture CA")}
		}
		controllers[i]=&clientDevice{id:id,token:enrollment.Token,boot:fmt.Sprintf("%032x",i+1),firmware:"1.0",elf:strings.Repeat("a",64),client:newTLSClient()}
	}
	// Download has its own connection, separate from telemetry.
	downloader:=newTLSClient()
	jar,e:=cookiejar.New(nil)
	if e!=nil {t.Fatal(e)}
	browser:=&http.Client{Timeout:5*time.Second,Jar:jar,Transport:&http.Transport{}}
	allClients=append(allClients,browser)

	var store *ota.Store
	var stop func()
	defer func(){if stop!=nil {stop()}}()
	start:=func(){
		t.Helper()
		if stop!=nil {t.Fatal("test server already running")}
		ingress,e:=loadDeviceIngress(deviceAddr,ip+"/32",filepath.Join(provision,"runtime"))
		if e!=nil {t.Fatal(e)}
		store,e=ota.Open(otaDir)
		if e!=nil {t.Fatal(e)}
		ingress.updates=store
		manager,e:=loadLANAdmin(&access,adminPath)
		if e!=nil {store.Close();t.Fatal(e)}
		runCtx,runCancel:=context.WithCancel(ctx)
		done:=make(chan error,1)
		go func(){done<-runWithIngress(runCtx,localAddr,journalPath,100,&access,manager,ingress)}()
		stop=func(){
			runCancel()
			select {
			case e:=<-done: if e!=nil {t.Error("isolated server shutdown:",e)}
			case <-time.After(8*time.Second): t.Error("isolated server shutdown timed out")
			}
			for _,c:=range allClients {c.CloseIdleConnections()}
			if e:=store.Close();e!=nil {t.Error(e)}
			stop=nil
		}
		for i:=0;i<100;i++ {
			res,e:=browser.Get("http://"+localAddr+"/healthz")
			if e==nil {res.Body.Close();if res.StatusCode==200 {return}}
			select {
			case e:=<-done:
				runCancel();store.Close();stop=nil;t.Fatalf("isolated server startup: %v",e)
			default:
			}
			time.Sleep(20*time.Millisecond)
		}
		t.Fatal("isolated server did not start")
	}
	start()
	deviceBase,webBase:="https://"+deviceAddr,"http://"+lanAddr
	prefix:=func(d *clientDevice)string{return "/api/v1/controllers/"+d.id}

	request:=func(c *http.Client,method,base,path,token,rangeValue string,body any)(*http.Response,error){
		var reader io.Reader
		if body!=nil {b,e:=json.Marshal(body);if e!=nil {return nil,e};reader=bytes.NewReader(b)}
		req,e:=http.NewRequestWithContext(ctx,method,base+path,reader)
		if e!=nil {return nil,e}
		req.Header.Set("Content-Type","application/json")
		if base==webBase {req.Header.Set("Origin",base);req.Header.Set("X-LuchClock","dashboard")}
		if token!="" {req.Header.Set("Authorization","Bearer "+token)}
		if rangeValue!="" {req.Header.Set("Range",rangeValue)}
		return c.Do(req)
	}
	check:=func(res *http.Response,e error,want int,out any){
		t.Helper()
		if e!=nil {t.Fatal(e)}
		defer res.Body.Close()
		if res.StatusCode!=want {
			data,_:=io.ReadAll(io.LimitReader(res.Body,1024))
			t.Fatalf("%s %s => %d, want %d: %s",res.Request.Method,res.Request.URL.Path,res.StatusCode,want,data)
		}
		if out!=nil {if e=json.NewDecoder(res.Body).Decode(out);e!=nil {t.Fatal(e)}} else {_,_=io.Copy(io.Discard,res.Body)}
	}
	post:=func(d *clientDevice,path string,body any,want int,out any){
		t.Helper();res,e:=request(d.client,"POST",deviceBase,prefix(d)+path,d.token,"",body);check(res,e,want,out)
	}
	hello:=func(d *clientDevice){
		t.Helper()
		var reply deviceproto.HelloReply
		post(d,"/hello",deviceproto.Hello{Version:1,BootID:d.boot,Firmware:d.firmware},200,&reply)
		if !deviceproto.ValidID(reply.SessionID) {t.Fatal("invalid session")}
		d.session=reply.SessionID;d.seq=0
	}
	telemetry:=func(d *clientDevice){
		t.Helper()
		d.seq++
		angle,ok,motor,uptime:=42,true,false,d.seq*200
		var reply deviceproto.Reply
		post(d,"/exchange",deviceproto.Exchange{Version:1,SessionID:d.session,Sequence:d.seq,UptimeMS:&uptime,Telemetry:&deviceproto.Sample{RawAngle:&angle,SensorOK:&ok,MotorActive:&motor}},200,&reply)
		if reply.AckSequence!=d.seq {t.Fatal("telemetry ACK mismatch")}
	}
	makePoll:=func(d *clientDevice,pending string)ota.Poll {
		return ota.Poll{Version:1,Session:d.session,Boot:d.boot,Firmware:d.firmware,ELF:d.elf,Profile:ota.Profile,KeySHA256:release.KeySHA256,SlotBytes:4*1024*1024,SecureVersion:release.SecureVersion,Signed:true,Rollback:true,Ready:true,PendingJob:pending}
	}
	poll:=func(d *clientDevice,pending string)ota.PollReply{
		t.Helper();var reply ota.PollReply
		post(d,"/ota/poll",makePoll(d,pending),200,&reply)
		if reply.Version!=1 {t.Fatal("invalid OTA reply")}
		return reply
	}
	schedule:=func(d *clientDevice)ota.Job{
		t.Helper()
		j,e:=store.Schedule(ctx,d.id,release.SHA256);if e!=nil {t.Fatal(e)}
		if j.State!="queued" {t.Fatal(j.State)}
		return j
	}
	offer:=func(d *clientDevice,j ota.Job,pending string)*ota.Offer{
		t.Helper()
		reply:=poll(d,pending)
		if reply.Job==nil||reply.Job.ID!=j.ID||reply.Job.Release.SHA256!=release.SHA256||
			reply.Job.Path!=prefix(d)+"/ota/jobs/"+j.ID+"/image" {t.Fatalf("unexpected offer %+v",reply)}
		return reply.Job
	}
	report:=func(d *clientDevice,r ota.Report,want int,ack bool)ota.Ack{
		t.Helper()
		// In firmware the logical payload would be durable NVS state;
		// the session alone is refreshed when the server restarts.
		r.Version=1;r.Session=d.session;r.Boot=d.boot;r.Firmware=d.firmware;r.ELF=d.elf
		var a ota.Ack
		if ack {
			post(d,"/ota/report",r,want,&a)
			if a.JobID!=r.JobID||a.Sequence!=r.Sequence||a.State!=r.State {t.Fatalf("bad OTA ACK: %+v",a)}
		} else {post(d,"/ota/report",r,want,nil)}
		return a
	}
	getImage:=func(d *clientDevice,path,rangeValue string,want int,length int64)(*http.Response){
		t.Helper()
		// A previous aborted stream can briefly still own the server's one
		// download slot. Retry only bounded, explicit 503 busy responses.
		for tries:=0;tries<15;tries++ {
			res,e:=request(downloader,"GET",deviceBase,path,d.token,rangeValue,nil)
			if e!=nil {t.Fatal(e)}
			if res.StatusCode==503 {
				res.Body.Close();time.Sleep(40*time.Millisecond);continue
			}
			if res.StatusCode!=want {check(res,nil,want,nil)}
			if res.ContentLength!=length||res.Header.Get("ETag")!=`"`+release.SHA256+`"` {res.Body.Close();t.Fatal("bad image framing")}
			if res.ProtoMajor!=1 || res.TLS==nil || len(res.TLS.VerifiedChains)==0 {res.Body.Close();t.Fatal("not verified TLS/HTTP1")}
			return res
		}
		t.Fatal("OTA stream slot not released")
		return nil
	}
	fullImage:=func(d *clientDevice,path string)[]byte{
		t.Helper();res:=getImage(d,path,"",200,release.Size);defer res.Body.Close()
		body,e:=io.ReadAll(io.LimitReader(res.Body,release.Size+1))
		if e!=nil||int64(len(body))!=release.Size||otaTestDigest(body)!=release.SHA256 {t.Fatalf("bad full download: %v",e)}
		return body
	}
	restart:=func(){
		t.Helper()
		stop()
		start()
	}
	for _,d:=range controllers {hello(d);telemetry(d)}
	a,b,c,d:=controllers[0],controllers[1],controllers[2],controllers[3]
	j:=schedule(a)
	if _,e:=store.Schedule(ctx,b.id,release.SHA256);!errors.Is(e,ota.ErrConflict) {t.Fatalf("parallel job was accepted: %v",e)}
	for _,other:=range controllers[1:] {if r:=poll(other,"");r.Job!=nil {t.Fatal("wrong controller offered a job")}}
	unsafe:=makePoll(a,"");unsafe.Ready=false
	var blocked ota.PollReply
	post(a,"/ota/poll",unsafe,200,&blocked)
	if blocked.Job!=nil||blocked.Blocked!="not_ready" {t.Fatalf("unsafe offer: %+v",blocked)}
	o:=offer(a,j,"")
	// Authentication is checked over the actual socket, including other
	// enrolled clients using their own credentials.
	res,e:=request(a.client,"GET",deviceBase,o.Path,"","",nil);check(res,e,401,nil)
	res,e=request(b.client,"GET",deviceBase,strings.Replace(o.Path,a.id,b.id,1),b.token,"",nil);check(res,e,404,nil)
	res,e=request(b.client,"GET",deviceBase,o.Path,b.token,"",nil);check(res,e,401,nil)
	t.Log("PASS authenticated isolated offer; global single-job gate and readiness")

	// Interrupt the real HTTP response after the first 64 KiB. Keep
	// exchanging telemetry using the four independent controller clients.
	const first=64*1024
	res=getImage(a,o.Path,"",200,release.Size)
	piece:=make([]byte,first)
	if _,e=io.ReadFull(res.Body,piece);e!=nil {res.Body.Close();t.Fatal(e)}
	for _,controller:=range controllers {telemetry(controller)}
	time.Sleep(200*time.Millisecond)
	for _,controller:=range controllers {telemetry(controller)}
	if e=res.Body.Close();e!=nil {t.Fatal(e)}
	if !bytes.Equal(piece,image[:first]) {t.Fatal("first fragment is wrong")}
	partial:=ota.Report{JobID:j.ID,Sequence:1,State:"downloading",Bytes:first}
	report(a,partial,200,false) // intentionally discard application ACK
	oldPoll:=makePoll(a,j.ID)
	restart()
	// Old RAM session is rejected even though the SQLite job survived.
	post(a,"/ota/poll",oldPoll,409,nil)
	for _,controller:=range controllers {hello(controller);telemetry(controller)}
	if resumed:=offer(a,j,j.ID);resumed.AckSequence!=1||resumed.State!="downloading" {t.Fatalf("lost OTA state: %+v",resumed)}
	report(a,partial,200,true)
	mutated:=partial;mutated.Bytes++
	report(a,mutated,409,false)
	t.Log("PASS interrupted HTTP download, telemetry, server restart, duplicate report and changed retry rejection")

	res=getImage(a,o.Path,fmt.Sprintf("bytes=%d-",first),206,release.Size-first)
	expectedRange:=fmt.Sprintf("bytes %d-%d/%d",first,release.Size-1,release.Size)
	if res.Header.Get("Content-Range")!=expectedRange {res.Body.Close();t.Fatal("bad resume Content-Range")}
	tail,e:=io.ReadAll(io.LimitReader(res.Body,release.Size-first+1))
	res.Body.Close()
	if e!=nil||otaTestDigest(append(piece,tail...))!=release.SHA256 {t.Fatalf("resumed SHA-256 mismatch: %v",e)}
	report(a,ota.Report{JobID:j.ID,Sequence:2,State:"verifying",Bytes:release.Size},200,true)
	report(a,ota.Report{JobID:j.ID,Sequence:3,State:"rebooting",Bytes:release.Size},200,true)
	success:=ota.Report{JobID:j.ID,Sequence:4,State:"succeeded",Bytes:release.Size,Confirmed:true,Safe:true}
	report(a,success,409,false) // cannot confirm without the new boot/image
	a.boot=fmt.Sprintf("%032x",101);a.elf=release.ELF;a.firmware=release.Version
	hello(a);telemetry(a)
	report(a,ota.Report{JobID:j.ID,Sequence:4,State:"validating",Bytes:release.Size},200,true)
	success.Sequence=5
	unconfirmed:=success;unconfirmed.Confirmed=false
	report(a,unconfirmed,409,false)
	report(a,success,200,false) // simulate losing the terminal ACK
	restart()
	for _,controller:=range controllers {hello(controller);telemetry(controller)}
	terminal:=poll(a,j.ID)
	if terminal.Job!=nil||terminal.Receipt==nil||terminal.Receipt.Sequence!=5||terminal.Receipt.JobID!=j.ID||terminal.Receipt.State!="succeeded" {t.Fatalf("missing terminal receipt: %+v",terminal)}
	report(a,success,200,true)
	if reply:=poll(a,"");reply.Job!=nil {t.Fatal("completed image offered again")}
	res,e=request(a.client,"GET",deviceBase,o.Path,a.token,"",nil);check(res,e,404,nil)
	t.Log("PASS Range resume, full digest, simulated reboot, confirmation, durable terminal receipt")

	// Simulated failed self-test after activating the new slot: original
	// ELF/firmware and a fresh boot ID are reported, with safe_to_release.
	rollbackJob:=schedule(b)
	bo:=offer(b,rollbackJob,"")
	_ = fullImage(b,bo.Path)
	report(b,ota.Report{JobID:rollbackJob.ID,Sequence:1,State:"verifying",Bytes:release.Size},200,true)
	report(b,ota.Report{JobID:rollbackJob.ID,Sequence:2,State:"rebooting",Bytes:release.Size},200,true)
	oldELF,oldFirmware:=b.elf,b.firmware
	b.boot=fmt.Sprintf("%032x",102);b.elf=release.ELF;b.firmware=release.Version
	hello(b)
	report(b,ota.Report{JobID:rollbackJob.ID,Sequence:3,State:"validating",Bytes:release.Size},200,true)
	b.boot=fmt.Sprintf("%032x",202);b.elf=oldELF;b.firmware=oldFirmware
	hello(b);telemetry(b)
	rollback:=ota.Report{JobID:rollbackJob.ID,Sequence:4,State:"rolled_back",Bytes:release.Size,Code:"selftest_failed"}
	report(b,rollback,409,false)
	rollback.Safe=true
	report(b,rollback,200,true)
	if r:=poll(b,rollbackJob.ID);r.Receipt==nil||r.Receipt.State!="rolled_back" {t.Fatal("missing rollback receipt")}
	t.Log("PASS simulated self-test failure, rollback and safe-release gate")

	// Corrupt the fixture in the simulated device buffer, never in the
	// production or test server store. A bad digest must not be activated.
	badJob:=schedule(c)
	co:=offer(c,badJob,"")
	badBytes:=fullImage(c,co.Path);badBytes[len(badBytes)/2]^=1
	if otaTestDigest(badBytes)==release.SHA256 {t.Fatal("corrupted download passed digest")}
	bad:=ota.Report{JobID:badJob.ID,Sequence:1,State:"failed",Bytes:release.Size,Code:"sha256_mismatch"}
	report(c,bad,409,false)
	bad.Safe=true
	report(c,bad,200,true)
	if r:=poll(c,badJob.ID);r.Receipt==nil||r.Receipt.State!="failed" {t.Fatal("missing failure receipt")}
	fourth:=schedule(d)
	if _,e=store.End(ctx,fourth.ID,false);e!=nil {t.Fatal(e)}
	t.Log("PASS corrupted local image rejected, failed receipt; next controller can be scheduled")

	// Verify persisted results via the actual HTTP administrator endpoint,
	// not only by reading internals; public users must not see OTA history.
	res,e=request(browser,"GET",webBase,"/api/v1/ota","","",nil);check(res,e,401,nil)
	res,e=request(browser,"POST",webBase,"/api/v1/auth/login","","",map[string]string{"username":"testadmin","password":"test-admin-password"});check(res,e,200,nil)
	var state ota.Status
	res,e=request(browser,"GET",webBase,"/api/v1/ota","","",nil);check(res,e,200,&state)
	if !state.Enabled||len(state.Releases)!=1||state.Releases[0].SHA256!=release.SHA256||state.Releases[0].Channel!=ota.Test||!state.Releases[0].Protected||len(state.Jobs)!=4 {t.Fatalf("invalid persisted admin snapshot: %+v",state)}
	want:=map[string]string{j.ID:"succeeded",rollbackJob.ID:"rolled_back",badJob.ID:"failed",fourth.ID:"cancelled"}
	sequences:=map[string]uint64{j.ID:5,rollbackJob.ID:4,badJob.ID:1,fourth.ID:0}
	for _,job:=range state.Jobs {
		if want[job.ID]!=job.State||sequences[job.ID]!=job.Sequence {t.Fatalf("unexpected terminal job: %+v",job)}
		delete(want,job.ID)
	}
	if len(want)!=0 {t.Fatal("missing terminal job in UI API")}
	for _,controller:=range controllers {telemetry(controller)}
	var overview struct {Devices []struct{ID string `json:"id"`;Online bool `json:"online"`} `json:"devices"`}
	res,e=request(browser,"GET",webBase,"/api/v1/devices","","",nil);check(res,e,200,&overview)
	if len(overview.Devices)!=4 {t.Fatal("missing telemetry")}
	for _,controller:=range overview.Devices {if !controller.Online {t.Fatalf("%s offline after test",controller.ID)}}
	t.Log("PASS admin-only durable OTA states and all four controllers online")
}

func otaTestDigest(b []byte)string {
	h:=sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
