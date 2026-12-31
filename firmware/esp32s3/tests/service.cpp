#include "check.hpp"
#include "luch/console.hpp"
#include "luch/record.hpp"
#include <cstring>
using namespace luch;
int main() {
    Controller c;
    Record record;
    Command cmd;
    for (const char* s:{"commit 1","hour 12","forward 1","hour -1","stop;forward","time 43200",
            "set ntpStaleSec 0","hour","reverse","set bad 8","set encoderPollMs 4294967321","jam 2"})
        CHECK(!parse(s,cmd));
    CHECK(parse("hour 11",cmd) && !execute(c,cmd,record));
    CHECK(parse("set encoderPollMs 13",cmd) && execute(c,cmd,record));
    CHECK(!c.saved() && parse("save",cmd) && execute(c,cmd,record) && c.saving());
    CHECK(!execute(c,cmd,record));
    CHECK(execute(c,{Op::Commit,1},record) && !c.saving() && c.saved());
    CHECK(!execute(c,{Op::Commit,1},record));
    CHECK(parse("time 43199",cmd) && !execute(c,cmd,record));
    CHECK(parse("event 0",cmd) && execute(c,cmd,record));
    CHECK(std::strcmp(name(c.journal().recent(0)->kind),"saved")==0);
    CHECK(record.settings.encoderPollMs==13);
    record.calibrated=true;
    record.offset=4095;
    Record other;
    auto w=encode(record);
    CHECK(decode(w,other) && other.settings==record.settings && other.offset==4095);
    for (unsigned i=0;i<w.size();++i) {
        auto bad=w;
        bad[i]=UINT32_MAX;
        CHECK(!decode(bad,other) && other.settings==record.settings);
    }
    w[3]=0;
    CHECK(!decode(w,other));
    std::puts("PASS console commands, bounds and versioned settings record");
}
