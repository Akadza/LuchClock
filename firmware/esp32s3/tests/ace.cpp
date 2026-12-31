#include "check.hpp"
#include "luch/controller.hpp"
#include "luch/ace.hpp"
using namespace luch;
int main() {
    for (int legacy:{0,1}) for (int as:{0,1}) for (int found:{0,1,2}) {
        CHECK(matchesBus(legacy,as,found)==(as+found==1 && found==legacy));
    }
    for (unsigned i=0;i<128;++i) CHECK(decodeACE(aceCodes[i])==i*aceScale);
    CHECK(decodeACE(216)==cfg::counts);
    Controller c({},true);
    Ms t=0;
    auto read=[&](unsigned pos,unsigned n) {
        while (n--) {
            t+=25;
            const Sample s{t,decodeACE(aceCodes[pos%128]),cfg::magnetGood,true};
            c.tick(t,&s);
        }
    };
    read(0,2);
    CHECK(c.hour(0) && c.setMode(Mode::Manual));
    read(0,40);
    for (unsigned i=0;i<1536;++i) {
        read(i,223);
        read(i+1,2);
        CHECK(c.sensor().known() && c.sensor().position()==((i+1)*512)%cfg::cycle);
    }
    Reference ref{0,t};
    c.tick(t,nullptr,&ref);
    CHECK(!c.setMode(Mode::Auto) && c.forward());
    for (unsigned i=0;i<20;++i) {
        read(i,i%2?238:198);
        read(i+1,2);
        CHECK(c.running() && c.healthy());
    }
    CHECK(c.stop());
    read(20,40);
    ref={120000,t};
    c.tick(t,nullptr,&ref);
    Record write;
    CHECK(c.prepareSave(write,true) && write.offset%aceScale==0);
    c.finishSave(true);
    CHECK(!c.sensor().known());
    std::puts("PASS ACE-128 lookup, conflicts, 1536 positions, manual movement and calibration");
}
