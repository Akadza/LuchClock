package httpapi

import (
 "context"
 "crypto/rand"
 "crypto/rsa"
 "crypto/x509"
 "encoding/binary"
 "encoding/json"
 "encoding/pem"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "testing"

 "github.com/Akadza/LuchClock/server/internal/adminauth"
 "github.com/Akadza/LuchClock/server/internal/deviceauth"
 "github.com/Akadza/LuchClock/server/internal/devices"
 "github.com/Akadza/LuchClock/server/internal/ota"
)
func TestOTARouteAuthenticationAndRange(t *testing.T){
 const host="192.168.3.86:8443"
 dir:=filepath.Join(t.TempDir(),"provision");if e:=deviceauth.Initialize(dir,host);e!=nil{t.Fatal(e)}
 creds,e:=deviceauth.Load(filepath.Join(dir,"runtime","devices.json"));if e!=nil{t.Fatal(e)}
 enrollment,e:=deviceauth.LoadEnrollment(filepath.Join(dir,"enrollment","clock-1.json"),"clock-1");if e!=nil{t.Fatal(e)}
 access,e:=ParseLANAccess(host,"192.168.3.0/24");if e!=nil{t.Fatal(e)}
 reg:=devices.NewRegistry();defer reg.Journals().Close()
 storeDir:=filepath.Join(t.TempDir(),"ota");s,e:=ota.Open(storeDir);if e!=nil{t.Fatal(e)};defer s.Close()
 // Synthetic image/verification boundary for transport tests, not a real release.
 k,e:=rsa.GenerateKey(rand.Reader,3072);if e!=nil{t.Fatal(e)};der,e:=x509.MarshalPKIXPublicKey(&k.PublicKey);if e!=nil{t.Fatal(e)}
 if e=os.WriteFile(filepath.Join(storeDir,"signing-public.pem"),pem.EncodeToMemory(&pem.Block{Type:"PUBLIC KEY",Bytes:der}),0600);e!=nil{t.Fatal(e)}
 image:=make([]byte,8192);image[0]=0xe9;image[1]=1;binary.LittleEndian.PutUint16(image[12:14],9);binary.LittleEndian.PutUint32(image[28:32],256);binary.LittleEndian.PutUint32(image[32:36],0xabcd5432)
 copy(image[48:80],"1.1");copy(image[80:112],"luchclock");copy(image[144:176],"v5.5");image[176]=1;image[4096]=0xe7;image[4097]=2
 path:=filepath.Join(t.TempDir(),"app.bin");if e=os.WriteFile(path,image,0600);e!=nil{t.Fatal(e)}
 verifier:=filepath.Join(t.TempDir(),"verify");if e=os.WriteFile(verifier,[]byte("#!/bin/sh\nexit 0\n"),0700);e!=nil{t.Fatal(e)}
 release,e:=s.Import(context.Background(),path,verifier);if e!=nil{t.Fatal(e)}
 job,e:=s.Schedule(context.Background(),"clock-1",release.SHA256);if e!=nil{t.Fatal(e)}
 h:=access.ControllerHandler(reg,creds,s)
 request:=func(method,path,body,token,rangeValue string)*httptest.ResponseRecorder{
  r:=httptest.NewRequest(method,"https://"+host+path,strings.NewReader(body));r.RemoteAddr="192.168.3.90:12345";r.Header.Set("Authorization","Bearer "+token);r.Header.Set("Content-Type","application/json");if rangeValue!=""{r.Header.Set("Range",rangeValue)}
  w:=httptest.NewRecorder();h.ServeHTTP(w,r);return w
 }
 prefix:="/api/v1/controllers/clock-1"
 const boot="0123456789abcdef0123456789abcdef"
 w:=request("POST",prefix+"/hello",`{"protocol_version":1,"boot_id":"`+boot+`","firmware_version":"1.0"}`,enrollment.Token,"")
 if w.Code!=200{t.Fatal(w.Code,w.Body.String())}
 var hello struct{Session string `json:"session_id"`};if e=json.Unmarshal(w.Body.Bytes(),&hello);e!=nil{t.Fatal(e)}
 poll:=ota.Poll{Version:1,Session:hello.Session,Boot:boot,Firmware:"1.0",ELF:strings.Repeat("a",64),Profile:ota.Profile,KeySHA256:release.KeySHA256,SlotBytes:4*1024*1024,Signed:true,Rollback:true,Ready:true}
 raw,e:=json.Marshal(poll);if e!=nil{t.Fatal(e)}
 if w=request("POST",prefix+"/ota/poll",string(raw),"","");w.Code!=401{t.Fatal("unauthenticated poll",w.Code)}
 if w=request("POST",prefix+"/ota/poll",string(raw),enrollment.Token,"");w.Code!=200||!strings.Contains(w.Body.String(),job.ID){t.Fatal("offer",w.Code,w.Body.String())}
 path=prefix+"/ota/jobs/"+job.ID+"/image"
 for _,tc:=range []struct{method,path,token,rangeValue string;code,length int}{
  {"GET",path,enrollment.Token,"bytes=0-4095",206,4096},
  {"GET",path,enrollment.Token,"bytes=8192-",416,-1},
  {"GET",path,enrollment.Token,"bytes=0-1,4-5",400,-1},
  {"HEAD",path,enrollment.Token,"",200,0},
  {"GET",path,enrollment.Token,"",200,8192},
  {"GET",path,"","",401,-1},
  {"GET",strings.Replace(path,"clock-1","clock-2",1),enrollment.Token,"",401,-1},
 }{
  w=request(tc.method,tc.path,"",tc.token,tc.rangeValue)
  if w.Code!=tc.code||(tc.length>=0&&w.Body.Len()!=tc.length){t.Fatalf("%+v => %d (%d bytes)",tc,w.Code,w.Body.Len())}
  if tc.code==206&&(w.Header().Get("Content-Range")!="bytes 0-4095/8192"||w.Header().Get("Content-Length")!="4096"){t.Fatal("invalid range framing")}
 }
 // Browser OTA metadata is private even though ordinary clock telemetry is public.
 admins:=filepath.Join(t.TempDir(),"admins.json")
 if e=adminauth.SetPassword(admins,"operator","strong-test-password");e!=nil{t.Fatal(e)}
 users,e:=adminauth.Load(admins);if e!=nil{t.Fatal(e)}
 manager:=adminauth.New(users)
 session,e:=manager.Login("192.168.3.90","operator","strong-test-password");if e!=nil{t.Fatal(e)}
 lan,e:=ParseLANAccess("192.168.3.86:80","192.168.3.0/24");if e!=nil{t.Fatal(e)}
 dashboard:=lan.AdminHandler(reg,manager,s)
 view:=func(h http.Handler,method,route,cookie string)*httptest.ResponseRecorder{
  r:=httptest.NewRequest(method,"http://192.168.3.86"+route,nil);r.RemoteAddr="192.168.3.90:12345"
  if cookie!=""{r.AddCookie(&http.Cookie{Name:sessionCookie,Value:cookie})}
  result:=httptest.NewRecorder();h.ServeHTTP(result,r);return result
 }
 for _,route:=range []string{"/ota","/api/v1/ota","/assets/ota.js","/%6fta","/api/v1/%6fta"}{
  for _,method:=range []string{"GET","HEAD"}{
   for _,cookie:=range []string{"","invalid"}{
    w=view(dashboard,method,route,cookie)
    if w.Code!=401||strings.Contains(w.Body.String(),job.ID)||w.Header().Get("Cache-Control")!="no-store"{t.Fatalf("private route leaked: %s %s => %d",method,route,w.Code)}
   }
   if w=view(dashboard,method,route,session);w.Code!=200{t.Fatalf("admin route denied: %s %s => %d",method,route,w.Code)}
  }
 }
 // Direct visit and in-app navigation share one branded dashboard shell.
 page:=view(dashboard,"GET","/ota",session)
 home:=view(dashboard,"GET","/",session)
 if page.Body.String()!=home.Body.String() || !strings.Contains(page.Body.String(),`id="ota-view"`) || !strings.Contains(page.Body.String(),`data-auth="admin"`){t.Fatal("OTA did not reuse dashboard shell")}
 if strings.Contains(home.Body.String(),job.ID){t.Fatal("private job leaked through public shell")}
 if w=view(dashboard,"GET","/api/v1/ota",session);!strings.Contains(w.Body.String(),job.ID){t.Fatal("admin status unavailable")}
 if w=view(dashboard,"GET","/api/v1/devices","");w.Code!=200{t.Fatal("public telemetry denied")}
 if w=view(dashboard,"GET",path,session);w.Code==200{t.Fatal("firmware leaked to dashboard")}
 // No alternate listener exposes browser OTA, even with a valid admin cookie.
 for _,local:=range []http.Handler{DeviceReadOnlyLocalHandler(reg),ReadOnlyLocalHandler(reg),HandlerForRegistry(reg)}{
  for _,route:=range []string{"/ota","/api/v1/ota","/assets/ota.js",path}{
   if w=view(local,"GET",route,session);w.Code!=404{t.Fatalf("local exposure: %s => %d",route,w.Code)}
  }
 }
 for _,route:=range []string{"/ota","/api/v1/ota","/assets/ota.js"}{
  if w=request("GET",route,"",enrollment.Token,"");w.Code!=404{t.Fatalf("browser OTA exposed to controller listener: %s => %d",route,w.Code)}
 }
 manager.Logout(session)
 for _,route:=range []string{"/ota","/api/v1/ota","/assets/ota.js"}{
  if w=view(dashboard,"GET",route,session);w.Code!=401{t.Fatal("revoked session still reads OTA",route,w.Code)}
 }
}
