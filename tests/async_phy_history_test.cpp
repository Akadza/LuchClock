#include "../src/web/async_phy_history.h"
#include <cassert>
#include <cstring>
int main() {
  using namespace async_probe;
  uint8_t frame[80]{};
  frame[12]=8;frame[14]=0x45;frame[17]=43;frame[23]=6;
  frame[26]=192;frame[27]=168;frame[28]=21;frame[29]=144;
  frame[30]=192;frame[31]=168;frame[32]=20;frame[33]=143;
  frame[35]=80;frame[36]=0x12;frame[37]=0x34;
  frame[41]=5;frame[45]=9;frame[46]=0x50;frame[47]=0x18;
  PhyFrame f{};
  assert(parsePhyFrame(frame,sizeof(frame),f));
  assert(f.sourceIp==0xc0a81590u && f.destinationIp==0xc0a8148fu);
  assert(f.source==80 && f.destination==0x1234 && f.seq==5 && f.ack==9);
  assert(f.payload==3 && f.flags==0x18);
  assert(!parsePhyFrame(frame,56,f));
  assert(!parsePhyFrame(nullptr,80,f));
  for(size_t n=0;n<54;++n)assert(!parsePhyFrame(frame,n,f));
  frame[20]=0x20;assert(!parsePhyFrame(frame,80,f));frame[20]=0;
  frame[21]=1;assert(!parsePhyFrame(frame,80,f));frame[21]=0;
  frame[23]=17;assert(!parsePhyFrame(frame,80,f));frame[23]=6;
  frame[46]=0x60;assert(!parsePhyFrame(frame,80,f));frame[46]=0x50;
  frame[14]=0x46;frame[17]=47;
  std::memmove(frame+38,frame+34,23);
  assert(parsePhyFrame(frame,80,f) && f.seq==5 && f.payload==3);
  LinkEvidence e{};
  e.tx(1,false);e.tx(2,true);e.tx(3,false);
  e.rx(4,8,false);e.rx(5,9,true);e.rx(6,10,false);
  e.tcp(7,9,5,0,1,false);
  assert(e.tcpMatched==1 && e.tcpBefore==5 && !(e.flags&ActiveAfter));
  e.tcp(7,9,5,5,3,true);
  assert(e.flags==127 && e.txAt==2 && e.rxAt==5 && e.rxAck==9 && e.tcpAck==9);
  assert(e.tcpAt==7 && e.tcpMatched==7 && e.tcpBefore==5 && e.tcpAfter==5);
  e.tcp(8,10,5,0,1,false);
  assert(!(e.flags&ActiveAfter) && e.tcpMatched==1 && e.tcpAck==10);
  assert(ackCovers(8,5,3) && !ackCovers(7,5,3));
  assert(ackCovers(1,0xffffffffu,2));
  struct Sample{uint32_t ms;LinkEvidence link;};
  OutstandingHistory<Sample,2> hist;
  hist.push({1,LinkEvidence{}},1);
  hist.mutate([](Sample& s){s.link.rx(2,8,true);});
  hist.visit([](const Sample& s){assert(s.link.flags==RxAllocated);return true;});
}
