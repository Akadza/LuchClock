#pragma once
#include "async_tcp_detail_history.h"

namespace async_probe {
struct TxHeader {
  uint16_t source,destination,payload;
  uint32_t seq,ack;
  uint8_t flags;
};
inline uint32_t seqSpan(uint16_t payload,uint8_t flags) {
  return uint32_t(payload)+((flags&1)?1u:0u)+((flags&2)?1u:0u);
}
inline bool parseTx(const uint8_t* b,size_t length,TxHeader& out) {
  if(length<20 || length>65535 || (b[12]>>4)<5 ||
     size_t(b[12]>>4)*4>length)return false;
  out={tcpBe16(b),tcpBe16(b+2),uint16_t(length-size_t(b[12]>>4)*4),
       tcpBe32(b+4),tcpBe32(b+8),b[13]};
  return seqSpan(out.payload,out.flags)!=0;
}
// TCP serial-number arithmetic, valid for intervals shorter than 2^31.
inline bool ackCovers(uint32_t ack,uint32_t seq,uint32_t span) {
  return span!=0 && uint32_t(ack-(seq+span))<0x80000000u;
}
inline bool seqOverlap(uint32_t a,uint32_t aspan,uint32_t b,uint32_t bspan) {
  return aspan && bspan && aspan<0x80000000u && bspan<0x80000000u &&
    (uint32_t(a-b)<bspan || uint32_t(b-a)<aspan);
}
// Keep outstanding attempts until acknowledged or evicted. Closed-flow
// records can remain until eviction. No allocation; timestamps wrap safely
// within the short diagnostic horizon. Insertion order is not exported.
template<class T,size_t N>
class OutstandingHistory {
  static_assert(N>0,"history must not be empty");
  struct Entry { T value{}; bool used=false; };
  Entry entries_[N]{};
  uint32_t evictions_=0;
public:
  void push(const T& value,uint32_t now) {
    size_t chosen=0;
    for(size_t i=0;i<N;++i) {
      if(!entries_[i].used){entries_[i].value=value;entries_[i].used=true;return;}
      if(uint32_t(now-entries_[i].value.ms)>uint32_t(now-entries_[chosen].value.ms))chosen=i;
    }
    entries_[chosen].value=value;
    ++evictions_;
  }
  template<class Predicate> void eraseIf(Predicate pred) {
    for(auto& e:entries_)if(e.used && pred(e.value))e.used=false;
  }
  template<class Visitor> void mutate(Visitor visitor) {
    for(auto& e:entries_)if(e.used)visitor(e.value);
  }
  template<class Visitor> void visit(Visitor visitor) const {
    for(const auto& e:entries_)if(e.used && !visitor(e.value))break;
  }
  uint32_t evictions() const { return evictions_; }
};
}
