#pragma once
#include <stddef.h>
#include <string.h>

namespace http_probe {
enum class HeadState { Reading, Ready, Rejected };

// Deliberately limited to bodyless GET for the read-only transport experiment.
class RequestHead {
public:
  static constexpr size_t capacity = 2048;

  void reset() {
    used_ = 0;
    state_ = HeadState::Reading;
    path_ = nullptr;
  }
  void feed(const char* data, size_t size) {
    for (size_t i = 0; i < size; ++i) {
      if (state_ != HeadState::Reading || used_ == capacity) {
        state_ = HeadState::Rejected;
        return;
      }
      const unsigned char c = static_cast<unsigned char>(data[i]);
      if ((c < 32 && c != '\r' && c != '\n' && c != '\t') || c == 127) {
        state_ = HeadState::Rejected;
        return;
      }
      // Reject bare LF and CR not followed by LF, even across chunks.
      if ((c == '\n' && (!used_ || bytes_[used_ - 1] != '\r')) ||
          (used_ && bytes_[used_ - 1] == '\r' && c != '\n')) {
        state_ = HeadState::Rejected;
        return;
      }
      bytes_[used_++] = static_cast<char>(c);
      if (used_ >= 4 && memcmp(bytes_ + used_ - 4, "\r\n\r\n", 4) == 0) {
        bytes_[used_] = '\0';
        state_ = parse() ? HeadState::Ready : HeadState::Rejected;
      } else if (used_ == capacity) {
        state_ = HeadState::Rejected;
      }
    }
  }
  HeadState state() const { return state_; }
  const char* path() const { return state_ == HeadState::Ready ? path_ : ""; }

private:
  char bytes_[capacity + 1];
  size_t used_ = 0;
  HeadState state_ = HeadState::Reading;
  char* path_ = nullptr;

  static bool token(unsigned char c) {
    return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
           (c >= '0' && c <= '9') || (c && strchr("!#$%&'*+-.^_\x60|~", c));
  }
  static char lower(char c) { return c >= 'A' && c <= 'Z' ? c + ('a' - 'A') : c; }
  static bool equalsIgnoreCase(const char* a, const char* b) {
    while (*a && *b && lower(*a) == lower(*b)) { ++a; ++b; }
    return *a == *b;
  }
  bool parse() {
    char* lineEnd = strstr(bytes_, "\r\n");
    if (!lineEnd) return false;
    *lineEnd = '\0';
    if (strncmp(bytes_, "GET /", 5) != 0) return false;
    char* target = bytes_ + 4;
    char* version = strchr(target, ' ');
    if (!version) return false;
    *version++ = '\0';
    const bool http11 = strcmp(version, "HTTP/1.1") == 0;
    if (!http11 && strcmp(version, "HTTP/1.0") != 0) return false;
    for (const char* c = target; *c; ++c) {
      const unsigned char ch = static_cast<unsigned char>(*c);
      if (ch <= 32 || ch >= 127 || ch == '#' || ch == '?') return false;
    }
    bool host = false, length = false;
    char* line = lineEnd + 2;
    while (*line) {
      lineEnd = strstr(line, "\r\n");
      if (!lineEnd) return false;
      if (lineEnd == line) {
        path_ = target;
        return !http11 || host;
      }
      *lineEnd = '\0';
      char* colon = strchr(line, ':');
      if (!colon || colon == line) return false;
      for (char* c = line; c != colon; ++c) {
        if (!token(static_cast<unsigned char>(*c))) return false;
      }
      *colon = '\0';
      char* value = colon + 1;
      while (*value == ' ' || *value == '\t') ++value;
      char* end = lineEnd;
      while (end > value && (end[-1] == ' ' || end[-1] == '\t')) --end;
      *end = '\0';
      if (equalsIgnoreCase(line, "Host")) {
        if (host || !*value) return false;
        host = true;
      } else if (equalsIgnoreCase(line, "Content-Length")) {
        if (length || strcmp(value, "0") != 0) return false;
        length = true;
      } else if (equalsIgnoreCase(line, "Transfer-Encoding")) {
        return false;
      }
      line = lineEnd + 2;
    }
    return false;
  }
};
}
