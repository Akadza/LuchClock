#include "../src/web/async_trace_queue.h"
#include <cassert>

int main() {
  async_probe::TraceQueue<int, 3> q;
  int value=0;
  assert(!q.peek(value));
  q.push(10); q.push(20); q.push(30);
  assert(q.peek(value) && value==10);
  q.push(40);
  assert(q.dropped()==1);
  assert(q.peek(value) && value==10);
  q.pop();
  q.push(50);
  assert(q.peek(value) && value==20); q.pop();
  assert(q.peek(value) && value==30); q.pop();
  assert(q.peek(value) && value==50); q.pop();
  assert(!q.peek(value)); q.pop();
  q.push(60);
  assert(q.peek(value) && value==60);
  assert(q.dropped()==1);
}
