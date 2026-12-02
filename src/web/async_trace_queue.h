#pragma once
#include <cstddef>
#include <cstdint>

namespace async_probe {
// Single cooperative execution context; no yields in push/peek/pop.
template<class T, size_t N>
class TraceQueue {
  static_assert(N>0,"Trace queue must not be empty");
  T records_[N]{};
  size_t head_=0;
  size_t count_=0;
  uint32_t dropped_=0;
public:
  void push(const T& value) {
    if(count_==N){++dropped_;return;}
    records_[(head_+count_)%N]=value;
    ++count_;
  }
  bool peek(T& value) const {
    if(!count_)return false;
    value=records_[head_];
    return true;
  }
  void pop() {
    if(!count_)return;
    head_=(head_+1)%N;
    --count_;
  }
  uint32_t dropped() const {return dropped_;}
};
}
