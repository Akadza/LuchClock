#include "async_tcp_trace.h"

#if HTTP_ASYNC_TRACE
#include <Arduino.h>
#include <cstdio>
#include <cstring>
#include "async_trace_queue.h"
#if HTTP_ASYNC_TCP_DETAIL
#include "async_tcp_detail_history.h"
#if HTTP_ASYNC_TCP_TX_DETAIL
#include "async_tcp_tx_history.h"
#if HTTP_ASYNC_PHY_DETAIL
#include "async_phy_history.h"
extern "C" { extern void (*phy_capture)(int,const char*,size_t,int,int); }
#endif
#endif
#endif
extern "C" {
#include <lwip/tcp.h>
#include <lwip/priv/tcp_priv.h>
#if HTTP_ASYNC_TCP_DETAIL
#include <lwip/ip.h>
#include <lwip/pbuf.h>
#endif
}

namespace {
struct Record {
  uint32_t ms, caller, heap, block, seq, ack;
  uint16_t port;
  uint8_t kind, state;
};
#if HTTP_ASYNC_PHY_DETAIL
async_probe::TraceQueue<Record,64> queue;
#else
async_probe::TraceQueue<Record,32> queue;
#endif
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

#if HTTP_ASYNC_TCP_DETAIL
namespace {
// IPv4 experiment only. Addresses in native lwIP representation.
// History is global and bounded; absence of an entry is not evidence of packet loss.
struct AckSample {
  uint32_t ms,remote,local,seq,ack,before,after;
  uint16_t port,window;
  uint8_t flags,matched;
};
#if !HTTP_ASYNC_PHY_DETAIL
async_probe::RecentHistory<AckSample,48> ackHistory;
#endif

#if HTTP_ASYNC_TCP_TX_DETAIL
// Preserve attempts until a validated cumulative ACK covers them. The cache
// is bounded and may contain closed-flow records; eviction is counted.
struct TxSample {
  uint32_t ms,remote,local,seq,ack;
  uint16_t port,payload;
  uint8_t flags,result;
#if HTTP_ASYNC_PHY_DETAIL
  uint32_t id;
  async_probe::LinkEvidence link;
#endif
};
#if !HTTP_ASYNC_PHY_DETAIL
struct QueueState {
  uint32_t unacked,unsent,nxt,lastack;
  uint8_t present;
};
struct OutputSample {
  uint32_t ms,remote,local;
  QueueState before,after;
  uint16_t port;
  uint8_t result,matched;
};
async_probe::RecentHistory<OutputSample,12> outputHistory;
#endif
async_probe::OutstandingHistory<TxSample,32> txHistory;
uint32_t txAttempts=0,outputCalls=0;
#if !HTTP_ASYNC_PHY_DETAIL
QueueState readQueues(const tcp_pcb* p) {
  return {p->unacked?lwip_ntohl(p->unacked->tcphdr->seqno):0,
          p->unsent?lwip_ntohl(p->unsent->tcphdr->seqno):0,
          p->snd_nxt,p->lastack,uint8_t((p->unacked?1:0)|(p->unsent?2:0))};
}
#endif
void pruneTx(const AckSample& a) {
  if(a.matched!=3 || a.before==a.after)return;
  txHistory.eraseIf([&](const TxSample& t){
    return t.remote==a.remote && t.local==a.local && t.port==a.port &&
      async_probe::ackCovers(a.after,t.seq,async_probe::seqSpan(t.payload,t.flags));
  });
}
#if HTTP_ASYNC_PHY_DETAIL
uint32_t phyRx=0,phyTx=0,phyRxUnmatched=0,phyTxUnmatched=0;
bool sameFlow(const TxSample& t,uint32_t remote,uint32_t local,uint16_t port) {
  return t.remote==remote && t.local==local && t.port==port;
}
bool covered(const TxSample& t,uint32_t ack) {
  return async_probe::ackCovers(ack,t.seq,async_probe::seqSpan(t.payload,t.flags));
}
void capturePhy(int iface,const char* data,size_t len,int out,int success) {
  // SDK network task; no allocation, logging, yields or retained packet pointers.
  if(iface!=0)return;
  async_probe::PhyFrame f{};
  if(!async_probe::parsePhyFrame(reinterpret_cast<const uint8_t*>(data),len,f))return;
  const uint32_t now=millis();
  if(out) {
    if(f.source!=WEB_PORT || !async_probe::seqSpan(f.payload,f.flags))return;
    ++phyTx;
    TxSample* latest=nullptr;
    txHistory.mutate([&](TxSample& t){
      if(!sameFlow(t,lwip_htonl(f.destinationIp),lwip_htonl(f.sourceIp),f.destination) ||
         t.seq!=f.seq || t.ack!=f.ack || t.payload!=f.payload || t.flags!=f.flags ||
         uint32_t(now-t.ms)>10000)return;
      if(!latest || uint32_t(txAttempts-t.id)<uint32_t(txAttempts-latest->id))latest=&t;
    });
    if(latest)latest->link.tx(now,success!=0);
    else ++phyTxUnmatched;
  } else {
    if(f.destination!=WEB_PORT || !(f.flags&0x10))return;
    ++phyRx;
    bool matched=false;
    txHistory.mutate([&](TxSample& t){
      if(!sameFlow(t,lwip_htonl(f.sourceIp),lwip_htonl(f.destinationIp),f.source) ||
         uint32_t(now-t.ms)>10000 || !covered(t,f.ack))return;
      t.link.rx(now,f.ack,success!=0);matched=true;
    });
    if(!matched)++phyRxUnmatched;
  }
}
void observeTcp(const AckSample& a,bool returned) {
  txHistory.mutate([&](TxSample& t){
    if(sameFlow(t,a.remote,a.local,a.port) && uint32_t(a.ms-t.ms)<=10000 && covered(t,a.ack))
      t.link.tcp(a.ms,a.ack,a.before,a.after,a.matched,returned);
  });
}
#endif
void dumpTxHistory(const tcp_pcb* p) {
  const uint32_t remote=ip_addr_get_ip4_u32(&p->remote_ip);
  const uint32_t local=ip_addr_get_ip4_u32(&p->local_ip);
  const uint32_t now=millis();
  unsigned tx=0,out=0;
  txHistory.visit([&](const TxSample& t){
    if(t.remote!=remote || t.local!=local || t.port!=p->remote_port ||
       uint32_t(now-t.ms)>10000 ||
       !async_probe::seqOverlap(t.seq,async_probe::seqSpan(t.payload,t.flags),
                                p->lastack,p->snd_nxt-p->lastack))return true;
    // 22: IP attempt. state TCP flags, caller remote IPv4, heap payload
    // length, block err_t encoded unsigned byte, seq/ack TCP header.
    queue.push({t.ms,t.remote,t.payload,t.result,t.seq,t.ack,t.port,22,t.flags});
#if HTTP_ASYNC_PHY_DETAIL
    // 26: per-attempt evidence; state PhyBits, caller RX ACK (hex),
    // heap/block absolute driver TX/RX ms, seq attempt seq, ack TCP ACK.
    queue.push({t.ms,t.link.rxAck,t.link.txAt,t.link.rxAt,t.seq,t.link.tcpAck,t.port,26,t.link.flags});
    if(t.link.flags&async_probe::TcpEntered)
      queue.push({t.link.tcpAt,0,t.link.tcpBefore,t.link.tcpAfter,t.seq,t.link.tcpAck,t.port,29,t.link.tcpMatched});
#endif
    return ++tx<4;
  });
#if HTTP_ASYNC_PHY_DETAIL
  queue.push({now,txHistory.evictions(),phyRx,phyTx,phyRxUnmatched,phyTxUnmatched,
              p->remote_port,27,uint8_t(phy_capture==capturePhy)});
#else
  outputHistory.newest([&](const OutputSample& o){
    if(uint32_t(now-o.ms)>10000)return false;
    if(o.remote!=remote || o.local!=local || o.port!=p->remote_port)return true;
    // 23/24: tcp_output before/after. heap/block queue heads,
    // seq/ack snd_nxt/lastack. 24 state bit 4 = active PCB found after.
    const auto& b=o.before;
    const auto& a=o.after;
    queue.push({o.ms,o.remote,b.unacked,b.unsent,b.nxt,b.lastack,o.port,23,b.present});
    queue.push({o.ms,o.result,a.unacked,a.unsent,a.nxt,a.lastack,o.port,24,
                uint8_t(a.present|(o.matched?4:0))});
    return ++out<2;
  });
#endif
  // 25: counts emitted, cumulative evictions, IP attempts and output calls.
  queue.push({now,txHistory.evictions(),tx,out,txAttempts,outputCalls,p->remote_port,25,0});
}
#endif

tcp_pcb* findActive(uint32_t remote,uint32_t local,uint16_t port) {
  for(tcp_pcb* p=tcp_active_pcbs;p;p=p->next) {
    if(p->local_port==WEB_PORT && p->remote_port==port &&
       IP_IS_V4(&p->remote_ip) && IP_IS_V4(&p->local_ip) &&
       ip_addr_get_ip4_u32(&p->remote_ip)==remote &&
       ip_addr_get_ip4_u32(&p->local_ip)==local)return p;
  }
  return nullptr;
}
void tcpSnapshot(const tcp_pcb* p,uint8_t kind) {
  // 13 prepare-before, 16 commit-before, 18 fast-before.
  // state PCB state; caller remote IPv4; heap/block send/cwnd windows;
  // seq snd_nxt; ack lastack. Companion 15: queue heads and timers.
  queue.push({millis(),ip_addr_get_ip4_u32(&p->remote_ip),
              uint32_t(p->snd_wnd),uint32_t(p->cwnd),p->snd_nxt,p->lastack,
              p->remote_port,kind,static_cast<uint8_t>(p->state)});
  const uint32_t unacked=p->unacked?lwip_ntohl(p->unacked->tcphdr->seqno):0;
  const uint32_t unsent=p->unsent?lwip_ntohl(p->unsent->tcphdr->seqno):0;
  // Kind 15 state: queue presence bits; caller: triggering kind;
  // heap: rto ticks (signed 16-bit encoded unsigned); block: rtime likewise;
  // seq/ack: first unacked/unsent sequence; kind 17: nrtx, snd_queuelen.
  const uint8_t present=(p->unacked?1:0)|(p->unsent?2:0);
  queue.push({millis(),kind,uint16_t(p->rto),uint16_t(p->rtime),unacked,unsent,
              p->remote_port,15,present});
  queue.push({millis(),kind,uint32_t(p->snd_queuelen),uint32_t(p->snd_buf),0,0,
              p->remote_port,17,p->nrtx});
}
#if !HTTP_ASYNC_PHY_DETAIL
void dumpAckHistory(const tcp_pcb* p) {
  const uint32_t remote=ip_addr_get_ip4_u32(&p->remote_ip);
  const uint32_t local=ip_addr_get_ip4_u32(&p->local_ip);
  const uint32_t now=millis();
  unsigned seen=0;
  ackHistory.newest([&](const AckSample& a){
    if(uint32_t(now-a.ms)>10000)return false;
    if(a.port!=p->remote_port || a.remote!=remote || a.local!=local)return true;
    // Kind 14: matched bits (1 before, 2 after), caller raw TCP flags,
    // heap/block lastack before/after, seq/ack input sequence/ack.
    queue.push({a.ms,a.flags,a.before,a.after,a.seq,a.ack,a.port,14,a.matched});
    // Kind 19: same sample, raw advertised window; IPv4 source/destination.
    queue.push({a.ms,a.remote,a.window,a.local,a.seq,a.ack,a.port,19,a.flags});
    return ++seen<4;
  });
  // Explicit marker even when no history matches. Global ring may have overwritten it.
  queue.push({now,remote,seen,local,0,0,p->remote_port,20,0});
}
#endif
bool webV4(const tcp_pcb* p) {
  return p && p->local_port==WEB_PORT && IP_IS_V4(&p->remote_ip) && IP_IS_V4(&p->local_ip);
}
}

#if HTTP_ASYNC_PHY_DETAIL
void async_trace::installPhyCapture() {
  if(!phy_capture)phy_capture=capturePhy;
  queue.push({millis(),0,0,0,0,0,0,28,uint8_t(phy_capture==capturePhy)});
}
#endif
extern "C" void __real_tcp_input(pbuf*,netif*);
extern "C" void __wrap_tcp_input(pbuf* p,netif* inp) {
  // Read only before lwIP consumes pbuf. tcp_input receives TCP header at payload.
  uint8_t header[20];
  async_probe::AckHeader h{};
  if(!p || !IP_IS_V4(ip_current_src_addr()) || !IP_IS_V4(ip_current_dest_addr()) ||
     pbuf_copy_partial(p,header,sizeof(header),0)!=sizeof(header) ||
     !async_probe::parseAck(header,p->tot_len,h) || h.destination!=WEB_PORT) {
    __real_tcp_input(p,inp);
    return;
  }
  AckSample a{};
  a.ms=millis();
  a.remote=ip_addr_get_ip4_u32(ip_current_src_addr());
  a.local=ip_addr_get_ip4_u32(ip_current_dest_addr());
  a.port=h.source;a.seq=h.sequence;a.ack=h.ack;a.window=h.window;a.flags=h.flags;
  if(const auto* pcb=findActive(a.remote,a.local,a.port)){a.before=pcb->lastack;a.matched=1;}
#if HTTP_ASYNC_PHY_DETAIL
  observeTcp(a,false);
#endif
  __real_tcp_input(p,inp);
  // Never access the old pbuf/PCB after input: they may have been freed.
  if(const auto* pcb=findActive(a.remote,a.local,a.port)){a.after=pcb->lastack;a.matched|=2;}
#if HTTP_ASYNC_PHY_DETAIL
  observeTcp(a,true);
#else
  ackHistory.push(a);
#endif
#if HTTP_ASYNC_TCP_TX_DETAIL
  pruneTx(a);
#endif
}

extern "C" err_t __real_tcp_rexmit_rto_prepare(tcp_pcb*);
extern "C" err_t __wrap_tcp_rexmit_rto_prepare(tcp_pcb* p) {
  const bool trace=webV4(p);
  const uint16_t port=trace?p->remote_port:0;
  if(trace){tcpSnapshot(p,13);
#if !HTTP_ASYNC_PHY_DETAIL
    dumpAckHistory(p);
#endif
#if HTTP_ASYNC_TCP_TX_DETAIL
    dumpTxHistory(p);
#endif
  }
  const err_t result=__real_tcp_rexmit_rto_prepare(p);
  if(trace)queue.push({millis(),0,0,0,0,0,port,21,static_cast<uint8_t>(result)});
  return result;
}
extern "C" void __real_tcp_rexmit_rto_commit(tcp_pcb*);
extern "C" void __wrap_tcp_rexmit_rto_commit(tcp_pcb* p) {
  if(webV4(p))tcpSnapshot(p,16);
  __real_tcp_rexmit_rto_commit(p);
}
extern "C" void __real_tcp_rexmit_fast(tcp_pcb*);
extern "C" void __wrap_tcp_rexmit_fast(tcp_pcb* p) {
  if(webV4(p)){tcpSnapshot(p,18);
#if !HTTP_ASYNC_PHY_DETAIL
    dumpAckHistory(p);
#endif
#if HTTP_ASYNC_TCP_TX_DETAIL
    dumpTxHistory(p);
#endif
  }
  __real_tcp_rexmit_fast(p);
}

#if HTTP_ASYNC_TCP_TX_DETAIL
extern "C" err_t __real_tcp_output(tcp_pcb*);
extern "C" err_t __wrap_tcp_output(tcp_pcb* p) {
  if(!webV4(p))return __real_tcp_output(p);
  ++outputCalls;
#if HTTP_ASYNC_PHY_DETAIL
  return __real_tcp_output(p);
#else
  // Only calls with queued unsent data are retained. Empty/ACK-only calls
  // are not useful for locating missing response data.
  if(!p->unsent)return __real_tcp_output(p);
  OutputSample o{};
  o.ms=millis();
  o.remote=ip_addr_get_ip4_u32(&p->remote_ip);
  o.local=ip_addr_get_ip4_u32(&p->local_ip);
  o.port=p->remote_port;
  o.before=readQueues(p);
  const err_t result=__real_tcp_output(p);
  o.result=static_cast<uint8_t>(result);
  if(const auto* active=findActive(o.remote,o.local,o.port)){
    o.after=readQueues(active);o.matched=1;
  }
  outputHistory.push(o);
  return result;
#endif
}

extern "C" err_t __real_ip4_output_if(pbuf*,const ip4_addr_t*,const ip4_addr_t*,
                                     u8_t,u8_t,u8_t,netif*);
extern "C" err_t __wrap_ip4_output_if(pbuf* p,const ip4_addr_t* src,const ip4_addr_t* dst,
                                     u8_t ttl,u8_t tos,u8_t proto,netif* n) {
  // At this entry pbuf contains the transport header, not an Ethernet frame.
  // Non-TCP and header-included calls are passed through unchanged.
  uint8_t header[20];
  async_probe::TxHeader h{};
  if(proto!=6 || !p || !src || !dst ||
     pbuf_copy_partial(p,header,sizeof(header),0)!=sizeof(header) ||
     !async_probe::parseTx(header,p->tot_len,h) || h.source!=WEB_PORT)
    return __real_ip4_output_if(p,src,dst,ttl,tos,proto,n);
  TxSample t{};
  t.ms=millis();t.remote=ip4_addr_get_u32(dst);t.local=ip4_addr_get_u32(src);
  t.port=h.destination;t.payload=h.payload;t.seq=h.seq;t.ack=h.ack;t.flags=h.flags;
#if HTTP_ASYNC_PHY_DETAIL
  // Insert before output: capture runs synchronously inside it.
  t.id=++txAttempts;
  txHistory.push(t,t.ms);
  const err_t result=__real_ip4_output_if(p,src,dst,ttl,tos,proto,n);
  txHistory.mutate([&](TxSample& entry){
    if(entry.id==t.id){entry.result=static_cast<uint8_t>(result);entry.link.flags|=async_probe::IpReturned;}
  });
#else
  const err_t result=__real_ip4_output_if(p,src,dst,ttl,tos,proto,n);
  t.result=static_cast<uint8_t>(result);
  ++txAttempts;
  txHistory.push(t,millis());
#endif
  return result;
}
#endif
#endif
#endif
