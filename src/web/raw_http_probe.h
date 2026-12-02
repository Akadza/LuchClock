#pragma once
#include "../../config.h"
#if HTTP_TRANSPORT_PROBE
#include <Arduino.h>
#include <lwip/tcp.h>
#include "http_probe_head.h"

// Single-slot, read-only experiment. All response construction happens in loop.
class RawHttpProbeServer {
public:
  using Dispatch = void (*)(const char*);
  explicit RawHttpProbeServer(uint16_t port) : port_(port) {}
  bool begin(Dispatch dispatch);
  void handleClient();
  void sendHeader(const char* name, const char* value);
  void send(int code, const char* type, const String& body);
  void send_P(int code, const char* type, PGM_P body);

private:
  static constexpr uint32_t requestTimeoutMs = 3000;
  static constexpr uint32_t responseTimeoutMs = 10000;
  static constexpr size_t maxDynamicBody = 8192;
  static constexpr size_t chunkSize = 536;

  uint16_t port_;
  tcp_pcb* listener_ = nullptr;
  tcp_pcb* client_ = nullptr;
  Dispatch dispatch_ = nullptr;
  http_probe::RequestHead request_;
  bool occupied_ = false, failed_ = false, dispatched_ = false;
  bool noStore_ = false, outputPending_ = false;
  uint32_t acceptedAt_ = 0, responseAt_ = 0, lastSendAt_ = 0;
  String body_;
  PGM_P flashBody_ = nullptr;
  char header_[256];
  size_t headerLength_ = 0, bodyLength_ = 0, queued_ = 0, acked_ = 0;

  static err_t accept(void* arg, tcp_pcb* pcb, err_t err);
  static err_t receive(void* arg, tcp_pcb* pcb, pbuf* packet, err_t err);
  static err_t sent(void* arg, tcp_pcb* pcb, u16_t length);
  static void error(void* arg, err_t err);
  void finish(bool graceful);
  void prepare(int code, const char* type, size_t length);
  void pump();
};
#endif
