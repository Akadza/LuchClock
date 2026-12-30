package httpapi

import (
 "errors"
 "net/http"
 "time"

 "github.com/Akadza/LuchClock/server/internal/devices"
)

// Only authenticated LAN admins can queue or inspect diagnostic commands.
// There are no command routes on the device listener or loopback dashboard.
func registerCommands(mux *http.ServeMux,r *devices.Registry) {
 mux.HandleFunc("POST /api/v1/devices/{id}/commands",func(w http.ResponseWriter,req *http.Request){
  if adminUser(req)==""||!sameOriginDashboard(req){protocolError(w,403,"administrator_required");return}
  var body struct {
   Kind string `json:"kind"`
   TTL int `json:"ttl_seconds"`
  }
  if !readProtocolBody(w,req,&body){return}
  if body.TTL==0{body.TTL=10}
  if body.TTL<1||body.TTL>60{protocolError(w,400,"invalid_command_ttl");return}
  cmd,err:=r.QueueCommand(req.PathValue("id"),body.Kind,adminUser(req),time.Duration(body.TTL)*time.Second)
  switch {
  case err==nil: respondJSON(w,cmd)
  case errors.Is(err,devices.ErrDeviceOffline),errors.Is(err,devices.ErrCommandBusy):protocolError(w,409,err.Error())
  case errors.Is(err,devices.ErrCommandKind),errors.Is(err,devices.ErrCommandTTL):protocolError(w,400,err.Error())
  default:protocolReply(w,nil,err)
  }
 })
 mux.HandleFunc("GET /api/v1/devices/{id}/commands",func(w http.ResponseWriter,req *http.Request){
  if adminUser(req)==""{protocolError(w,401,"administrator_required");return}
  list,err:=r.Commands(req.PathValue("id"))
  protocolReply(w,list,err)
 })
}
