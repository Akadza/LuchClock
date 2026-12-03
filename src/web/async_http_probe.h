#pragma once
#include "../../config.h"

#if HTTP_ASYNC_PROBE
#include <ESPAsyncWebServer.h>
#include "async_probe_slots.h"
#include "async_tcp_trace.h"
#if HTTP_ASYNC_WS_PROBE
#include "async_ws_slots.h"
#endif

class AsyncHttpProbeServer {
public:
  using Dispatch=void(*)(const char*);
  explicit AsyncHttpProbeServer(uint16_t port):server_(port){}
  void begin(Dispatch dispatch);
  void handleClient();
  void sendHeader(const char* name,const char* value);
  void send(int code,const char* type,const String& body);
  void send_P(int code,const char* type,PGM_P body);
private:
  static constexpr size_t maxDynamicBody=8192;
  static constexpr size_t minFreeHeap=8192;
  AsyncWebServer server_;
#if HTTP_ASYNC_TRACE
  async_probe::Slots<AsyncWebServerRequest,async_trace::SlotObserver> slots_;
#else
  async_probe::Slots<AsyncWebServerRequest> slots_;
#endif
  Dispatch dispatch_=nullptr;
  // Valid only during synchronous dispatch, protected by Work's shared_ptr.
  AsyncWebServerRequest* active_=nullptr;
  bool noStore_=false;
#if HTTP_ASYNC_WS_PROBE
  AsyncWebSocket* ws_=nullptr; // Owned by AsyncWebServer after addHandler().
  async_probe::WsSlots wsSlots_;
  uint32_t activeWs_=0;
  bool wsTurn_=false;
  uint32_t wsCleanupAt_=0;
  void beginWs();
  bool handleWs();
  void sendWs(int code,const String& body);
  void abortWs(uint32_t id);
#endif
  void receive(AsyncWebServerRequest* request);
  void finishResponse(AsyncWebServerResponse* response);
};
#endif
