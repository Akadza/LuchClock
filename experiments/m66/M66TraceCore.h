#pragma once
#include <stddef.h>
#include <stdint.h>

// Portable M66 candidate. This module never reads SDK memory or changes TX.
// The adapter must supply a checked contiguous pbuf prefix and total length.
namespace M66 {
enum Group : uint8_t { Individual=0, Multicast=1, Broadcast=2, UnknownGroup=3 };
enum Valid : uint16_t {
  L2=1u<<0, V4=1u<<1, Ports=1u<<2, Icmp=1u<<3, QuoteV4=1u<<4,
  QuotePorts=1u<<5, Arp=1u<<6, V6=1u<<7, TcpFlags=1u<<8
};
struct Meta {
  uint16_t valid, etherType, ipId, sourcePort, destPort;
  uint16_t quoteIpId, quoteSourcePort, quoteDestPort, arpOp;
  uint8_t group, protocol, icmpType, icmpCode, quoteProtocol, tcpFlags;
  uint32_t length, sourceV4, destV4;
};
inline uint16_t be16(const uint8_t* b) {
  return uint16_t((uint16_t(b[0])<<8)|b[1]);
}
inline uint32_t be32(const uint8_t* b) {
  return (uint32_t(b[0])<<24)|(uint32_t(b[1])<<16)|(uint32_t(b[2])<<8)|b[3];
}
inline bool has(size_t n,size_t at,size_t len) { return at<=n && len<=n-at; }

// available is only the first contiguous segment, never pbuf tot_len.
inline Meta parse(const uint8_t* b,size_t available,size_t total) {
  Meta m={}; m.group=UnknownGroup;
  if (total!=uint32_t(total)) return m;
  m.length=uint32_t(total);
  if (!b || available>total || available<14) return m;
  m.valid=L2; m.group=Individual;
  if (b[0]&1) {
    bool all=true;
    for (unsigned i=0;i<6;++i) all=all && b[i]==255;
    m.group=all?Broadcast:Multicast;
  }
  m.etherType=be16(b+12);
  if (m.etherType==0x0806) {
    if (available>=42 && be16(b+14)==1 && be16(b+16)==0x0800 &&
        b[18]==6 && b[19]==4) {
      m.valid|=Arp; m.arpOp=be16(b+20);
      m.sourceV4=be32(b+28); m.destV4=be32(b+38);
    }
    return m;
  }
  if (m.etherType==0x86dd) {
    if (available>=54 && (b[14]>>4)==6 && size_t(be16(b+18))<=total-54) {
      m.valid|=V6; m.protocol=b[20];
      // Extension headers deliberately left to a later bounded parser.
      size_t pl=be16(b+18), n=available-54;
      if (n>pl) n=pl;
      if ((m.protocol==6 || m.protocol==17) && n>=4) {
        m.sourcePort=be16(b+54); m.destPort=be16(b+56); m.valid|=Ports;
      }
      if (m.protocol==6 && n>=14) { m.tcpFlags=b[67]; m.valid|=TcpFlags; }
      if (m.protocol==58 && n>=2) {
        m.icmpType=b[54]; m.icmpCode=b[55]; m.valid|=Icmp;
      }
    }
    return m;
  }
  if (m.etherType!=0x0800 || available<34 || (b[14]>>4)!=4) return m;
  size_t ihl=size_t(b[14]&15)*4, iplen=be16(b+16);
  if (ihl<20 || iplen<ihl || iplen>total-14 || !has(available,14,ihl)) return m;
  m.valid|=V4; m.ipId=be16(b+18); m.protocol=b[23];
  m.sourceV4=be32(b+26); m.destV4=be32(b+30);
  if (be16(b+20)&0x1fff) return m; // non-initial fragment: no L4 fields
  const size_t off=14+ihl;
  size_t n=available-off;
  if (n>iplen-ihl) n=iplen-ihl; // never interpret Ethernet padding as IP
  const uint8_t* p=b+off;
  if ((m.protocol==6 || m.protocol==17) && n>=4) {
    m.sourcePort=be16(p); m.destPort=be16(p+2); m.valid|=Ports;
  }
  if (m.protocol==6 && n>=14) { m.tcpFlags=p[13]; m.valid|=TcpFlags; }
  if (m.protocol!=1 || n<2) return m;
  m.valid|=Icmp; m.icmpType=p[0]; m.icmpCode=p[1];
  if (m.icmpType!=3 || n<28) return m;
  const uint8_t* q=p+8; size_t qn=n-8, qh=size_t(q[0]&15)*4;
  if ((q[0]>>4)!=4 || qh<20 || qh>qn || be16(q+2)<qh) return m;
  m.valid|=QuoteV4; m.quoteIpId=be16(q+4); m.quoteProtocol=q[9];
  if (!(be16(q+6)&0x1fff) && be16(q+2)>=qh+4 && has(qn,qh,4) &&
      (m.quoteProtocol==6 || m.quoteProtocol==17)) {
    m.valid|=QuotePorts; m.quoteSourcePort=be16(q+qh); m.quoteDestPort=be16(q+qh+2);
  }
  return m;
}
struct Live {
  Meta meta;
  uint32_t generation, allocUs;
  bool present;
};
struct Failure {
  uint32_t failUs, caller;
  Meta attempted;
  Live slots[8];
  uint8_t busy, ageKnown, matched, queueMask;
  bool queueValid;
};

// Exactly two immutable snapshots. No allocation, printing, or SDK reads.
// All operations require the existing checked task-context gate. They are
// not interrupt-safe. Caller must supply the authoritative Pool61 state.
struct Journal {
  Live live[8];
  Failure records[2];
  uint32_t missed;
  uint8_t used;
  void allocated(unsigned slot,uint32_t generation,uint32_t us,const Meta& meta) {
    if (slot>=8) return;
    live[slot]=Live{meta,generation,us,true};
  }
  void recycled(unsigned slot,uint32_t generation) {
    if (slot<8 && live[slot].present && live[slot].generation==generation)
      live[slot].present=false;
  }
  bool failed(uint32_t us,uint32_t pc,const Meta& attempted,uint8_t busy,uint8_t known,
              const uint32_t (&generations)[8],const uint32_t (&allocUs)[8],
              bool queueValid=false,uint8_t queueMask=0) {
    if (used>=2) { if (missed!=UINT32_MAX) ++missed; return false; }
    Failure& f=records[used]; f={};
    f.failUs=us; f.caller=pc; f.attempted=attempted; f.busy=busy; f.ageKnown=known&busy;
    f.queueValid=queueValid && !(queueMask&~busy);
    f.queueMask=f.queueValid?queueMask:0;
    for (unsigned i=0;i<8;++i) {
      const uint8_t bit=uint8_t(1u<<i);
      if ((f.ageKnown&bit) && live[i].present &&
          live[i].generation==generations[i] && live[i].allocUs==allocUs[i]) {
        f.slots[i]=live[i]; f.matched|=bit;
      }
    }
    ++used;
    return true;
  }
};
static_assert(sizeof(Meta)<=40,"M66 metadata budget");
static_assert(sizeof(Journal)<=1400,"M66 static journal budget");
} // namespace M66
