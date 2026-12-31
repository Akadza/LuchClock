package httpapi

import (
 "encoding/json"
 "errors"
 "net/http"
 "strings"
 "time"

 "github.com/Akadza/LuchClock/server/internal/devices"
 "github.com/Akadza/LuchClock/server/internal/ota"
)
func otaReply(w http.ResponseWriter,value any,err error){
 switch{
 case errors.Is(err,ota.ErrInvalid):protocolError(w,400,err.Error())
 case errors.Is(err,ota.ErrMissing):protocolError(w,404,err.Error())
 case errors.Is(err,ota.ErrConflict):protocolError(w,409,err.Error())
 case err!=nil:protocolError(w,503,"ota_unavailable")
 default:w.Header().Set("Content-Type","application/json");w.Header().Set("Cache-Control","no-store");_ = json.NewEncoder(w).Encode(value)
 }
}
func registerOTAController(mux *http.ServeMux,registry *devices.Registry,store *ota.Store,allowed func(http.ResponseWriter,*http.Request)bool){
 const prefix="/api/v1/controllers/{id}/ota"
 mux.HandleFunc("POST "+prefix+"/poll",func(w http.ResponseWriter,r *http.Request){
  if !allowed(w,r){return};var p ota.Poll;if !readProtocolBody(w,r,&p){return}
  id:=r.PathValue("id");if !registry.ControllerSession(id,p.Session,p.Boot,p.Firmware){protocolError(w,409,"session_required");return}
  value,e:=store.Poll(r.Context(),id,p);otaReply(w,value,e)
 })
 mux.HandleFunc("POST "+prefix+"/report",func(w http.ResponseWriter,r *http.Request){
  if !allowed(w,r){return};var p ota.Report;if !readProtocolBody(w,r,&p){return}
  id:=r.PathValue("id");if !registry.ControllerSession(id,p.Session,p.Boot,p.Firmware){protocolError(w,409,"session_required");return}
  value,e:=store.Report(r.Context(),id,p);otaReply(w,value,e)
 })
 // Bound concurrent firmware streams without using the telemetry connection.
 streams:=make(chan struct{},1)
 mux.HandleFunc("GET "+prefix+"/jobs/{job}/image",func(w http.ResponseWriter,r *http.Request){
  if !allowed(w,r){return}
  if len(r.Header.Values("Range"))>1||strings.Contains(r.Header.Get("Range"),","){protocolError(w,400,"single_range_required");return}
  select{case streams<-struct{}{}:defer func(){<-streams}();default: w.Header().Set("Retry-After","1");protocolError(w,503,"ota_download_busy");return}
  f,release,e:=store.OpenImage(r.Context(),r.PathValue("id"),r.PathValue("job"));if e!=nil{otaReply(w,nil,e);return};defer f.Close()
  // Dedicated deadline for bounded slow downloads; ordinary exchanges retain 5s.
  _=http.NewResponseController(w).SetWriteDeadline(time.Now().Add(60*time.Second))
  w.Header().Set("Content-Type","application/octet-stream")
  w.Header().Set("Cache-Control","no-store")
  w.Header().Set("ETag",`"`+release.SHA256+`"`)
  http.ServeContent(w,r,"app.bin",time.Time{},f)
 })
}
func registerOTAStatus(mux *http.ServeMux,store *ota.Store,dashboard http.Handler,protect func(http.HandlerFunc)http.HandlerFunc){
 mux.HandleFunc("GET /api/v1/ota",protect(func(w http.ResponseWriter,r *http.Request){
  if store==nil{otaReply(w,ota.Status{Enabled:false,ProtocolVersion:ota.Version,Releases:[]ota.ReleaseInfo{},Jobs:[]ota.Job{}},nil);return}
  value,e:=store.Status(r.Context());otaReply(w,value,e)
 }))
 registerOTAPage(mux,dashboard,protect)
}
