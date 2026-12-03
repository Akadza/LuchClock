#include "async_http_probe.h"

#if HTTP_ASYNC_PROBE
#include <ESP8266WiFi.h>
#include <cstring>
#if HTTP_ASYNC_WS_PROBE
#include <new>
#endif
#include "async_tcp_trace.h"

namespace {
inline void traceReject(async_trace::Kind kind, AsyncWebServerRequest* request) {
#if HTTP_ASYNC_TRACE
  async_trace::reject(kind,request->client()->remotePort());
#else
  (void)kind;
  (void)request;
#endif
}
}

void AsyncHttpProbeServer::begin(Dispatch dispatch) {
  dispatch_=dispatch;
#if HTTP_ASYNC_WS_PROBE
  beginWs();
#endif
  // No POST handlers. The catch-all sees complete requests only.
  server_.onNotFound([this](AsyncWebServerRequest* request){receive(request);});
#if HTTP_ASYNC_PHY_DETAIL
  async_trace::installPhyCapture();
#endif
  server_.begin();
}

void AsyncHttpProbeServer::receive(AsyncWebServerRequest* request) {
  if(request->method()!=AsyncWebRequestMethod::HTTP_GET || !request->isHTTP() ||
     request->contentLength()!=0 || request->hasHeader("Transfer-Encoding") ||
     request->params()!=0) {
    traceReject(async_trace::Kind::InvalidRequest,request);
    request->abort();
    return;
  }
  static const char* const routes[]={"/","/api/status","/api/events","/api/settings","/api/profiling"};
  const char* path=""; // unknown route -> common 404 handler
  for(const char* route:routes) {
    if(request->url()==route){path=route;break;}
  }
  // pause() disables the library RX timeout for this completed request.
  // The slot owns only a weak reference; its own deadline applies in loop().
  const auto paused=request->pause();
#if HTTP_ASYNC_TRACE
  const bool accepted=slots_.enqueue(paused,path,millis(),request->client()->remotePort());
#else
  const bool accepted=slots_.enqueue(paused,path,millis());
#endif
  if(!accepted) {
    traceReject(async_trace::Kind::SlotRejected,request);
#if HTTP_ASYNC_TRACE
    slots_.inspect(millis(),[request](size_t index,const char* path,bool pending,uint32_t age){
      async_trace::slotSnapshot(request->client()->remotePort(),index,path,pending,age);
    });
#endif
    request->abort();
  }
}

void AsyncHttpProbeServer::handleClient() {
  async_trace::drain();
#if HTTP_ASYNC_WS_PROBE
  wsTurn_=!wsTurn_;
  if(wsTurn_ && handleWs())return;
#endif
  auto work=slots_.next(millis());
  if(!work.request) {
#if HTTP_ASYNC_WS_PROBE
    if(!wsTurn_)handleWs();
#endif
    return;
  }
  if(work.abort) {
    // Request::abort() does nothing after send(); close the TCP client instead.
    // Work keeps the request alive across the synchronous disconnect callback.
    traceReject(async_trace::Kind::Deadline,work.request.get());
    work.request->client()->abort();
    return;
  }
  if(!work.request->isPaused())return;
  active_=work.request.get();
  noStore_=false;
  dispatch_(work.path);
  active_=nullptr;
}

void AsyncHttpProbeServer::sendHeader(const char* name,const char* value) {
  if(strcmp(name,"Cache-Control")==0 && strcmp(value,"no-store")==0)noStore_=true;
}

void AsyncHttpProbeServer::finishResponse(AsyncWebServerResponse* response) {
  if(!response){traceReject(async_trace::Kind::ResponseAllocation,active_);active_->abort();return;}
  if(noStore_)response->addHeader("Cache-Control","no-store");
  active_->send(response);
}

void AsyncHttpProbeServer::send(int code,const char* type,const String& body) {
#if HTTP_ASYNC_WS_PROBE
  if(activeWs_){sendWs(code,body);return;}
#endif
  if(!active_)return;
  // BasicResponse copies the body. These are admission checks, not an OOM guarantee.
  if(body.length()>maxDynamicBody ||
     ESP.getFreeHeap()<body.length()+minFreeHeap ||
     ESP.getMaxFreeBlockSize()<body.length()+1) {
    traceReject(async_trace::Kind::DynamicAdmission,active_);
    active_->abort();
    return;
  }
  finishResponse(active_->beginResponse(code,type,body.c_str()));
}

#if HTTP_ASYNC_WS_PROBE
void AsyncHttpProbeServer::beginWs() {
  ws_=new(std::nothrow) AsyncWebSocket("/api/probe/ws");
  if(!ws_){Serial.println("[WS-PROBE] allocation failed");return;}
  ws_->handleHandshake([this](AsyncWebServerRequest* request){
    if(request->method()!=AsyncWebRequestMethod::HTTP_GET ||
       request->contentLength()!=0 || request->params()!=0 ||
       request->hasHeader("Transfer-Encoding") ||
       ws_->count()>=async_probe::WsSlots::capacity || ESP.getFreeHeap()<16384)return false;
    // Only the same HTTP origin may open the experimental browser socket.
    // Origin is a browser boundary, not authentication of arbitrary clients.
    String origin=F("http://");
    origin+=request->host();
    return request->hasHeader("Origin") && request->header("Origin")==origin;
  });
  ws_->onEvent([this](AsyncWebSocket*,AsyncWebSocketClient* client,AwsEventType event,
                       void* arg,uint8_t* data,size_t len){
    const uint32_t id=client->id();
    if(event==WS_EVT_CONNECT){
      // A handshake can race another pending handshake. Never destroy a
      // client from inside _newClient(); excess clients are trimmed in loop.
      if(!wsSlots_.add(id,millis()))client->client()->setRxTimeout(1);
      else client->client()->setRxTimeout(20);
      return;
    }
    if(event==WS_EVT_DISCONNECT){wsSlots_.remove(id);return;}
    if(event!=WS_EVT_DATA)return;
    const auto* frame=static_cast<const AwsFrameInfo*>(arg);
    const bool complete=frame && frame->final && frame->num==0 &&
                        frame->index==0 && frame->len==len &&
                        frame->opcode==WS_TEXT;
    wsSlots_.request(id,data,len,complete,millis());
  });
  server_.addHandler(ws_);
  Serial.println("[WS-PROBE] /api/probe/ws enabled, max 4 application clients");
}
void AsyncHttpProbeServer::abortWs(uint32_t id) {
  wsSlots_.remove(id);
  if(auto* client=ws_->client(id)){
    // May synchronously destroy client; do not touch it afterwards.
    if(auto* tcp=client->client())tcp->abort();
  }
}
bool AsyncHttpProbeServer::handleWs() {
  if(!ws_)return false;
  const uint32_t now=millis();
  if(uint32_t(now-wsCleanupAt_)>=1000){
    wsCleanupAt_=now;
    ws_->cleanupClients(async_probe::WsSlots::capacity);
  }
  for(size_t i=0;i<async_probe::WsSlots::capacity;++i){
    auto& slot=wsSlots_.next();
    if(!slot.id)continue;
    const uint32_t id=slot.id;
    auto* client=ws_->client(id);
    if(!client){wsSlots_.remove(id);continue;}
    if(wsSlots_.expired(slot,now)){abortWs(id);return true;}
    if(!slot.path || client->queueLen()!=0)continue;
    // Main loop only. No queue of JSONs, at most one response per client.
    const char* path=slot.path;
    slot.path=nullptr;
    activeWs_=id;
    noStore_=false;
    dispatch_(path);
    activeWs_=0;
    return true;
  }
  return false;
}
void AsyncHttpProbeServer::sendWs(int code,const String& body) {
  const uint32_t id=activeWs_;
  auto* client=ws_->client(id);
  if(!client)return;
  if(code!=200 || !body.length() || body.length()>maxDynamicBody ||
     ESP.getFreeHeap()<body.length()+minFreeHeap ||
     ESP.getMaxFreeBlockSize()<body.length()+1 || client->queueLen()!=0){
    abortWs(id);
    return;
  }
  // text() copies the buffer; admission checks are not an OOM guarantee.
  if(!ws_->text(id,body))abortWs(id);
}
#endif

void AsyncHttpProbeServer::send_P(int code,const char* type,PGM_P body) {
  if(!active_)return;
  if(ESP.getFreeHeap()<minFreeHeap){traceReject(async_trace::Kind::FlashAdmission,active_);active_->abort();return;}
  // Explicit-length overload retains the flash pointer, not a full RAM copy.
  finishResponse(active_->beginResponse(code,type,reinterpret_cast<const uint8_t*>(body),strlen_P(body)));
}
#endif
