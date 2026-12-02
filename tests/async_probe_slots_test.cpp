#include "../src/web/async_probe_slots.h"
#include <cassert>
#include <cstring>
#include <memory>

struct Request {};
using Slots = async_probe::Slots<Request>;

int main() {
  Slots slots;
  auto a=std::make_shared<Request>();
  assert(slots.enqueue(a,"/api/status",100));
  auto work=slots.next(101);
  assert(work.request==a && !work.abort && std::strcmp(work.path,"/api/status")==0);
  assert(!slots.next(102).request);
  auto b=std::make_shared<Request>();
  auto c=std::make_shared<Request>();
  auto d=std::make_shared<Request>();
  assert(slots.enqueue(b,"/",103));
  assert(slots.enqueue(c,"/api/events",104));
  assert(slots.enqueue(d,"/api/settings",105));
  auto e=std::make_shared<Request>();
  assert(!slots.enqueue(e,"/api/profiling",105));
  unsigned seen=0;
  slots.inspect(105,[&](size_t index,const char* path,bool pending,uint32_t age){
    ++seen;
    if(index==0){assert(!pending && age==4 && std::strcmp(path,"/api/status")==0);}
    if(index==1){assert(pending && age==2 && std::strcmp(path,"/")==0);}
    if(index==2){assert(pending && age==1 && std::strcmp(path,"/api/events")==0);}
    if(index==3){assert(pending && age==0 && std::strcmp(path,"/api/settings")==0);}
  });
  assert(seen==4);
  assert(slots.next(106).request==b);
  assert(slots.next(107).request==c);
  assert(slots.next(108).request==d);
  work={};
  a.reset();
  assert(slots.enqueue(e,"/api/profiling",109));
  assert(slots.next(110).request==e);
  Slots deadlines;
  auto pending=std::make_shared<Request>();
  assert(deadlines.enqueue(pending,"/",0xfffffff0u));
  auto expired=deadlines.next(0xfffffff0u+3000u);
  assert(expired.request==pending && expired.abort);
  assert(!deadlines.next(0xfffffff0u+3001u).request);
  auto sent=std::make_shared<Request>();
  assert(deadlines.enqueue(sent,"/",5000));
  assert(deadlines.next(5001).request==sent);
  assert(!deadlines.next(15000).request);
  auto timeout=deadlines.next(15001);
  assert(timeout.request==sent && timeout.abort);
  assert(!deadlines.next(15002).request);
  auto disconnected=std::make_shared<Request>();
  assert(deadlines.enqueue(disconnected,"/",16000));
  disconnected.reset();
  assert(!deadlines.next(16001).request);
}
