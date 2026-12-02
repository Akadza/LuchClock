#include "../src/web/http_probe_head.h"
#include <cassert>
#include <cstring>
#include <string>

using http_probe::HeadState;
using http_probe::RequestHead;

static void feed(RequestHead& head, const char* s) {
  head.feed(s, std::strlen(s));
}
static void reject(const char* s) {
  RequestHead head;
  feed(head, s);
  assert(head.state() == HeadState::Rejected);
}

int main() {
  RequestHead head;
  const char* request = "GET /api/status HTTP/1.1\r\nHost: clock\r\nX-Probe: ";
  feed(head, request);
  assert(head.state() == HeadState::Reading);
  feed(head, "ok\r\n\r");
  assert(head.state() == HeadState::Reading);
  feed(head, "\n");
  assert(head.state() == HeadState::Ready);
  assert(std::strcmp(head.path(), "/api/status") == 0);
  feed(head, "extra");
  assert(head.state() == HeadState::Rejected);

  head.reset();
  const char* valid = "GET / HTTP/1.0\r\nContent-Length: 0\r\n\r\n";
  for (size_t i = 0; i < std::strlen(valid); ++i) {
    head.feed(valid + i, 1);
    assert(head.state() == (i + 1 == std::strlen(valid) ? HeadState::Ready : HeadState::Reading));
  }
  assert(std::strcmp(head.path(), "/") == 0);
  reject("POST /api/command?action=forward HTTP/1.1\r\nHost: clock\r\n\r\n");
  reject("GET / HTTP/1.1\r\n\r\n");
  reject("GET / HTTP/1.1\r\nHost: clock\r\nhost: other\r\n\r\n");
  reject("GET / HTTP/1.1\r\nHost: clock\r\nTransfer-Encoding: chunked\r\n\r\n");
  reject("GET / HTTP/1.1\r\nHost: clock\r\nContent-Length: 1\r\n\r\n");
  reject("GET / HTTP/1.1\r\nHost: clock\r\nContent-Length: 0\r\ncontent-length: 0\r\n\r\n");
  reject("GET / HTTP/1.1\r\nHost: clock\r\nBroken header\r\n\r\n");
  reject("GET / HTTP/1.1\r\nHost: clock\r\n X: folded\r\n\r\n");
  reject("GET / HTTP/1.1\r\nHost: clock\r\nContent-Length : 0\r\n\r\n");
  reject("GET / HTTP/1.1\r\nHost: clock\r\n\r\nGET / HTTP/1.0\r\n\r\n");
  reject("GET / HTTP/1.1\r\nHost: clock\nX: bad\r\n\r\n");
  head.reset();
  const char nul[] = "GET /\0 HTTP/1.0\r\n\r\n";
  head.feed(nul, sizeof(nul) - 1);
  assert(head.state() == HeadState::Rejected);
  head.reset();
  const std::string prefix = "GET / HTTP/1.1\r\nHost: clock\r\nX: ";
  const std::string exact = prefix + std::string(RequestHead::capacity - prefix.size() - 4, 'a') + "\r\n\r\n";
  head.feed(exact.data(), exact.size());
  assert(head.state() == HeadState::Ready);
  head.reset();
  const std::string oversized = prefix + std::string(RequestHead::capacity, 'a');
  head.feed(oversized.data(), oversized.size());
  assert(head.state() == HeadState::Rejected);
}
