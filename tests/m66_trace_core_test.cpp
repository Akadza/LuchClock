#include "../experiments/m66/M66TraceCore.h"
#include <assert.h>
#include <string.h>

using namespace M66;
static void w16(uint8_t* b,unsigned v) { b[0]=uint8_t(v>>8); b[1]=uint8_t(v); }
static void v4(uint8_t* b,unsigned ipLen,unsigned proto) {
  memset(b,0,96); b[0]=2; w16(b+12,0x0800); b[14]=0x45;
  w16(b+16,ipLen); w16(b+18,0x1234); b[23]=uint8_t(proto);
  b[26]=192; b[29]=1; b[30]=192; b[33]=2;
}
int main() {
  uint8_t b[96];
  v4(b,40,6); w16(b+34,80); w16(b+36,12345); b[47]=0x12;
  Meta m=parse(b,54,54);
  assert(m.valid==(L2|V4|Ports|TcpFlags) && m.group==Individual);
  assert(m.ipId==0x1234 && m.sourcePort==80 && m.destPort==12345 && m.tcpFlags==0x12);
  for(unsigned n=0;n<54;++n) {
    Meta p=parse(b,n,54);
    if(n<14) assert(!p.valid);
    if(n<34) assert(!(p.valid&V4));
    if(n<38) assert(!(p.valid&Ports));
    if(n<48) assert(!(p.valid&TcpFlags));
  }
  assert(!parse(nullptr,54,54).valid && !parse(b,55,54).valid);
  w16(b+20,1); assert(parse(b,54,54).valid==(L2|V4));
  w16(b+20,0x2000); assert(parse(b,54,54).valid&Ports);
  w16(b+16,20); assert(parse(b,54,54).valid==(L2|V4)); // padding
  w16(b+16,60); assert(parse(b,54,54).valid==L2);
  v4(b,24,17); b[14]=0x46; assert(parse(b,38,38).valid==(L2|V4));
  b[14]=0x44; assert(parse(b,38,38).valid==L2);
  v4(b,52,1); b[34]=3; b[35]=3;
  b[42]=0x45; w16(b+44,44); w16(b+46,0x4321); b[51]=17;
  w16(b+62,55555); w16(b+64,53);
  Meta ic=parse(b,66,66);
  assert(ic.valid==(L2|V4|Icmp|QuoteV4|QuotePorts));
  assert(ic.icmpType==3 && ic.icmpCode==3 && ic.quoteIpId==0x4321);
  assert(ic.quoteSourcePort==55555 && ic.quoteDestPort==53);
  for(unsigned n=0;n<66;++n) {
    Meta p=parse(b,n,66);
    if(n<62) assert(!(p.valid&QuoteV4));
    assert(!(p.valid&QuotePorts));
  }
  w16(b+48,1); assert(!(parse(b,66,66).valid&QuotePorts));
  memset(b,0,sizeof(b)); memset(b,255,6);
  w16(b+12,0x0806); w16(b+14,1); w16(b+16,0x0800);
  b[18]=6; b[19]=4; w16(b+20,1);
  assert(parse(b,42,42).group==Broadcast && parse(b,42,42).arpOp==1);
  b[0]=1; assert(parse(b,42,42).group==Multicast);
  assert(!(parse(b,41,42).valid&Arp));
  memset(b,0,sizeof(b)); w16(b+12,0x86dd); b[14]=0x60; b[20]=58;
  w16(b+18,8); b[54]=135; assert(parse(b,62,62).valid==(L2|V6|Icmp));
  b[20]=0; assert(parse(b,62,62).valid==(L2|V6)); // extension header
  assert(parse(b,62,61).valid==0);

  Journal j={}; uint32_t gens[8]={1,2,3,4,5,6,7,8};
  uint32_t times[8]={UINT32_MAX,10,20,30,40,50,60,70};
  for(unsigned i=0;i<7;++i) j.allocated(i,gens[i],times[i],m);
  j.allocated(8,9,0,m); j.recycled(8,9);
  // Slot 7 is initial busy, 5 has stale generation, 4 reused same generation
  // but a different alloc timestamp, 3 recycled, 2 has delayed stale recycle.
  j.allocated(5,99,times[5],m); j.allocated(4,gens[4],41,m);
  j.recycled(3,gens[3]); j.recycled(2,gens[2]+1);
  assert(j.failed(80,0x1234,ic,255,127,gens,times,true,0x44));
  assert(j.records[0].matched==0x47 && j.records[0].queueValid);
  assert(j.records[0].slots[0].allocUs==UINT32_MAX);
  assert(!j.records[0].slots[7].present && !j.records[0].slots[5].present);
  assert(j.records[0].attempted.quoteDestPort==53);
  j.allocated(0,2,81,ic);
  assert(j.records[0].slots[0].generation==1 && j.records[0].slots[0].meta.sourcePort==80);
  assert(j.failed(82,0x1234,Meta{},1,1,gens,times,true,2));
  assert(!j.records[1].queueValid && j.records[1].queueMask==0 && !j.records[1].matched);
  assert(!j.failed(83,0x1234,ic,255,127,gens,times) && j.missed==1);
}
