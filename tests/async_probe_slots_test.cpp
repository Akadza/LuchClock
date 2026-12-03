#include "../src/web/async_probe_slots.h"
#include <cassert>
#include <cstring>
#include <memory>

struct Request {};
using Slots = async_probe::Slots<Request>;

struct Observer {
  static unsigned accepts,dispatches,releases;
  static uint8_t reason;
  static uint32_t stamp;
  static void accepted(size_t i,const char*,uint32_t now,uint16_t port){assert(i==0 && port==1234);++accepts;stamp=now;}
  static void dispatched(size_t i,uint32_t now){assert(i==0);++dispatches;stamp=now;}
  static void released(size_t i,uint32_t now,uint8_t why){assert(i==0);++releases;reason=why;stamp=now;}
};
unsigned Observer::accepts=0,Observer::dispatches=0,Observer::releases=0;
uint8_t Observer::reason=0;
uint32_t Observer::stamp=0;
void lifecycle() {
  async_probe::Slots<Request,Observer> s;
  auto a=std::make_shared<Request>();
  assert(s.enqueue(a,"/",10,1234));
  assert(Observer::accepts==1 && Observer::stamp==10);
  assert(s.next(11).request==a);
  assert(Observer::dispatches==1 && Observer::stamp==11);
  a.reset();
  auto b=std::make_shared<Request>();
  assert(s.enqueue(b,"/",300,1234)); // reuse before next() observes expiry
  assert(Observer::releases==1 && Observer::reason==1 && Observer::accepts==2);
  assert(s.next(3300).abort);
  assert(Observer::releases==2 && Observer::reason==2);
  assert(!s.next(3301).request && Observer::releases==2);
  assert(s.enqueue(b,"/",0xfffffff0u,1234));
  assert(s.next(0xfffffff1u).request==b);
  assert(s.next(0xfffffff1u+10000u).abort);
  assert(Observer::releases==3 && Observer::reason==3);
  assert(!s.next(10002).request && Observer::releases==3);
  assert(s.enqueue(b,"/",10003,1234));
  b.reset();
  assert(!s.next(10004).request);
  assert(Observer::releases==4 && Observer::reason==1);
  std::weak_ptr<Request> empty;
  assert(!s.enqueue(empty,"/",10005,1234));
  assert(Observer::accepts==4);
}

int main() {
  lifecycle();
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
