#pragma once
#include "async_tcp_tx_history.h"

namespace async_probe {
// NonOS glue capture exposes Ethernet II, not raw 802.11.
struct PhyFrame {
  uint32_t sourceIp,destinationIp,seq,ack;
  uint16_t source,destination,payload;
  uint8_t flags;
};
inline bool parsePhyFrame(const uint8_t* b,size_t len,PhyFrame& f) {
  if(!b || len<54 || tcpBe16(b+12)!=0x0800)return false;
  const uint8_t* ip=b+14;
  const size_t ihl=size_t(ip[0]&15)*4;
  const size_t total=tcpBe16(ip+2);
  if((ip[0]>>4)!=4 || ihl<20 || total<ihl+20 || total>len-14 ||
     ip[9]!=6 || (tcpBe16(ip+6)&0x3fff))return false;
  const uint8_t* tcp=ip+ihl;
  const size_t thl=size_t(tcp[12]>>4)*4;
  if(thl<20 || thl>total-ihl)return false;
  f={tcpBe32(ip+12),tcpBe32(ip+16),tcpBe32(tcp+4),tcpBe32(tcp+8),
     tcpBe16(tcp),tcpBe16(tcp+2),uint16_t(total-ihl-thl),tcp[13]};
  return true;
}
enum PhyBits : uint8_t {
  DriverAccepted=1, DriverRejected=2, RxAllocated=4, RxNoBuffer=8,
  TcpEntered=16, ActiveBefore=32, ActiveAfter=64, IpReturned=128
};
struct LinkEvidence {
  uint32_t txAt=0,rxAt=0,rxAck=0,tcpAck=0;
  uint32_t tcpAt=0,tcpBefore=0,tcpAfter=0;
  uint8_t flags=0,tcpMatched=0;
  void tx(uint32_t now,bool ok) {
    if(ok || !(flags&DriverAccepted))txAt=now;
    flags|=ok?DriverAccepted:DriverRejected;
  }
  void rx(uint32_t now,uint32_t ack,bool ok) {
    if(ok || !(flags&RxAllocated)){rxAt=now;rxAck=ack;}
    flags|=ok?RxAllocated:RxNoBuffer;
  }
  void tcp(uint32_t now,uint32_t ack,uint32_t before,uint32_t after,
           uint8_t matched,bool returned) {
    tcpAt=now;tcpAck=ack;tcpBefore=before;tcpAfter=after;
    tcpMatched=uint8_t(matched|(returned?4:0));
    // TCP bits describe the latest observation, not earlier matching PCBs.
    flags=uint8_t((flags&~(ActiveBefore|ActiveAfter))|TcpEntered);
    if(matched&1)flags|=ActiveBefore;
    if(matched&2)flags|=ActiveAfter;
  }
};
}
