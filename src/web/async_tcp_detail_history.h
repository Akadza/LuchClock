#pragma once
#include <cstddef>
#include <cstdint>

namespace async_probe {
// Fixed history, newest first. No allocation; overwrite oldest on saturation.
template<class T,size_t N>
class RecentHistory {
  static_assert(N>0,"history must not be empty");
  T entries_[N]{};
  size_t next_=0,count_=0;
public:
  void push(const T& v) {
    entries_[next_]=v;
    next_=(next_+1)%N;
    if(count_<N)++count_;
  }
  template<class Visitor>
  void newest(Visitor visit) const {
    for(size_t n=0;n<count_;++n)
      if(!visit(entries_[(next_+N-1-n)%N]))break;
  }
};
inline uint16_t tcpBe16(const uint8_t* b) {
  return uint16_t((uint16_t(b[0])<<8)|b[1]);
}
inline uint32_t tcpBe32(const uint8_t* b) {
  return (uint32_t(b[0])<<24)|(uint32_t(b[1])<<16)|(uint32_t(b[2])<<8)|b[3];
}
struct AckHeader {
  uint16_t source,destination,window;
  uint32_t sequence,ack;
  uint8_t flags;
};
inline bool parseAck(const uint8_t* b,size_t length,AckHeader& out) {
  if(length<20 || (b[12]>>4)<5 || size_t(b[12]>>4)*4>length || !(b[13]&0x10))return false;
  out={tcpBe16(b),tcpBe16(b+2),tcpBe16(b+14),tcpBe32(b+4),tcpBe32(b+8),b[13]};
  return true;
}
}
