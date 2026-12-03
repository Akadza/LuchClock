#include "async_tcp_trace.h"

#if HTTP_ASYNC_TRACE
#include <Arduino.h>
#include <cstdio>
#include <cstring>
#include "async_trace_queue.h"
extern "C" {
#include <lwip/tcp.h>
#include <lwip/priv/tcp_priv.h>
}

namespace {
struct Record {
  uint32_t ms, caller, heap, block, seq, ack;
  uint16_t port;
  uint8_t kind, state;
};
async_probe::TraceQueue<Record,32> queue;
struct Lifetime {
  uint32_t id,accepted,dispatched,acceptHeap,acceptBlock,dispatchHeap,dispatchBlock;
  uint16_t port;
  uint8_t route;
  bool started;
};
Lifetime lifetimes[4]{};
uint32_t nextId=0;
uint8_t routeId(const char* path) {
  const char* const routes[]={"","/","/api/status","/api/events","/api/settings","/api/profiling"};
  for(uint8_t i=1;i<6;++i)if(strcmp(path,routes[i])==0)return i;
  return 0;
}
void record(async_trace::Kind kind, uint16_t port, uint8_t state,
            uint32_t caller, uint32_t seq=0, uint32_t ack=0) {
  // lwIP callbacks and loop are cooperative on ESP8266. No Serial or yields here.
  queue.push({millis(),caller,ESP.getFreeHeap(),ESP.getMaxFreeBlockSize(),
              seq,ack,port,static_cast<uint8_t>(kind),state});
}
}

void async_trace::reject(Kind kind, uint16_t port) {
  record(kind,port,255,0);
}

void async_trace::slotSnapshot(uint16_t port,uint8_t index,const char* path,bool pending,uint32_t age) {
  // Kind 9 reuses seq for stage age, ack for route ID, state for stage,
  // and caller for slot index. No allocation or extra heap sampling.
  const uint32_t route=routeId(path);
  queue.push({millis(),index,0,0,age,route,port,9,static_cast<uint8_t>(pending?1:2)});
}

void async_trace::SlotObserver::accepted(size_t index,const char* path,uint32_t now,uint16_t port) {
  if(index>=4)return;
  auto& l=lifetimes[index];
  l={++nextId,now,0,ESP.getFreeHeap(),ESP.getMaxFreeBlockSize(),0,0,port,routeId(path),false};
}

void async_trace::SlotObserver::dispatched(size_t index,uint32_t now) {
  if(index>=4)return;
  auto& l=lifetimes[index];
  l.dispatched=now;
  l.started=true;
  l.dispatchHeap=ESP.getFreeHeap();
  l.dispatchBlock=ESP.getMaxFreeBlockSize();
}

void async_trace::SlotObserver::released(size_t index,uint32_t now,uint8_t reason) {
  if(index>=4)return;
  const auto& l=lifetimes[index];
  const uint32_t total=now-l.accepted;
  // Only slow lifetimes (>=250 ms) or deadline releases are exported.
  // Event 11: acceptance; 12: dispatch (not actual TCP send); 10: release.
  if(total>=250 || reason!=1) {
    queue.push({l.accepted,l.id,l.acceptHeap,l.acceptBlock,static_cast<uint32_t>(index),0,l.port,11,l.route});
    if(l.started)
      queue.push({l.dispatched,l.id,l.dispatchHeap,l.dispatchBlock,l.dispatched-l.accepted,static_cast<uint32_t>(index),l.port,12,l.route});
    queue.push({now,l.id,ESP.getFreeHeap(),ESP.getMaxFreeBlockSize(),total,l.started?now-l.dispatched:0,l.port,10,reason});
  }
}

void async_trace::drain() {
  Record r;
  if(!queue.peek(r))return;
  char line[112];
  // t(ms), kind, remote port, pcb state (255=unknown), return PC,
  // heap, largest block, TCP seq, TCP ack, cumulative dropped.
  const int n=snprintf(line,sizeof(line),"[AT] %lu %u %u %u %08lx %lu %lu %lu %lu %lu\n",
    static_cast<unsigned long>(r.ms),static_cast<unsigned>(r.kind),
    static_cast<unsigned>(r.port),static_cast<unsigned>(r.state),
    static_cast<unsigned long>(r.caller),static_cast<unsigned long>(r.heap),
    static_cast<unsigned long>(r.block),static_cast<unsigned long>(r.seq),
    static_cast<unsigned long>(r.ack),static_cast<unsigned long>(queue.dropped()));
  if(n<=0 || static_cast<size_t>(n)>=sizeof(line)){queue.pop();return;}
  if(Serial.availableForWrite()<n)return;
  queue.pop();
  Serial.write(reinterpret_cast<const uint8_t*>(line),static_cast<size_t>(n));
}

// Linker --wrap observes external calls to these lwIP functions without editing
// the pinned libraries or core. Calls resolved within the same object may bypass it.
extern "C" void __real_tcp_rst(const tcp_pcb*,u32_t,u32_t,const ip_addr_t*,
                               const ip_addr_t*,u16_t,u16_t);
extern "C" __attribute__((noinline))
void __wrap_tcp_rst(const tcp_pcb* pcb,u32_t seq,u32_t ack,const ip_addr_t* local,
                    const ip_addr_t* remote,u16_t localPort,u16_t remotePort) {
  if(localPort==WEB_PORT)
    record(async_trace::Kind::Rst,remotePort,pcb?static_cast<uint8_t>(pcb->state):255,
           reinterpret_cast<uintptr_t>(__builtin_extract_return_addr(__builtin_return_address(0))),seq,ack);
  __real_tcp_rst(pcb,seq,ack,local,remote,localPort,remotePort);
}

extern "C" void __real_tcp_abort(tcp_pcb*);
extern "C" __attribute__((noinline))
void __wrap_tcp_abort(tcp_pcb* pcb) {
  if(pcb && pcb->local_port==WEB_PORT)
    record(async_trace::Kind::Abort,pcb->remote_port,static_cast<uint8_t>(pcb->state),
           reinterpret_cast<uintptr_t>(__builtin_extract_return_addr(__builtin_return_address(0))));
  __real_tcp_abort(pcb);
}
#endif
