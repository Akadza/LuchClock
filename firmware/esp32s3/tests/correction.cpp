#include "check.hpp"
#include "luch/console.hpp"
#include "luch/correction.hpp"
#include "luch/record.hpp"
#include <algorithm>
using namespace luch;
static void math() {
    Settings s;
    CHECK(correction::lead(s)==0);
    s.correctionPolicy=1;
    for (unsigned m=1;m<=10;++m) {
        s.autoStepMin=m;
        const auto best=correction::lead(s);
        const auto w=m*(cfg::minuteMs-cfg::fastDriveMsPerMinute);
        CHECK(best*2==w);
        for (Ms l=0;l<=w;++l)
            CHECK((std::max(l,w-l)==best)==(l==best));
        for (Ms d=cfg::fastDriveMsPerMinute;d<=cfg::slowDriveMsPerMinute;++d) {
            const Ms width=m*(cfg::minuteMs-d);
            CHECK(std::max(best,width-best)==best);
            CHECK(m*d+width==m*cfg::minuteMs);
        }
        CHECK(correction::stopThreshold(best)<0);
    }
    for (unsigned m=1;m<=10;++m) {
        s.autoStepMin=m;
        s.correctionPolicy=2;
        for (auto d=cfg::fastDriveMsPerMinute;d<=cfg::slowDriveMsPerMinute;++d) {
            s.driveMsPerMinute=d;
            const auto dt=m*d;
            CHECK(correction::lead(s)==(m*cfg::minuteMs-dt)/2);
            const auto first=correction::nextSlot(s,0);
            CHECK(first+(dt+1)/2==m*cfg::minuteMs);
            CHECK(correction::nextSlot(s,first)==first);
            CHECK(correction::nextSlot(s,first+1)==first+m*cfg::minuteMs);
        }
    }
    const auto old=Record{s,1024,true};
    auto w=encode(old);
    Record result;
    CHECK(decode(w,result) && result.settings==s);
    CHECK(!decode(w,result,oldRecordBytes));
    w[1]=2;
    CHECK(!decode(w,result,recordV2Bytes));
    w[17]=1;
    CHECK(decode(w,result,recordV2Bytes) && result.settings.correctionPolicy==1 &&
          result.settings.driveMsPerMinute==cfg::nominalDriveMsPerMinute);
    w[1]=1;
    CHECK(!decode(w,result));
    CHECK(decode(w,result,oldRecordBytes) && result.settings.autoStepMin==10);
    CHECK(result.calibrated && result.offset==1024 && !result.settings.correctionPolicy &&
          !result.settings.groupEnabled);
    CHECK(!decode(w,result,oldRecordBytes-1));
}
static void guarded(Ms lag,Ms expected) {
    Record boot;
    boot.settings.correctionPolicy=1;
    Controller c(boot);
    for (Ms t=0;t<=1050;t+=25) {
        Sample sample{t,0,cfg::magnetGood,true};
        Reference ref{lag+t-1050,t};
        c.tick(t,&sample,&ref);
        if (t==50) CHECK(c.hour(0) && c.setMode(Mode::Auto));
    }
    CHECK(c.running() && c.runLead()==expected);
    const Sample bad{1075,0,0,false};
    c.tick(1075,&bad);
    CHECK(!c.running() && !c.runLead() && c.fault()==Fault::Encoder);
}
static void manual() {
    Record boot;
    boot.settings.manualLimitSec=3;
    Controller c(boot);
    Command cmd;
    for (Ms t=0;t<=2050;t+=cfg::controlMs) {
        Sample sample{t,0,cfg::magnetGood,true};
        c.tick(t,&sample);
        if (t==50) CHECK(c.setMode(Mode::Manual));
        if (t==1050) {
            CHECK(!c.fresh() && !c.sensor().known() && !c.forward(4));
            CHECK(parse("run_for 0",cmd) && !execute(c,cmd,boot));
            CHECK(parse("run_for 1",cmd) && execute(c,cmd,boot));
            CHECK(c.remaining()==1000 && !c.forward(2));
        }
        if (t==2045) CHECK(c.remaining()==5);
    }
    CHECK(!c.running() && !c.remaining() && c.pause()==15000 && !c.forward());
}
int main() {
    math();
    guarded(5000,49000);
    guarded(cfg::maxCorrectionMs-49000,49000);
    guarded(cfg::maxCorrectionMs-48999,0);
    manual();
    std::puts("PASS correction envelope, timed manual, lockout, v1 migration");
}
