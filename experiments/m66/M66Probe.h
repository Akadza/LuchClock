#pragma once
#include "M65Probe.h"
#include "M66TraceCore.h"
namespace M66 {
static Journal journal{};
struct Info {uint32_t id,queueUs;uint8_t actualFree,flags,cls,other;};
static Info info[2]{};
static uint8_t sent=0,phase=0;
static uint32_t writeErr=0,lastReport=0;

// Same pbuf layout and caller gate as M65. Bounded contiguous header only.
// Read each aligned word once. Do not retain or dereference pbuf after alloc.
template<class R> static Meta checkedPrefix(uintptr_t pb,R rd){
  if((pb&3)||!M65::dram(pb,12))return parse(nullptr,0,0);
  const uintptr_t p=rd(pb+4);
  const uint32_t n=rd(pb+8);const unsigned total=n&65535,seg=n>>16;
  if(seg<14||seg>total||total>2304||!M65::dram(p,14))return parse(nullptr,0,0);
  const unsigned length=seg<96?seg:96;
  const uintptr_t lo=p&~uintptr_t(3),hi=(p+length+3)&~uintptr_t(3);
  if(!M65::dram(lo,unsigned(hi-lo)))return parse(nullptr,0,0);
  uint8_t bytes[96];unsigned j=0;
  for(uintptr_t a=lo;a<hi;a+=4){
    const uint32_t w=rd(a);
    for(unsigned k=0;k<4;++k)if(a+k>=p&&a+k<p+length)bytes[j++]=uint8_t(w>>(k*8));
  }
  return parse(bytes,j,total);
}
static Meta beforeAlloc(uintptr_t input,uint32_t pc,uintptr_t base){
  if(!M65::enabled||pc<base||pc-base!=0x9b)return parse(nullptr,0,0);
  return checkedPrefix(input,Pool61::readWord);
}
static void afterAlloc(uintptr_t p,const Meta& meta,uint32_t oldHead){
  if(!M65::enabled)return;
  auto& r=Pool61::rec;
  if(p){
    int k=r.layout.index(p);if(k<0)return;
    const auto& s=r.slots[k];journal.allocated(unsigned(k),s.allocN,s.allocUs,meta);return;
  }
  // Require the exact existing failure record, not a later shadow snapshot.
  if(r.head-oldHead!=1||journal.used>=2){
    if(journal.missed!=UINT32_MAX)++journal.missed;return;
  }
  const auto& f=r.queue[oldHead%Pool61::Recorder::CAP];
  if(f.id!=r.c.f){if(journal.missed!=UINT32_MAX)++journal.missed;return;}
  uint32_t gens[8],times[8];for(unsigned i=0;i<8;++i){gens[i]=f.slots[i].allocN;times[i]=f.slots[i].allocUs;}
  const uint32_t qUs=micros();
  auto q=M65::queueLayout.snapshot(r.layout,Pool61::readWord);
  // Post-failure observation only. Double snapshot and shadow checks are not atomic.
  if(f.actual.flags||uint8_t(~f.actual.mask)!=f.busy||r.busy!=f.busy||r.ageKnown!=f.ageKnown)q.valid=false;
  for(unsigned i=0;i<8;++i)if(gens[i]!=r.slots[i].allocN||times[i]!=r.slots[i].allocUs)q.valid=false;
  const unsigned idx=journal.used;
  if(journal.failed(f.us,f.pc,meta,f.busy,f.ageKnown,gens,times,q.valid,q.mask))
    info[idx]={f.id,qUs,f.actual.mask,f.actual.flags,f.classification,q.other};
}
static void afterRecycle(M65::PpToken t){
  if(t.slot>=0)journal.recycled(unsigned(t.slot),t.gen);
}
static void drain(){
  if(!M65::enabled)return;
  char line[128];int n=0;
  if(sent<journal.used){
    const auto& f=journal.records[sent];const auto& a=info[sent];
    if(!phase)n=snprintf(line,sizeof(line),"[M66FAIL] %08lx %08lx %08lx %02x %02x %02x %02x %02x %u %u %02x %u %08lx\n",
       (unsigned long)a.id,(unsigned long)f.failUs,(unsigned long)f.caller,unsigned(f.busy),unsigned(f.ageKnown),unsigned(f.matched),unsigned(a.actualFree),unsigned(a.flags),unsigned(a.cls),unsigned(f.queueValid),unsigned(f.queueMask),unsigned(a.other),(unsigned long)a.queueUs);
    else {
      const int slot=int((phase-1)/2)-1;
      const auto& m=slot<0?f.attempted:f.slots[slot].meta;
      const uint32_t gen=slot<0?0:f.slots[slot].generation,us=slot<0?f.failUs:f.slots[slot].allocUs;
      if(phase&1)n=snprintf(line,sizeof(line),"[M66PKT] %08lx %d %08lx %08lx %04x %04x %lu %u %u %04x %04x %04x %02x\n",
        (unsigned long)a.id,slot,(unsigned long)gen,(unsigned long)us,unsigned(m.valid),unsigned(m.etherType),(unsigned long)m.length,unsigned(m.group),unsigned(m.protocol),unsigned(m.ipId),unsigned(m.sourcePort),unsigned(m.destPort),unsigned(m.tcpFlags));
      else n=snprintf(line,sizeof(line),"[M66MORE] %08lx %d %08lx %08lx %02x %02x %02x %04x %04x %04x %04x\n",
        (unsigned long)a.id,slot,(unsigned long)m.sourceV4,(unsigned long)m.destV4,unsigned(m.icmpType),unsigned(m.icmpCode),unsigned(m.quoteProtocol),unsigned(m.quoteIpId),unsigned(m.quoteSourcePort),unsigned(m.quoteDestPort),unsigned(m.arpOp));
    }
    const auto res=Pool61::send(line,n,sizeof(line));
    if(res==Pool61::WRITE_ERROR){++writeErr;++sent;phase=0;}
    else if(res==Pool61::SENT&&++phase==19){++sent;phase=0;}
    return;
  }
  const uint32_t now=millis();if(uint32_t(now-lastReport)<5000)return;
  n=snprintf(line,sizeof(line),"[M66STAT] captured=%u sent=%u missed=%lu err=%lu bytes=%u\n",unsigned(journal.used),unsigned(sent),(unsigned long)journal.missed,(unsigned long)writeErr,unsigned(sizeof(journal)));
  const auto res=Pool61::send(line,n,sizeof(line));if(res!=Pool61::WAIT){lastReport=now;if(res==Pool61::WRITE_ERROR)++writeErr;}
}
}
