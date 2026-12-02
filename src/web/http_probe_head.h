#pragma once
#include <stddef.h>

namespace http_probe {
enum class HeadState { Reading, Ready, Rejected };
class RequestHead {
public:
  static constexpr size_t capacity = 2048;
  void reset() {}
  void feed(const char*, size_t) {}
  HeadState state() const { return HeadState::Reading; }
  const char* path() const { return ""; }
};
}
