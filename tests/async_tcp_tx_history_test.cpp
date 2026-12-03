#include "../src/web/async_tcp_tx_history.h"
#include <cassert>
struct Sample {uint32_t ms,seq;uint16_t port;};
int main() {
  using namespace async_probe;
  uint8_t h[20]={0,80,0x12,0x34,0xff,0xff,0xff,0xfe,0,0,0,7,0x50,0x18,0,0};
  TxHeader t{};
  assert(parseTx(h,556,t) && t.source==80 && t.destination==0x1234 && t.payload==536 && t.seq==0xfffffffeu && t.ack==7);
  assert(!parseTx(h,20,t)); // ACK without sequence consumption
  h[13]=0x11;assert(parseTx(h,20,t) && seqSpan(t.payload,t.flags)==1);
  h[12]=0x60;assert(!parseTx(h,20,t));assert(parseTx(h,24,t));
  h[12]=0x40;assert(!parseTx(h,24,t));assert(!parseTx(h,19,t));
  assert(ackCovers(2,0xfffffffeu,4));assert(!ackCovers(1,0xfffffffeu,4));
  assert(seqOverlap(0xfffffffeu,4,0,2));assert(!seqOverlap(0xfffffffeu,2,0,2));
  assert(!seqOverlap(10,0,10,2));assert(seqSpan(536,0x11)==537);
  OutstandingHistory<Sample,2> history;
  history.push({0xfffffff0u,10,80},0xfffffff0u);
  history.push({0xfffffff1u,20,81},0xfffffff1u);
  history.eraseIf([](const Sample& s){return s.port==81;});
  history.push({1,30,82},1);
  assert(history.evictions()==0);
  history.push({2,40,83},2);
  assert(history.evictions()==1);
  unsigned count=0;
  history.visit([&](const Sample& s){assert(s.port==82 || s.port==83);++count;return true;});
  assert(count==2);
  history.eraseIf([](const Sample&){return true;});count=0;
  history.visit([&](const Sample&){++count;return true;});assert(count==0);
}
