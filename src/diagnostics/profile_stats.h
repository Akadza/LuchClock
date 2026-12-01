#pragma once
#include <stdint.h>

namespace profiling {
// Upper inclusive bounds in microseconds; final bucket is overflow.
constexpr uint32_t bounds[]={100,1000,5000,10000,25000,100000,500000};
struct Stats {
  uint64_t count=0,totalUs=0;
  uint32_t maxUs=0;
  uint64_t buckets[8]={};
  void record(uint32_t us) {
    ++count; totalUs+=us;
    if(us>maxUs)maxUs=us;
    unsigned i=0;
    while(i<7 && us>bounds[i])++i;
    ++buckets[i];
  }
};
struct Gap {
  bool seen=false;
  uint32_t previous=0;
  void mark(uint32_t now,Stats& stats) {
    if(seen)stats.record(uint32_t(now-previous));
    previous=now;seen=true;
  }
};
}
