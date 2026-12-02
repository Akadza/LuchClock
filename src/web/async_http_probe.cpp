#include "async_http_probe.h"

#if HTTP_ASYNC_PROBE
#include <ESP8266WiFi.h>
#include <cstring>

void AsyncHttpProbeServer::begin(Dispatch dispatch) {
  dispatch_=dispatch;
  // No POST handlers. The catch-all sees complete requests only.
  server_.onNotFound([this](AsyncWebServerRequest* request){receive(request);});
  server_.begin();
}

void AsyncHttpProbeServer::receive(AsyncWebServerRequest* request) {
  if(request->method()!=AsyncWebRequestMethod::HTTP_GET || !request->isHTTP() ||
     request->contentLength()!=0 || request->hasHeader("Transfer-Encoding") ||
     request->params()!=0) {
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
  if(!slots_.enqueue(request->pause(),path,millis()))request->abort();
}

void AsyncHttpProbeServer::handleClient() {
  auto work=slots_.next(millis());
  if(!work.request)return;
  if(work.abort) {
    // Request::abort() does nothing after send(); close the TCP client instead.
    // Work keeps the request alive across the synchronous disconnect callback.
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
  if(!response){active_->abort();return;}
  if(noStore_)response->addHeader("Cache-Control","no-store");
  active_->send(response);
}

void AsyncHttpProbeServer::send(int code,const char* type,const String& body) {
  if(!active_)return;
  // BasicResponse copies the body. These are admission checks, not an OOM guarantee.
  if(body.length()>maxDynamicBody ||
     ESP.getFreeHeap()<body.length()+minFreeHeap ||
     ESP.getMaxFreeBlockSize()<body.length()+1) {
    active_->abort();
    return;
  }
  finishResponse(active_->beginResponse(code,type,body.c_str()));
}

void AsyncHttpProbeServer::send_P(int code,const char* type,PGM_P body) {
  if(!active_)return;
  if(ESP.getFreeHeap()<minFreeHeap){active_->abort();return;}
  // Explicit-length overload retains the flash pointer, not a full RAM copy.
  finishResponse(active_->beginResponse(code,type,reinterpret_cast<const uint8_t*>(body),strlen_P(body)));
}
#endif
