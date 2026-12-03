#include "../src/web/async_tcp_detail_history.h"
#include <cassert>
int main() {
  async_probe::RecentHistory<int,3> history;
  unsigned count=0;
  history.newest([&](int){++count;return true;});
  assert(count==0);
  for(int n=1;n<=5;++n)history.push(n);
  int expected=5;
  history.newest([&](int n){assert(n==expected--);return true;});
  assert(expected==2);
  count=0;
  history.newest([&](int n){assert(n==5);++count;return false;});
  assert(count==1);
  uint8_t h[20]={0x12,0x34,0,80,0x12,0x34,0x56,0x78,0xfe,0xdc,0xba,0x98,0x50,0x10,0xff,0xff};
  async_probe::AckHeader a{};
  assert(async_probe::parseAck(h,20,a));
  assert(a.source==0x1234 && a.destination==80 && a.sequence==0x12345678u && a.ack==0xfedcba98u && a.window==65535);
  assert(!async_probe::parseAck(h,19,a));
  h[12]=0x60;assert(!async_probe::parseAck(h,20,a));assert(async_probe::parseAck(h,24,a));
  h[13]=2;assert(!async_probe::parseAck(h,24,a));
  h[12]=0x40;h[13]=0x10;assert(!async_probe::parseAck(h,20,a));
}
