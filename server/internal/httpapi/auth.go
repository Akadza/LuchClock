package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/netip"
 "strings"
	"time"

	"github.com/Akadza/LuchClock/server/internal/adminauth"
 "github.com/Akadza/LuchClock/server/internal/ota"
)

const sessionCookie = "luchclock_http_session"

type adminContextKey struct{}

func adminUser(req *http.Request) string {
	user, _ := req.Context().Value(adminContextKey{}).(string)
	return user
}
func token(req *http.Request) string {
	c, err := req.Cookie(sessionCookie)
	if err != nil { return "" }
	return c.Value
}
type authStatus struct {
	Authenticated bool `json:"authenticated"`
	Username string `json:"username,omitempty"`
}

func setSession(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:sessionCookie, Value:value, Path:"/", HttpOnly:true,
		SameSite:http.SameSiteStrictMode, MaxAge:maxAge,
	})
}

// requireAdministrator uses the existing RAM-backed session manager. Install
// this guard on private routes themselves, not on a raw URL path comparison.
func requireAdministrator(manager *adminauth.Manager, next http.Handler, renew bool) http.HandlerFunc {
 return func(w http.ResponseWriter,req *http.Request) {
  w.Header().Set("Cache-Control","no-store")
  if manager==nil { http.Error(w,"administrator credentials unavailable",503);return }
  lookup:=manager.Check
  if renew { lookup=manager.User }
  user,ok:=lookup(token(req))
  if !ok { http.Error(w,"administrator sign-in required",401);return }
  next.ServeHTTP(w,req.WithContext(context.WithValue(req.Context(),adminContextKey{},user)))
 }
}

// LAN viewers can read public monitoring without signing in. Mutations and
// private read routes require an administrator.
// HTTP does not protect the password or session cookie in transit; HttpOnly and
// SameSite protect against other classes of browser attacks, not interception.
func adminDashboard(h http.Handler, manager *adminauth.Manager, updates ...*ota.Store) http.Handler {
 // Private read routes are mounted exclusively inside the administrator
 // dashboard. Neither the loopback nor the controller listener gets them.
 var store *ota.Store
 if len(updates)>0 { store=updates[0] }
 routes:=http.NewServeMux()
 routes.Handle("/",h)
 routes.Handle("GET /api/v1/devices/{id}/settings", requireAdministrator(manager,h,true))
 registerOTAStatus(routes,store,h,func(next http.HandlerFunc) http.HandlerFunc {
  return requireAdministrator(manager,next,false)
 })
 protected:=requireAdministrator(manager,routes,true)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if manager == nil {
			http.Error(w, "administrator credentials unavailable", http.StatusServiceUnavailable)
			return
		}
		switch req.URL.Path {
		case "/api/v1/auth/session":
			if req.Method != http.MethodGet { w.Header().Set("Allow","GET"); http.Error(w,"method not allowed",405); return }
			user,ok:=manager.User(token(req))
			respondJSON(w,authStatus{Authenticated:ok,Username:user})
			return
		case "/api/v1/auth/login":
			if req.Method != http.MethodPost { w.Header().Set("Allow","POST"); http.Error(w,"method not allowed",405); return }
			if !sameOriginDashboard(req) { http.Error(w,"same-origin dashboard required",403); return }
			media,_,err:=mime.ParseMediaType(req.Header.Get("Content-Type"))
			if err!=nil || media!="application/json" { http.Error(w,"expected application/json",415); return }
			var body struct{ Username string `json:"username"`; Password string `json:"password"` }
			d:=json.NewDecoder(http.MaxBytesReader(w,req.Body,2048))
			d.DisallowUnknownFields()
			if err:=d.Decode(&body);err!=nil || d.Decode(new(any))!=io.EOF {
				http.Error(w,"invalid login request",400);return
			}
			peer,err:=netip.ParseAddrPort(req.RemoteAddr)
			if err!=nil { http.Error(w,"invalid client",403);return }
			value,err:=manager.Login(peer.Addr().Unmap().String(), body.Username,body.Password)
			if err!=nil {
				w.Header().Set("Cache-Control","no-store")
				switch {
				case errors.Is(err,adminauth.ErrRate):
					w.Header().Set("Retry-After","60");http.Error(w,"too many attempts",429)
				case errors.Is(err,adminauth.ErrDenied):
					http.Error(w,"invalid credentials",401)
				default: http.Error(w,"login unavailable",503)
				}
				return
			}
			manager.Logout(token(req)) // rotate any previous session
			setSession(w,value,int(adminauth.SessionTTL/time.Second))
			respondJSON(w,authStatus{Authenticated:true,Username:body.Username})
			return
		case "/api/v1/auth/logout":
			if req.Method != http.MethodPost { w.Header().Set("Allow","POST"); http.Error(w,"method not allowed",405); return }
			if !sameOriginDashboard(req) { http.Error(w,"same-origin dashboard required",403); return }
			manager.Logout(token(req))
			setSession(w,"",-1)
			respondJSON(w,authStatus{})
			return
		}
		commandRead:=req.Method==http.MethodGet && strings.HasPrefix(req.URL.Path,"/api/v1/devices/") && strings.HasSuffix(req.URL.Path,"/commands")
  if commandRead || (req.Method != http.MethodGet && req.Method != http.MethodHead) {
   if !commandRead && !sameOriginDashboard(req) { http.Error(w,"same-origin dashboard required",403); return }
   protected(w,req)
   return
		}
		routes.ServeHTTP(w,req)
	})
}
