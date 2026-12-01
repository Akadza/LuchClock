#include "../src/diagnostics/profile_stats.h"
#include <cassert>
#include <initializer_list>
int main(){
 profiling::Stats s;
 for(uint32_t x: {0u,100u,101u,1000u,1001u,5000u,5001u,10000u,10001u,25000u,25001u,100000u,100001u,500000u,500001u})s.record(x);
 assert(s.count==15 && s.maxUs==500001);
 for(unsigned i=0;i<7;++i)assert(s.buckets[i]==2);
 assert(s.buckets[7]==1);
 profiling::Stats g;profiling::Gap gap;
 gap.mark(UINT32_MAX-10,g);assert(g.count==0);
 gap.mark(14,g);assert(g.count==1 && g.totalUs==25 && g.maxUs==25);
 gap.mark(14,g);assert(g.count==2 && g.totalUs==25);
 s.record(UINT32_MAX);s.record(UINT32_MAX);assert(s.totalUs>UINT32_MAX);
}
