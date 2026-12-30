package httpapi

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Akadza/LuchClock/server/internal/adminauth"
	"github.com/Akadza/LuchClock/server/internal/devices"
)

func TestSecureViewerAndAdministrator(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"admins.json")
	if err:=adminauth.SetPassword(path,"operator1","strong-test-password");err!=nil { t.Fatal(err) }
	creds,err:=adminauth.Load(path)
	if err!=nil { t.Fatal(err) }
	manager:=adminauth.New(creds)
	access,err:=ParseLANAccess("192.168.42.10:443","192.168.42.0/24")
	if err!=nil { t.Fatal(err) }
	reg:=devices.NewRegistry()
	defer reg.Journals().Close()
	h:=access.SecureHandler(reg,manager)
	const origin="https://192.168.42.10"
	const limits=`{"version":1,"limits":{"server":120,"clock-1":100,"clock-2":100,"clock-3":100,"clock-4":100}}`
	request:=func(method,path,body,cookie,reqOrigin string,secure bool) *httptest.ResponseRecorder {
		t.Helper()
		req:=httptest.NewRequest(method,origin+path,strings.NewReader(body))
		req.RemoteAddr="192.168.42.20:12345"
		if !secure { req.TLS=nil } else { req.TLS=&tls.ConnectionState{} }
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
	page:=request("GET","/","","",origin,true)
	if page.Code!=200 || !strings.Contains(page.Body.String(),`data-auth="admin"`) { t.Fatal("viewer cannot view dashboard") }
	for _, route := range []string{"/?login=admin", "/?login=limits", "/devices/clock-1?login=admin"} {
		login := request("GET",route,"","",origin,true)
		if login.Code != 200 || !strings.Contains(login.Body.String(),`<dialog open id="auth-dialog"`) ||
			!strings.Contains(login.Body.String(),`autocomplete="current-password"`) {
			t.Fatal("HTTPS sign-in form not rendered visibly",route,login.Code)
		}
	}
	if strings.Contains(page.Body.String(),`<dialog open id="auth-dialog"`) {
		t.Fatal("unsolicited sign-in form")
	}

	if got:=request("GET",limitPath,"","",origin,true).Code;got!=200 { t.Fatal("viewer cannot read limits",got) }
	if got:=request("PUT",limitPath,limits,"",origin,true).Code;got!=401 { t.Fatal("anonymous write",got) }
	if got:=request("POST",login,valid,"",origin,false).Code;got!=421 { t.Fatal("plaintext login accepted",got) }
	if got:=request("POST",login,valid,"","https://evil.example",true).Code;got!=403 { t.Fatal("cross-origin login",got) }
	if got:=request("POST",login,`{"username":"operator1","password":"wrong"}`,"",origin,true).Code;got!=401 { t.Fatal("wrong password accepted",got) }
	res:=request("POST",login,valid,"",origin,true)
	if res.Code!=200 { t.Fatal("login",res.Code,res.Body.String()) }
	cookies:=res.Result().Cookies()
	if len(cookies)!=1 || cookies[0].Name!=sessionCookie || !cookies[0].Secure || !cookies[0].HttpOnly ||
		cookies[0].Path!="/" || cookies[0].Domain!="" || cookies[0].SameSite!=http.SameSiteStrictMode { t.Fatal("insecure session cookie",cookies) }
	cookie:=cookies[0].Value
	if got:=request("PUT",limitPath,limits,cookie,"https://evil.example",true).Code;got!=403 { t.Fatal("CSRF",got) }
	if got:=request("PUT",limitPath,limits,cookie,origin,true).Code;got!=200 { t.Fatal("admin write",got) }
	event:=request("GET","/api/v1/server/events","","",origin,true)
	if !strings.Contains(event.Body.String(),"operator1") { t.Fatal("actor missing from audit") }
	status:=request("GET","/api/v1/auth/session","",cookie,origin,true)
	var state authStatus
	if json.Unmarshal(status.Body.Bytes(),&state)!=nil || !state.Authenticated || state.Username!="operator1" { t.Fatal("session status") }
	if got:=request("POST","/api/v1/simulator/clock-1/telemetry",`{"raw_angle":42}`,cookie,origin,true).Code;got!=404 { t.Fatal("simulation exposed",got) }
	if got:=request("POST","/api/v1/auth/logout","{}",cookie,origin,true).Code;got!=200 { t.Fatal("logout",got) }
	if got:=request("PUT",limitPath,limits,cookie,origin,true).Code;got!=401 { t.Fatal("replayed revoked cookie",got) }
	loop:=ReadOnlyLocalHandler(reg)
	req:=httptest.NewRequest("PUT","http://127.0.0.1:8080"+limitPath,strings.NewReader(limits))
	req.Header.Set("Origin","http://127.0.0.1:8080")
	req.Header.Set("X-LuchClock","dashboard")
	req.Header.Set("Content-Type","application/json")
	r:=httptest.NewRecorder();loop.ServeHTTP(r,req)
	if r.Code!=403 { t.Fatal("plaintext local write bypass",r.Code) }
}

func TestHTTPReadOnlyViewer(t *testing.T) {
	access, err := ParseLANAccess("192.168.42.10:80", "192.168.42.0/24,10.22.0.0/24")
	if err != nil { t.Fatal(err) }
	reg := devices.NewRegistry()
	defer reg.Journals().Close()
	h := access.ViewerHandler(reg, "")
	const host = "192.168.42.10"
	for _, tc := range []struct {
		method, path, host, peer string
		code int
	}{
		{"GET", "/", host, "192.168.42.20:1234", 200},
		{"GET", "/?login=admin", host, "192.168.42.20:1234", 200},
		{"GET", "/devices/clock-1", host, "10.22.0.5:1234", 200},
		{"GET", "/api/v1/journals/limits", host, "10.22.0.5:1234", 200},
		{"GET", "/api/v1/auth/session", host, "192.168.42.20:1234", 404},
		{"POST", "/api/v1/auth/login", host, "192.168.42.20:1234", 403},
		{"PUT", "/api/v1/journals/limits", host, "192.168.42.20:1234", 403},
		{"POST", "/api/v1/simulator/clock-1/telemetry", host, "192.168.42.20:1234", 403},
		{"GET", "/", host, "192.168.43.20:1234", 403},
		{"GET", "/", "evil.example", "192.168.42.20:1234", 421},
		{"GET", CRLEndpoint, host, "192.168.42.20:1234", 503},
	} {
		req := httptest.NewRequest(tc.method, "http://"+tc.host+tc.path, nil)
		req.RemoteAddr = tc.peer
		req.Header.Set("Origin", "http://"+host)
		req.Header.Set("X-LuchClock", "dashboard")
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "pretend-admin"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.code { t.Fatalf("%v got %d", tc, rec.Code) }
		if rec.Header().Get("Set-Cookie") != "" || rec.Header().Get("Location") != "" {
			t.Fatal("unexpected session or redirect", rec.Header())
		}
		if strings.HasPrefix(tc.path, "/?") || (tc.path == "/" && rec.Code == 200) {
			body := rec.Body.String()
			if !strings.Contains(body, `data-auth="readonly"`) || strings.Contains(body, `id="auth-form"`) ||
				!strings.Contains(body, `id="limits-open" hidden`) {
				t.Fatal("plaintext page must not offer credentials or edits")
			}
		}
	}
}
