package ota

import (
 "context"
 "crypto/rand"
 "crypto/rsa"
 "crypto/x509"
 "encoding/binary"
 "encoding/pem"
 "errors"
 "os"
 "path/filepath"
 "strings"
 "testing"
)
const boot1="11111111111111111111111111111111"
const boot2="22222222222222222222222222222222"
const session="33333333333333333333333333333333"
const oldELF="aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
func fakeImage()[]byte{
 b:=make([]byte,8192);b[0]=0xe9;b[1]=1;binary.LittleEndian.PutUint16(b[12:14],9)
 binary.LittleEndian.PutUint32(b[28:32],256)
 binary.LittleEndian.PutUint32(b[32:36],0xabcd5432)
 copy(b[48:80],"1.2.3");copy(b[80:112],"luchclock");copy(b[144:176],"v5.5.1");b[176]=0x23
 b[4096]=0xe7;b[4097]=2;return b
}
func fixture(t *testing.T)(*Store,Release,string){
 t.Helper();dir:=filepath.Join(t.TempDir(),"ota");s,e:=Open(dir);if e!=nil{t.Fatal(e)}
 t.Cleanup(func(){s.Close()})
 k,e:=rsa.GenerateKey(rand.Reader,3072);if e!=nil{t.Fatal(e)}
 der,e:=x509.MarshalPKIXPublicKey(&k.PublicKey);if e!=nil{t.Fatal(e)}
 if e=os.WriteFile(filepath.Join(dir,"signing-public.pem"),pem.EncodeToMemory(&pem.Block{Type:"PUBLIC KEY",Bytes:der}),0600);e!=nil{t.Fatal(e)}
 image:=filepath.Join(t.TempDir(),"app.bin");if e=os.WriteFile(image,fakeImage(),0600);e!=nil{t.Fatal(e)}
 // Only the subprocess boundary is mocked here: this is not a real signed
 // ESP image. Real espsecure verification is a hardware/release acceptance test.
 verifier:=filepath.Join(t.TempDir(),"verify");if e=os.WriteFile(verifier,[]byte("#!/bin/sh\n[ \"$1\" = verify-signature ] && [ \"$2\" = --version ] && [ \"$3\" = 2 ] && [ \"$4\" = --keyfile ] && [ -f \"$5\" ] && [ -f \"$6\" ]\n"),0700);e!=nil{t.Fatal(e)}
 r,e:=s.Import(context.Background(),image,verifier);if e!=nil{t.Fatal(e)}
 return s,r,dir
}
func poll(r Release)Poll{return Poll{Version:Version,Session:session,Boot:boot1,Firmware:"1.0",ELF:oldELF,Profile:Profile,KeySHA256:r.KeySHA256,SlotBytes:4*1024*1024,SecureVersion:r.SecureVersion,Signed:true,Rollback:true,Ready:true}}
func TestLifecycleAndRestart(t *testing.T){
 ctx:=context.Background();s,r,dir:=fixture(t)
 j,e:=s.Schedule(ctx,"clock-1",r.SHA256);if e!=nil{t.Fatal(e)}
 if _,e=s.Schedule(ctx,"clock-2",r.SHA256);!errors.Is(e,ErrConflict){t.Fatalf("parallel schedule: %v",e)}
 p:=poll(r);p.Ready=false
 o,e:=s.Poll(ctx,"clock-1",p);if e!=nil||o.Job!=nil||o.Blocked!="not_ready"{t.Fatalf("unsafe offer: %+v %v",o,e)}
 p.Ready=true;p.SlotBytes=4096
 o,e=s.Poll(ctx,"clock-1",p);if e!=nil||o.Job!=nil||o.Blocked!="slot_too_small"{t.Fatalf("size gate: %+v %v",o,e)}
 p.SlotBytes=4*1024*1024
 o,e=s.Poll(ctx,"clock-2",p);if e!=nil||o.Job!=nil{t.Fatalf("wrong controller: %+v %v",o,e)}
 o,e=s.Poll(ctx,"clock-1",p);if e!=nil||o.Job==nil||o.Job.ID!=j.ID{t.Fatalf("offer: %+v %v",o,e)}
 if _,e=s.End(ctx,j.ID,false);!errors.Is(e,ErrConflict){t.Fatal("cancelled offered job")}
 if f,_,e:=s.OpenImage(ctx,"clock-2",j.ID);!errors.Is(e,ErrMissing){if f!=nil{f.Close()};t.Fatal("cross-device download")}
 f,_,e:=s.OpenImage(ctx,"clock-1",j.ID);if e!=nil{t.Fatal(e)};f.Close()
 report:=Report{Version:Version,Session:session,JobID:j.ID,Sequence:1,Boot:boot1,Firmware:"1.0",ELF:oldELF,State:"downloading",Bytes:4096}
 a,e:=s.Report(ctx,"clock-1",report);if e!=nil||a.Sequence!=1{t.Fatalf("report: %+v %v",a,e)}
 if e=s.Close();e!=nil{t.Fatal(e)}
 s,e=Open(dir);if e!=nil{t.Fatal(e)};defer s.Close()
 report.Session=boot2
 if _,e=s.Report(ctx,"clock-1",report);e!=nil{t.Fatal("retry after restart",e)}
 changed:=report;changed.Bytes=4097;if _,e=s.Report(ctx,"clock-1",changed);!errors.Is(e,ErrConflict){t.Fatal("changed retry")}
 report.Sequence=2;report.State="succeeded";report.Bytes=r.Size;report.ELF=r.ELF;report.Firmware=r.Version;report.Confirmed=true;report.Safe=true
 if _,e=s.Report(ctx,"clock-1",report);!errors.Is(e,ErrConflict){t.Fatal("success without reboot")}
 report.Boot=boot2;report.Confirmed=false
 if _,e=s.Report(ctx,"clock-1",report);!errors.Is(e,ErrConflict){t.Fatal("success without app confirmation")}
 report.Confirmed=true
 if a,e=s.Report(ctx,"clock-1",report);e!=nil||a.State!="succeeded"{t.Fatalf("success: %+v %v",a,e)}
 if _,e=s.Report(ctx,"clock-1",report);e!=nil{t.Fatal("lost success ACK",e)}
 if _,e=s.Schedule(ctx,"clock-2",r.SHA256);e!=nil{t.Fatal("next controller",e)}
 p.PendingJob=j.ID;p.Boot=boot2;p.ELF=r.ELF;p.Firmware=r.Version
 o,e=s.Poll(ctx,"clock-1",p);if e!=nil||o.Receipt==nil||o.Receipt.State!="succeeded"||o.Receipt.Sequence!=2||o.Job!=nil{t.Fatalf("durable terminal receipt: %+v %v",o,e)}
 p.PendingJob=boot1
 o,e=s.Poll(ctx,"clock-1",p);if e!=nil||o.Job!=nil||o.Blocked!="local_job_unknown"{t.Fatalf("unknown local job: %+v %v",o,e)}
}
func TestRollbackAndUncertainJob(t *testing.T){
 ctx:=context.Background();s,r,_:=fixture(t);j,e:=s.Schedule(ctx,"clock-4",r.SHA256);if e!=nil{t.Fatal(e)}
 if _,e=s.Poll(ctx,"clock-4",poll(r));e!=nil{t.Fatal(e)}
 p:=Report{Version:Version,Session:session,JobID:j.ID,Sequence:1,Boot:boot2,Firmware:"1.0",ELF:oldELF,State:"rolled_back",Code:"selftest_failed"}
 if _,e=s.Report(ctx,"clock-4",p);!errors.Is(e,ErrConflict){t.Fatal("unsafe rollback accepted")}
 p.Safe=true
 if _,e=s.Report(ctx,"clock-4",p);e!=nil{t.Fatal(e)}
 next,e:=s.Schedule(ctx,"clock-1",r.SHA256);if e!=nil{t.Fatal(e)}
 if _,e=s.End(ctx,next.ID,false);e!=nil{t.Fatal(e)}
}
func TestImageValidationAndVerifierFailure(t *testing.T){
 b:=fakeImage();if r,e:=inspectImage(b);e!=nil||r.Version!="1.2.3"||r.ELF!= "23"+strings.Repeat("0",62){t.Fatalf("metadata %+v %v",r,e)}
 b[12]=0;if _,e:=inspectImage(b);e==nil{t.Fatal("wrong chip")}
 s,_,_:=fixture(t);path:=filepath.Join(t.TempDir(),"bad.bin");if e:=os.WriteFile(path,fakeImage(),0600);e!=nil{t.Fatal(e)}
 verifier:=filepath.Join(t.TempDir(),"reject");if e:=os.WriteFile(verifier,[]byte("#!/bin/sh\nexit 1\n"),0700);e!=nil{t.Fatal(e)}
 if _,e:=s.Import(context.Background(),path,verifier);e==nil{t.Fatal("invalid signature accepted")}
}
