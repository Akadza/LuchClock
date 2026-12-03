#pragma once
#include <cstddef>
#include <cstdint>
#include <memory>

namespace async_probe {
// Only weak references survive a callback or one loop iteration.
struct NoSlotObserver {
  static void accepted(size_t,const char*,uint32_t,uint16_t) {}
  static void dispatched(size_t,uint32_t) {}
  static void released(size_t,uint32_t,uint8_t) {}
};
// Release reasons: 1=expired weak reference, 2=pending deadline, 3=response deadline.
template<class Request,class Observer=NoSlotObserver>
class Slots {
  static constexpr size_t capacity=4;
  static constexpr uint32_t pendingTimeoutMs=3000;
  static constexpr uint32_t responseTimeoutMs=10000;
  struct Slot {
    std::weak_ptr<Request> request;
    const char* path=nullptr;
    bool pending=false;
    uint32_t started=0;
  };
  Slot slots_[capacity];
  size_t cursor_=0;
public:
  // Read-only snapshot; never extends request lifetime.
  template<class Visitor>
  void inspect(uint32_t now, Visitor visit) const {
    for(size_t i=0;i<capacity;++i) {
      const auto& slot=slots_[i];
      if(!slot.request.expired())visit(i,slot.path,slot.pending,uint32_t(now-slot.started));
    }
  }
  struct Work {
    std::shared_ptr<Request> request;
    const char* path;
    bool abort;
  };
  // path must point to a static route literal.
  bool enqueue(const std::weak_ptr<Request>& request, const char* path, uint32_t now,uint16_t port=0) {
    if(request.expired())return false;
    for(size_t i=0;i<capacity;++i) {
      auto& slot=slots_[i];
      if(!slot.request.expired())continue;
      if(slot.path)Observer::released(i,now,1);
      slot.request=request;
      slot.path=path;
      slot.pending=true;
      slot.started=now;
      Observer::accepted(i,path,now,port);
      return true;
    }
    return false;
  }
  Work next(uint32_t now) {
    for(size_t n=0;n<capacity;++n) {
      const size_t i=(cursor_+n)%capacity;
      auto& slot=slots_[i];
      if(!slot.path)continue;
      if(slot.request.expired()){Observer::released(i,now,1);slot=Slot{};continue;}
      const uint32_t timeout=slot.pending?pendingTimeoutMs:responseTimeoutMs;
      if(uint32_t(now-slot.started)>=timeout) {
        Work work{slot.request.lock(),slot.path,true};
        Observer::released(i,now,slot.pending?2:3);
        slot=Slot{};
        cursor_=(i+1)%capacity;
        return work;
      }
      if(!slot.pending)continue;
      slot.pending=false;
      slot.started=now;
      Observer::dispatched(i,now);
      cursor_=(i+1)%capacity;
      return {slot.request.lock(),slot.path,false};
    }
    return {};
  }
};
}
