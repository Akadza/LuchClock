package ota

import (
 "bytes"
 "context"
 "crypto/rand"
 "crypto/rsa"
 "crypto/x509"
 "database/sql"
 "encoding/json"
 "encoding/pem"
 "errors"
 "fmt"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

// Synthetic images exercise storage/rotation, not cryptographic verification.
func addRelease(t *testing.T,s *Store,base Release,n int,channel string) Release {
 t.Helper()
 b:=fakeImage()
 clear(b[48:80])
 copy(b[48:80],fmt.Sprintf("dev-%04d",n))
 b[176]=byte(n);b[177]=byte(n>>8)
 r,e:=inspectImage(b);if e!=nil{t.Fatal(e)}
 r.KeySHA256=base.KeySHA256;r.ImportedAt=time.Now().UTC()
 path:=filepath.Join(t.TempDir(),"app.bin")
 if e=os.WriteFile(path,b,0600);e!=nil{t.Fatal(e)}
 if r,e=s.publish(context.Background(),r,path,channel);e!=nil{t.Fatal(e)}
 return r
}
func fileExists(t *testing.T,s *Store,sha string,want bool){
 t.Helper();_,e:=os.Stat(s.imagePath(sha))
 if want&&e!=nil||!want&&!errors.Is(e,os.ErrNotExist){t.Fatalf("file %s: wanted %v, got %v",sha,want,e)}
}

func TestReleaseRotationAndReceipts(t *testing.T){
 ctx:=context.Background();s,base,dir:=fixture(t)
 // Establish a successful test, then another confirmed version. Both the
 // currently confirmed and previous app must survive rotation.
 first:=addRelease(t,s,base,1,Test)
 second:=addRelease(t,s,base,2,Test)
 third:=addRelease(t,s,base,3,Test)
 retired:=addRelease(t,s,base,4,Test)
 j,e:=s.Schedule(ctx,"clock-4",retired.SHA256);if e!=nil{t.Fatal(e)}
 if _,e=s.End(ctx,j.ID,false);e!=nil{t.Fatal(e)}
 p:=poll(first)
 a,e:=s.Schedule(ctx,"clock-1",first.SHA256);if e!=nil{t.Fatal(e)}
 if _,e=s.Poll(ctx,"clock-1",p);e!=nil{t.Fatal(e)}
 rep:=Report{Version:Version,Session:session,JobID:a.ID,Sequence:1,Boot:boot2,Firmware:first.Version,ELF:first.ELF,State:"succeeded",Bytes:first.Size,Confirmed:true,Safe:true}
 if _,e=s.Report(ctx,"clock-1",rep);e!=nil{t.Fatal(e)}
 a,e=s.Schedule(ctx,"clock-1",second.SHA256);if e!=nil{t.Fatal(e)}
 p.ELF=first.ELF;p.Boot=boot2;p.Firmware=first.Version
 if _,e=s.Poll(ctx,"clock-1",p);e!=nil{t.Fatal(e)}
 rep.JobID=a.ID;rep.Boot=boot1;rep.Firmware=second.Version;rep.ELF=second.ELF;rep.Bytes=second.Size
 if _,e=s.Report(ctx,"clock-1",rep);e!=nil{t.Fatal(e)}
 // Observed running image (including an initial USB-flashed app).
 p.ELF=third.ELF;p.Firmware=third.Version
 if _,e=s.Poll(ctx,"clock-2",p);e!=nil{t.Fatal(e)}
 active:=addRelease(t,s,base,5,Test)
 if _,e=s.Schedule(ctx,"clock-3",active.SHA256);e!=nil{t.Fatal(e)}
 for i:=6;i<=20;i++{addRelease(t,s,base,i,Test)}
 for _,r:=range []Release{base,first,second,third,active}{fileExists(t,s,r.SHA256,true)}
 fileExists(t,s,retired.SHA256,false)
 for _,r:=range []Release{first,second,third,active}{
  if e=s.Retire(ctx,r.SHA256);!errors.Is(e,ErrConflict){t.Fatalf("protected retire %s: %v",r.Version,e)}
 }
 status,e:=s.Status(ctx);if e!=nil{t.Fatal(e)}
 if len(status.Releases)!=15{t.Fatalf("expected 10 recent + 4 protected test + 1 stable, got %d",len(status.Releases))}
 if e=s.Close();e!=nil{t.Fatal(e)}
 s,e=Open(dir);if e!=nil{t.Fatal(e)};defer s.Close()
 p= poll(base);p.PendingJob=j.ID
 out,e:=s.Poll(ctx,"clock-4",p);if e!=nil||out.Receipt==nil||out.Receipt.State!="cancelled"{t.Fatalf("lost receipt after retirement: %+v %v",out,e)}
 history,e:=s.History(ctx,0,2);if e!=nil||len(history.Jobs)!=2||history.NextBefore==0{t.Fatalf("history: %+v %v",history,e)}
 history,e=s.History(ctx,history.NextBefore,100);if e!=nil||len(history.Jobs)!=2||history.NextBefore!=0{t.Fatalf("history next: %+v %v",history,e)}
 versions,e:=s.Versions(ctx,0,100);if e!=nil||len(versions.Versions)!=21{t.Fatalf("versions: %d %v",len(versions.Versions),e)}
 found:=false;for _,r:=range versions.Versions{if r.SHA256==retired.SHA256{found=!r.Available}}
 if !found{t.Fatal("retired version identity lost")}
}

func TestRotationPromotionAndCapacity(t *testing.T){
 ctx:=context.Background();s,base,_:=fixture(t)
 test:=addRelease(t,s,base,1,Test)
 if e:=s.Promote(ctx,test.SHA256);e!=nil{t.Fatal(e)}
 for i:=2;i<=MaxReleases-1;i++{addRelease(t,s,base,i,Stable)}
 b:=fakeImage();clear(b[48:80]);copy(b[48:80],"overflow")
 r,e:=inspectImage(b);if e!=nil{t.Fatal(e)};r.KeySHA256=base.KeySHA256
 path:=filepath.Join(t.TempDir(),"app.bin");if e=os.WriteFile(path,b,0600);e!=nil{t.Fatal(e)}
 if _,e=s.publish(ctx,r,path,Test);e==nil{t.Fatal("over capacity accepted")}
 fileExists(t,s,r.SHA256,false)
 fileExists(t,s,test.SHA256,true)
 if e=s.Retire(ctx,test.SHA256);e!=nil{t.Fatal(e)}
 fileExists(t,s,test.SHA256,false)
 if _,e=s.publish(ctx,r,path,Test);e!=nil{t.Fatal(e)}
 if _,e=s.Schedule(ctx,"clock-1",test.SHA256);!errors.Is(e,ErrMissing){t.Fatalf("retired image scheduled: %v",e)}
 // Reusing a retired version for different bytes is forbidden.
 clear(b[48:80]);copy(b[48:80],test.Version);b[300]=42
 replacement,e:=inspectImage(b);if e!=nil{t.Fatal(e)};replacement.KeySHA256=base.KeySHA256
 replacementPath:=filepath.Join(t.TempDir(),"replacement.bin")
 if e=os.WriteFile(replacementPath,b,0600);e!=nil{t.Fatal(e)}
 if _,e=s.publish(ctx,replacement,replacementPath,Test);e==nil{t.Fatal("version identity reused")}
 // Crash before commit may leave an orphan; cleanup must not touch other files.
 orphan:=strings.Repeat("b",64)
 if e=os.WriteFile(s.imagePath(orphan),b,0600);e!=nil{t.Fatal(e)}
 if e=s.Prune(ctx);e!=nil{t.Fatal(e)}
 fileExists(t,s,orphan,false);fileExists(t,s,r.SHA256,true)
 if _,e=os.Stat(filepath.Join(s.dir,"signing-public.pem"));e!=nil{t.Fatal(e)}
}

func TestMigrateV1AndUnboundedReceiptHistory(t *testing.T){
 ctx:=context.Background();dir:=filepath.Join(t.TempDir(),"ota")
 if e:=os.Mkdir(dir,0700);e!=nil{t.Fatal(e)}
 path:=filepath.Join(dir,"state.sqlite3")
 f,e:=os.OpenFile(path,os.O_CREATE|os.O_RDWR,0600);if e!=nil{t.Fatal(e)};f.Close()
 db,e:=sql.Open("sqlite3",path);if e!=nil{t.Fatal(e)}
 if _,e=db.Exec(schema+"PRAGMA application_id=1280267329; PRAGMA user_version=1;");e!=nil{t.Fatal(e)}
 r,e:=inspectImage(fakeImage());if e!=nil{t.Fatal(e)}
 key,e:=rsa.GenerateKey(rand.Reader,3072);if e!=nil{t.Fatal(e)}
 der,e:=x509.MarshalPKIXPublicKey(&key.PublicKey);if e!=nil{t.Fatal(e)}
 pub:=pem.EncodeToMemory(&pem.Block{Type:"PUBLIC KEY",Bytes:der})
 if e=os.WriteFile(filepath.Join(dir,"signing-public.pem"),pub,0600);e!=nil{t.Fatal(e)}
 r.KeySHA256,e=publicKeyFingerprint(pub);if e!=nil{t.Fatal(e)}
 data,_:=json.Marshal(r)
 if _,e=db.Exec("INSERT INTO release(sha,version,payload) VALUES(?,?,?)",r.SHA256,r.Version,data);e!=nil{t.Fatal(e)}
 if e=os.WriteFile(filepath.Join(dir,r.SHA256+".bin"),fakeImage(),0400);e!=nil{t.Fatal(e)}
 tx,e:=db.Begin();if e!=nil{t.Fatal(e)}
 for i:=1;i<=1001;i++{
  j:=Job{ID:fmt.Sprintf("%032x",i),Device:"clock-1",State:"succeeded",Release:r,OriginalELF:oldELF}
  raw,_:=json.Marshal(j)
  if _,e=tx.Exec("INSERT INTO job(id,device,active,payload) VALUES(?,?,0,?)",j.ID,j.Device,raw);e!=nil{t.Fatal(e)}
 }
 if e=tx.Commit();e!=nil{t.Fatal(e)};db.Close()
 s,e:=Open(dir);if e!=nil{t.Fatal(e)};defer s.Close()
 st,e:=s.Status(ctx);if e!=nil||len(st.Jobs)!=50||len(st.Releases)!=1||st.Releases[0].Channel!=Stable{t.Fatalf("migration: %+v %v",st,e)}
 if e=s.Retire(ctx,r.SHA256);!errors.Is(e,ErrConflict){t.Fatal("migrated current image lost protection",e)}
 p:=poll(r);p.PendingJob=fmt.Sprintf("%032x",1)
 o,e:=s.Poll(ctx,"clock-1",p);if e!=nil||o.Receipt==nil||o.Receipt.State!="succeeded"{t.Fatalf("old receipt: %+v %v",o,e)}
 page,e:=s.History(ctx,0,1000);if e!=nil||len(page.Jobs)!=1000||page.NextBefore==0{t.Fatal("history limit",e)}
 page,e=s.History(ctx,page.NextBefore,1000);if e!=nil||len(page.Jobs)!=1{t.Fatal("history pagination",e)}
 if _,e=s.Schedule(ctx,"clock-2",r.SHA256);e!=nil{t.Fatal("history capacity still blocks scheduling",e)}
 if _,e=s.ImportReader(ctx,bytes.NewReader(make([]byte,MaxImage+1)),"/not-used",Test);e==nil{t.Fatal("oversized stream accepted")}
}
