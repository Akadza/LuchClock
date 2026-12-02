#include "raw_http_probe.h"
#if HTTP_TRANSPORT_PROBE
#include <lwip/pbuf.h>
#include <string.h>

bool RawHttpProbeServer::begin(Dispatch dispatch) {
  dispatch_ = dispatch;
  tcp_pcb* pcb = tcp_new();
  if (!pcb) return false;
  if (tcp_bind(pcb, IP_ADDR_ANY, port_) != ERR_OK) {
    tcp_close(pcb);
    return false;
  }
  listener_ = tcp_listen_with_backlog(pcb, 1);
  if (!listener_) {
    tcp_close(pcb);
    return false;
  }
  tcp_arg(listener_, this);
  tcp_accept(listener_, &accept);
  return true;
}

err_t RawHttpProbeServer::accept(void* arg, tcp_pcb* pcb, err_t err) {
  auto& self = *static_cast<RawHttpProbeServer*>(arg);
  if (err != ERR_OK || !pcb) return err;
  if (self.occupied_) {
    tcp_abort(pcb);
    return ERR_ABRT;
  }
  self.occupied_ = true;
  self.client_ = pcb;
  self.acceptedAt_ = millis();
  self.request_.reset();
  tcp_arg(pcb, &self);
  tcp_recv(pcb, &receive);
  tcp_sent(pcb, &sent);
  tcp_err(pcb, &error);
  tcp_nagle_disable(pcb);
  return ERR_OK;
}

err_t RawHttpProbeServer::receive(void* arg, tcp_pcb* pcb, pbuf* packet, err_t err) {
  auto& self = *static_cast<RawHttpProbeServer*>(arg);
  if (!packet) {
    if (self.request_.state() != http_probe::HeadState::Ready || err != ERR_OK)
      self.failed_ = true;
    return ERR_OK;
  }
  if (err != ERR_OK) self.failed_ = true;
  for (pbuf* part = packet; part && !self.failed_; part = part->next) {
    self.request_.feed(static_cast<const char*>(part->payload), part->len);
    if (self.request_.state() == http_probe::HeadState::Rejected) self.failed_ = true;
  }
  tcp_recved(pcb, packet->tot_len);
  pbuf_free(packet);
  return ERR_OK;
}

err_t RawHttpProbeServer::sent(void* arg, tcp_pcb*, u16_t length) {
  auto& self = *static_cast<RawHttpProbeServer*>(arg);
  self.acked_ += length;
  return ERR_OK;
}

void RawHttpProbeServer::error(void* arg, err_t) {
  // lwIP has already freed the PCB. Release the response in loop, not here.
  auto& self = *static_cast<RawHttpProbeServer*>(arg);
  self.client_ = nullptr;
  self.failed_ = true;
}

void RawHttpProbeServer::finish(bool graceful) {
  if (client_) {
    tcp_pcb* pcb = client_;
    client_ = nullptr;
    tcp_arg(pcb, nullptr);
    tcp_recv(pcb, nullptr);
    tcp_sent(pcb, nullptr);
    tcp_err(pcb, nullptr);
    if (!graceful || tcp_close(pcb) != ERR_OK) tcp_abort(pcb);
  }
  body_ = String();
  flashBody_ = nullptr;
  headerLength_ = bodyLength_ = queued_ = acked_ = 0;
  occupied_ = failed_ = dispatched_ = noStore_ = outputPending_ = false;
  request_.reset();
}

void RawHttpProbeServer::sendHeader(const char* name, const char* value) {
  if (strcmp(name, "Cache-Control") == 0 && strcmp(value, "no-store") == 0)
    noStore_ = true;
}

void RawHttpProbeServer::prepare(int code, const char* type, size_t length) {
  if (headerLength_) { failed_ = true; return; }
  const char* reason = code == 200 ? "OK" : code == 404 ? "Not Found" : "Internal Server Error";
  const int n = snprintf(header_, sizeof(header_),
      "HTTP/1.1 %d %s\r\nContent-Type: %s\r\nContent-Length: %u\r\n"
      "Connection: close\r\n%s\r\n", code, reason, type, static_cast<unsigned>(length),
      noStore_ ? "Cache-Control: no-store\r\n" : "");
  if (n <= 0 || static_cast<size_t>(n) >= sizeof(header_)) {
    failed_ = true;
    return;
  }
  headerLength_ = static_cast<size_t>(n);
  bodyLength_ = length;
}

void RawHttpProbeServer::send(int code, const char* type, const String& body) {
  if (body.length() > maxDynamicBody) { failed_ = true; return; }
  body_ = body;
  if (body_.length() != body.length()) { failed_ = true; return; }
  prepare(code, type, body_.length());
}

void RawHttpProbeServer::send_P(int code, const char* type, PGM_P body) {
  flashBody_ = body;
  prepare(code, type, strlen_P(body));
}

void RawHttpProbeServer::pump() {
  const size_t total = headerLength_ + bodyLength_;
  if (queued_ == total && acked_ == total) { finish(true); return; }
  const uint32_t now = millis();
  if (uint32_t(now - lastSendAt_) < 1) return;
  lastSendAt_ = now;
  if (outputPending_) {
    outputPending_ = tcp_output(client_) != ERR_OK;
    return;
  }
  if (queued_ == total) return;
  size_t n = tcp_sndbuf(client_);
  if (n > chunkSize) n = chunkSize;
  const char* data = nullptr;
  char flashChunk[chunkSize];
  if (queued_ < headerLength_) {
    const size_t left = headerLength_ - queued_;
    if (n > left) n = left;
    data = header_ + queued_;
  } else {
    const size_t offset = queued_ - headerLength_;
    const size_t left = bodyLength_ - offset;
    if (n > left) n = left;
    if (flashBody_) {
      if (n) memcpy_P(flashChunk, flashBody_ + offset, n);
      data = flashChunk;
    } else data = body_.c_str() + offset;
  }
  if (!n) return;
  // COPY owns the bytes in lwIP. No waiting for ACK or memory here.
  const err_t result = tcp_write(client_, data, static_cast<u16_t>(n), TCP_WRITE_FLAG_COPY);
  if (result == ERR_MEM) return;
  if (result != ERR_OK) { finish(false); return; }
  queued_ += n;
  outputPending_ = tcp_output(client_) != ERR_OK;
}

void RawHttpProbeServer::handleClient() {
  if (!occupied_) return;
  if (failed_ || !client_) { finish(false); return; }
  const uint32_t now = millis();
  if (!dispatched_) {
    if (uint32_t(now - acceptedAt_) >= requestTimeoutMs) { finish(false); return; }
    if (request_.state() != http_probe::HeadState::Ready) return;
    dispatched_ = true;
    responseAt_ = now;
    lastSendAt_ = now - 1;
    dispatch_(request_.path());
    if (failed_ || !client_ || !headerLength_) { finish(false); return; }
  }
  if (uint32_t(now - responseAt_) >= responseTimeoutMs) { finish(false); return; }
  pump();
}
#endif
