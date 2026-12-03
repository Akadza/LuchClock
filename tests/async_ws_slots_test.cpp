#include "../src/web/async_ws_slots.h"
#include <cassert>
#include <cstring>
int main(){
  using async_probe::WsSlots;
  WsSlots q;
  assert(!q.add(0,0));
  for(uint32_t id=1;id<=4;++id)assert(q.add(id,0));
  assert(!q.add(5,0) && !q.add(1,0));
  const uint8_t status[]="status",events[]="events",bad[]="delete";
  assert(q.request(1,status,6,true,10));
  assert(std::strcmp(q.find(1)->path,"/api/status")==0);
  assert(!q.expired(*q.find(1),3009) && q.expired(*q.find(1),3010));
  assert(!q.request(1,events,6,true,11) && q.find(1)->reject);
  q.remove(1);assert(!q.find(1));assert(q.add(5,0xfffffff0u));
  assert(q.request(5,events,6,true,0xfffffff0u));
  assert(!q.expired(*q.find(5),0x10u));
  q.find(5)->path=nullptr;
  assert(!q.expired(*q.find(5),0x10u));
  assert(q.expired(*q.find(5),0xfffffff0u+20000u));
  assert(!q.request(2,bad,6,true,10) && q.find(2)->reject);
  assert(!q.request(3,status,6,false,10) && q.find(3)->reject);
  assert(!q.request(4,status,5,true,10) && q.find(4)->reject);
  assert(!q.request(99,events,6,true,10));
  assert(&q.next()==&q.slots[0]);assert(&q.next()==&q.slots[1]);
  assert(&q.next()==&q.slots[2]);assert(&q.next()==&q.slots[3]);
  assert(&q.next()==&q.slots[0]);
}
