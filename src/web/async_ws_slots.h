#pragma once
#include <cstddef>
#include <cstdint>
#include <cstring>

namespace async_probe {
// Cooperative ESP8266 context. No retained library client or payload pointers.
struct WsSlots {
  static constexpr size_t capacity=4;
  static constexpr uint32_t idleMs=20000,pendingMs=3000;
  struct Slot {
    uint32_t id=0,at=0;
    const char* path=nullptr;
    bool reject=false;
  };
  Slot slots[capacity];
  size_t cursor=0;
  Slot* find(uint32_t id) {
    if(!id)return nullptr;
    for(auto& s:slots)if(s.id==id)return &s;
    return nullptr;
  }
  bool add(uint32_t id,uint32_t now) {
    if(!id || find(id))return false;
    for(auto& s:slots)if(!s.id){s=Slot{};s.id=id;s.at=now;return true;}
    return false;
  }
  void remove(uint32_t id) {if(auto* s=find(id))*s=Slot{};}
  bool request(uint32_t id,const uint8_t* bytes,size_t len,bool complete,uint32_t now) {
    auto* s=find(id);
    if(!s)return false;
    if(s->reject || s->path || !complete || !bytes){s->reject=true;return false;}
    if(len==6 && std::memcmp(bytes,"status",6)==0)s->path="/api/status";
    else if(len==6 && std::memcmp(bytes,"events",6)==0)s->path="/api/events";
    else {s->reject=true;return false;}
    s->at=now;
    return true;
  }
  bool expired(const Slot& s,uint32_t now) const {
    return s.reject || uint32_t(now-s.at)>=(s.path?pendingMs:idleMs);
  }
  Slot& next() {auto& s=slots[cursor];cursor=(cursor+1)%capacity;return s;}
};
}
