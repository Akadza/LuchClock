package httpapi

import (
 "crypto/tls"
 "net/http"
 "net/http/httptest"
 "path/filepath"
 "strings"
 "testing"

 "github.com/Akadza/LuchClock/server/internal/deviceauth"
 "github.com/Akadza/LuchClock/server/internal/devices"
)

func TestControllerIngress(t *testing.T) {
 dir:=filepath.Join(t.TempDir(),"provision")
 const host="192.168.3.86:8443"
 if err:=deviceauth.Initialize(dir,host);err!=nil{t.Fatal(err)}
 credentials,err:=deviceauth.Load(filepath.Join(dir,"runtime","devices.json"));if err!=nil{t.Fatal(err)}
 e,err:=deviceauth.LoadEnrollment(filepath.Join(dir,"enrollment","clock-1.json"),"clock-1");if err!=nil{t.Fatal(err)}
 a,err:=ParseLANAccess(host,"192.168.3.0/24");if err!=nil{t.Fatal(err)}
 reg:=devices.NewRegistry();defer reg.Journals().Close()
 handler:=a.ControllerHandler(reg,credentials)
 const good=`{"protocol_version":1,"boot_id":"0123456789abcdef0123456789abcdef","firmware_version":"test/1"}`
 for _,tc:=range []struct{id,peer,token,origin string;secure bool;status int}{
  {"clock-1","192.168.3.91:12345",e.Token,"",true,200},
  {"clock-2","192.168.3.91:12345",e.Token,"",true,401},
  {"clock-1","192.168.3.91:12345","","",true,401},
  {"clock-1","192.168.20.91:12345",e.Token,"",true,403},
  {"clock-1","192.168.3.91:12345",e.Token,"http://evil.example",true,403},
  {"clock-1","192.168.3.91:12345",e.Token,"",false,403},
 }{
  r:=httptest.NewRequest("POST","https://"+host+"/api/v1/controllers/"+tc.id+"/hello",strings.NewReader(good))
  r.RemoteAddr=tc.peer
  if !tc.secure{r.TLS=nil}else{r.TLS=&tls.ConnectionState{}}
  r.Header.Set("Content-Type","application/json")
  r.Header.Set("Origin",tc.origin)
  r.Header.Set("Authorization","Bearer "+tc.token)
  w:=httptest.NewRecorder();handler.ServeHTTP(w,r)
  if w.Code!=tc.status{t.Fatalf("%s: got %d expected %d",tc.id,w.Code,tc.status)}
 }
 for _,route:=range []string{"/","/api/v1/devices","/api/v1/auth/login","/api/v1/simulator/clock-1/hello"}{
  w:=httptest.NewRecorder();handler.ServeHTTP(w,httptest.NewRequest(http.MethodGet,"https://"+host+route,nil))
  if w.Code==200{t.Fatal("unexpected dashboard on device listener")}
 }
}
