#include "check.hpp"
#include "luch/controller.hpp"
#include "luch/plant.hpp"
using namespace luch;

static void measure(unsigned drive, bool disturbance) {
    Plant motor(cfg::cycleMs-90000,drive);
    Controller c;
    for (Ms t=0;t<=121050;t+=cfg::controlMs) {
        motor.advance(cfg::controlMs,c.running());
        const Sample s{t,motor.raw(),std::uint8_t(disturbance && t==25000 ? 0 : cfg::magnetGood),true};
        c.tick(t,t%25==0 ? &s : nullptr);
        if (t==50) CHECK(c.setMode(Mode::Manual));
        if (t==1050) CHECK(c.forward(120));
        CHECK(!c.fresh() && !c.sensor().known() && c.fault()==Fault::None);
    }
    CHECK(!c.running() && c.pause() && motor.dialMs()<cfg::hourMs);
    if (disturbance) CHECK(!c.measuredDrive());
    else {
        const auto d=c.measuredDrive();
        CHECK(d+100>=drive && d<=drive+100);
        std::printf("USB model D=%u measured=%lu ms/min\n",drive,(unsigned long)d);
    }
}
static void phase(unsigned drive,Ms arm) {
    Record boot;
    boot.settings.correctionPolicy=2;
    boot.settings.driveMsPerMinute=drive;
    Controller c(boot);
    Plant motor(0,drive);
    Ms starts=0, last=0;
    for (Ms t=0;t<480000;t+=cfg::controlMs) {
        const bool ran=c.running();
        motor.advance(cfg::controlMs,ran);
        const Sample s{t,motor.raw(),cfg::magnetGood,true};
        const Reference ref{t+(t==180000 ? 1000 : 0),t};
        c.tick(t,t%25==0?&s:nullptr,(t==0 || t==180000 || t==300000)?&ref:nullptr);
        if (t==arm) CHECK(c.hour(0) && c.setMode(Mode::Auto));
        CHECK(c.fault()==Fault::None);
        if (!ran && c.running()) {
            ++starts;
            CHECK(t==starts*120000-drive && (!last || t-last>=120000));
            CHECK(c.runLead()==60000-drive);
            last=t;
        }
    }
    CHECK(starts==4);
}
int main() {
    Ms arm=1000;
    for (unsigned d:{11000,12000,12500,13000}) {
        measure(d,false);
        phase(d,arm);
        arm+=30000;
    }
    measure(12000,true);
    std::puts("PASS different AUTO entry times, NTP adjustments, no early starts, USB speed diagnostics");
}
