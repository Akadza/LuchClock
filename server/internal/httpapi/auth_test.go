package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Akadza/LuchClock/server/internal/adminauth"
	"github.com/Akadza/LuchClock/server/internal/devices"
)

func TestHTTPViewerAndAdministrator(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"admins.json")
	if err:=adminauth.SetPassword(path,"operator1","strong-test-password");err!=nil { t.Fatal(err) }
	if err:=adminauth.SetPassword(path,"operator2","another-test-password");err!=nil { t.Fatal(err) }
	creds,err:=adminauth.Load(path)
	if err!=nil { t.Fatal(err) }
	manager:=adminauth.New(creds)
	access,err:=ParseLANAccess("192.168.42.10:80","192.168.42.0/24")
	if err!=nil { t.Fatal(err) }
	reg:=devices.NewRegistry()
	defer reg.Journals().Close()
	h:=access.AdminHandler(reg,manager)
	const origin="http://192.168.42.10"
	const limits=`{"version":1,"limits":{"server":120,"clock-1":100,"clock-2":100,"clock-3":100,"clock-4":100}}`
	request:=func(method,path,body,cookie,reqOrigin string) *httptest.ResponseRecorder {
		t.Helper()
		req:=httptest.NewRequest(method,origin+path,strings.NewReader(body))
		req.RemoteAddr="192.168.42.20:12345"
		req.Header.Set("Content-Type","application/json")
		req.Header.Set("Origin",reqOrigin)
		req.Header.Set("X-LuchClock","dashboard")
		if cookie!="" { req.AddCookie(&http.Cookie{Name:sessionCookie,Value:cookie}) }
		rec:=httptest.NewRecorder()
		h.ServeHTTP(rec,req)
		return rec
	}
	const limitPath="/api/v1/journals/limits"
	const login="/api/v1/auth/login"
	const valid=`{"username":"operator1","password":"strong-test-password"}`
	page:=request("GET","/","","",origin)
	if page.Code!=200 || !strings.Contains(page.Body.String(),`data-auth="admin"`) { t.Fatal("viewer cannot view dashboard") }
	for _, route := range []string{"/?login=admin", "/?login=limits", "/devices/clock-1?login=admin"} {
		login := request("GET",route,"","",origin)
		if login.Code != 200 || !strings.Contains(login.Body.String(),`<dialog open id="auth-dialog"`) ||
			!strings.Contains(login.Body.String(),`autocomplete="current-password"`) {
			t.Fatal("HTTP sign-in form not rendered visibly",route,login.Code)
		}
	}
	if strings.Contains(page.Body.String(),`<dialog open id="auth-dialog"`) {
		t.Fatal("unsolicited sign-in form")
	}

	if got:=request("GET",limitPath,"","",origin).Code;got!=200 { t.Fatal("viewer cannot read limits",got) }
	if got:=request("PUT",limitPath,limits,"",origin).Code;got!=401 { t.Fatal("anonymous write",got) }
	if got:=request("POST",login,valid,"","http://evil.example").Code;got!=403 { t.Fatal("cross-origin login",got) }
	if got:=request("POST",login,`{"username":"operator1","password":"wrong"}`,"",origin).Code;got!=401 { t.Fatal("wrong password accepted",got) }
	res:=request("POST",login,valid,"",origin)
	if res.Code!=200 { t.Fatal("login",res.Code,res.Body.String()) }
	cookies:=res.Result().Cookies()
	if len(cookies)!=1 || cookies[0].Name!=sessionCookie || cookies[0].Secure || !cookies[0].HttpOnly ||
		cookies[0].Path!="/" || cookies[0].Domain!="" || cookies[0].SameSite!=http.SameSiteStrictMode { t.Fatal("incorrect HTTP session cookie attributes",cookies) }
	cookie:=cookies[0].Value
	if got:=request("PUT",limitPath,limits,cookie,"http://evil.example").Code;got!=403 { t.Fatal("CSRF",got) }
	if got:=request("PUT",limitPath,limits,cookie,origin).Code;got!=200 { t.Fatal("admin write",got) }
	event:=request("GET","/api/v1/server/events","","",origin)
	if !strings.Contains(event.Body.String(),"operator1") { t.Fatal("actor missing from audit") }
	status:=request("GET","/api/v1/auth/session","",cookie,origin)
	var state authStatus
	if json.Unmarshal(status.Body.Bytes(),&state)!=nil || !state.Authenticated || state.Username!="operator1" { t.Fatal("session status") }
	if got:=request("POST","/api/v1/simulator/clock-1/telemetry",`{"raw_angle":42}`,cookie,origin).Code;got!=404 { t.Fatal("simulation exposed",got) }
	if got:=request("POST","/api/v1/auth/logout","{}",cookie,origin).Code;got!=200 { t.Fatal("logout",got) }
	if got:=request("PUT",limitPath,limits,cookie,origin).Code;got!=401 { t.Fatal("replayed revoked cookie",got) }
	second:=request("POST",login,`{"username":"operator2","password":"another-test-password"}`,"",origin)
	if second.Code!=200 { t.Fatal("second administrator cannot sign in",second.Code) }
	secondToken:=second.Result().Cookies()[0].Value
	if secondToken==cookie { t.Fatal("administrator sessions must be distinct") }
	if got:=request("GET","/api/v1/auth/session","",secondToken,origin); !strings.Contains(got.Body.String(), "operator2") { t.Fatal("second session status") }
	if got:=request("GET","/pki/ca.crl","","",origin).Code;got!=404 { t.Fatal("legacy CRL route still exists",got) }
	loop:=ReadOnlyLocalHandler(reg)
	req:=httptest.NewRequest("PUT","http://127.0.0.1:8080"+limitPath,strings.NewReader(limits))
	req.Header.Set("Origin","http://127.0.0.1:8080")
	req.Header.Set("X-LuchClock","dashboard")
	req.Header.Set("Content-Type","application/json")
	r:=httptest.NewRecorder();loop.ServeHTTP(r,req)
	if r.Code!=403 { t.Fatal("plaintext local write bypass",r.Code) }
}
