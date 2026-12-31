package httpapi

import (
 "net/http"
 "net/netip"
 "strings"

 "github.com/Akadza/LuchClock/server/internal/deviceauth"
 "github.com/Akadza/LuchClock/server/internal/deviceproto"
 "github.com/Akadza/LuchClock/server/internal/devices"
 "github.com/Akadza/LuchClock/server/internal/ota"
)

// ControllerHandler exposes exclusively authenticated controller routes on the dedicated
// TLS listener. The IP allowlist is a network boundary, not authentication.
func (a LANAccess) ControllerHandler(registry *devices.Registry, credentials *deviceauth.Credentials, updates ...*ota.Store) http.Handler {
 mux:=http.NewServeMux()
 authorized:=func(w http.ResponseWriter,req *http.Request) bool {
  peer,err:=netip.ParseAddrPort(req.RemoteAddr)
  if err!=nil||!a.allowedPeer(peer.Addr())||!a.allowedHost(req.Host)||req.TLS==nil||
   req.Header.Get("Origin")!=""||req.URL.RawQuery!="" {
   protocolError(w,403,"device_access_denied");return false
  }
  values:=req.Header.Values("Authorization")
  if len(values)!=1||!strings.HasPrefix(values[0],"Bearer ")||
   !credentials.Verify(req.PathValue("id"),strings.TrimPrefix(values[0],"Bearer ")) {
   protocolError(w,401,"device_authentication_required");return false
  }
  return true
 }
 mux.HandleFunc("POST /api/v1/controllers/{id}/hello",func(w http.ResponseWriter,req *http.Request){
  if !authorized(w,req){return}
  var h deviceproto.Hello
  if !readProtocolBody(w,req,&h){return}
  reply,err:=registry.HelloController(req.PathValue("id"),h)
  protocolReply(w,reply,err)
 })
 mux.HandleFunc("POST /api/v1/controllers/{id}/exchange",func(w http.ResponseWriter,req *http.Request){
  if !authorized(w,req){return}
  var x deviceproto.Exchange
  if !readProtocolBody(w,req,&x){return}
  reply,err:=registry.ExchangeController(req.PathValue("id"),x)
  if err==nil && registry.SettingsPending(req.PathValue("id"), x.SessionID) {
   w.Header().Set("X-LuchClock-Settings","1")
  }
  protocolReply(w,reply,err)
 })
 registerControllerSettings(mux,registry,authorized)
 if len(updates)>0 && updates[0]!=nil { registerOTAController(mux,registry,updates[0],authorized) }
 return mux
}
