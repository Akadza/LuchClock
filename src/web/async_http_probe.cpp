#include "async_http_probe.h"

#if HTTP_ASYNC_PROBE
#include <ESP8266WiFi.h>
#include <cstring>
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
  auto work=slots_.next(millis());
  if(!work.request)return;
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

void AsyncHttpProbeServer::send_P(int code,const char* type,PGM_P body) {
  if(!active_)return;
  if(ESP.getFreeHeap()<minFreeHeap){traceReject(async_trace::Kind::FlashAdmission,active_);active_->abort();return;}
  // Explicit-length overload retains the flash pointer, not a full RAM copy.
  finishResponse(active_->beginResponse(code,type,reinterpret_cast<const uint8_t*>(body),strlen_P(body)));
}
#endif
