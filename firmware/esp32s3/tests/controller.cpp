#include "check.hpp"
#include "luch/controller.hpp"
#include <cstdio>

using namespace luch;
struct Rig {
    Controller c;
    Ms t = 0;
    explicit Rig(Record boot = {}) : c(boot) {}
    void read(unsigned raw, Ms elapsed = 25, unsigned magnet = 0x20, bool ok = true) {
        t += elapsed;
        const Sample s{t,std::uint16_t(raw), std::uint8_t(magnet),ok};
        c.tick(t,&s);
        CHECK(!c.running() || (c.mode()!=Mode::Off && c.fault()==Fault::None && c.sensor().valid()));
    }
    void hold(unsigned raw, unsigned n = 2) { while (n--) read(raw); }
    void sync(Ms time) { Reference ref{time,t}; c.tick(t,nullptr,&ref); }
    void manual(unsigned raw=0) {
        hold(raw);
        CHECK(c.setMode(Mode::Manual) && !c.forward() && !c.healthy());
        hold(raw,40);
        CHECK(c.healthy());
    }
    void automatic(Ms target = 60000) {
        hold(0);
        CHECK(c.hour(0));
        CHECK(!c.setMode(Mode::Auto));
        sync(target);
        CHECK(c.setMode(Mode::Auto));
        hold(0,40);
        if (c.mode()==Mode::Auto) CHECK(!c.hour(1) && !c.apply({}));
    }
};
static void observation() {
    CHECK(Sample::decode(1,0x20,0xff,255).raw==4095);
    for (unsigned i=0;i<256;++i) {
        const auto m=Sample::decode(1,i,0,0);
        CHECK(m.usable()==((i&0x38)==0x20));
    }
    Rig r;
    r.read(4095);
    CHECK(!r.c.healthy() && !r.c.hour(4) && !r.c.setMode(Mode::Manual));
    r.read(4095);
    CHECK(!r.c.hour(12) && !r.c.hour(256) && r.c.hour(11));
    for (int i=0;i<20;++i) { r.read(0); r.read(4094); }
    CHECK(r.c.sensor().position()==cfg::cycle-16);
    r.hold(2);
    CHECK(r.c.sensor().position()==32);
    r.hold(4094);
    CHECK(!r.c.sensor().known() && r.c.healthy() && r.c.hour(0));
    r.hold(2046);
    CHECK(!r.c.sensor().known() && r.c.healthy());
    CHECK(r.c.hour(5));
    r.hold(2600);
    CHECK(!r.c.sensor().known());
    CHECK(r.c.hour(3));
    const auto revision=r.c.journal().revision();
    r.hold(2600,100);
    CHECK(r.c.journal().revision()==revision);
    for (auto raw:{2560u,3100u,4096u}) {
        Rig v;
        v.manual(2600);
        CHECK(v.c.hour(11));
        v.hold(raw);
        CHECK(!v.c.healthy() && !v.c.forward() && v.c.sensor().known());
        v.hold(2600);
        CHECK(v.c.healthy() && v.c.sensor().known());
    }
    for (auto code:{0,0x30,0x28,0x38}) {
        Rig v;
        v.manual();
        CHECK(v.c.hour(0) && v.c.forward());
        v.read(0,25,code);
        for (int i=1;i<20;++i) v.read(i%2?1000:4093,25, i%3?0x20:code);
        CHECK(v.c.running() && !v.c.healthy());
        v.read(0);
        CHECK(!v.c.running() && v.c.fault()==Fault::Encoder && !v.c.sensor().known());
        v.hold(0,50);
        CHECK(!v.c.forward() && v.c.resetFault() && !v.c.resetFault() && !v.c.running());
    }
}
static void gaps() {
    for (Ms gap:{500u,1500u,4999u}) {
        Rig r;
        r.hold(5);
        CHECK(r.c.hour(2));
        r.c.tick(r.t+gap);
        CHECK(!r.c.healthy() && !r.c.setMode(Mode::Manual));
        r.read(5,gap);
        CHECK(!r.c.healthy() && r.c.sensor().known());
        r.read(5);
        CHECK(r.c.healthy() && r.c.sensor().known());
    }
    for (int i=0;i<7;++i) {
        Rig r;
        r.hold(42);
        CHECK(r.c.hour(5));
        if (i==0) r.read(42,5000);
        if (i==1) r.read(43,500);
        if (i==2) r.read(42,500,0x10);
        if (i==3) { r.read(99); r.read(42,500); }
        if (i==4) { r.read(42,500); r.read(42,500); }
        if (i==5) { r.read(42,500); r.read(43); }
        if (i==6) { r.read(42,500); r.read(42,25,0,false); }
        CHECK(!r.c.sensor().known());
    }
    Rig r;
    r.manual();
    CHECK(r.c.hour(11) && r.c.forward());
    Sample replay{r.t,0,0x20,true};
    for (int i=0;i<99;++i) {
        r.t+=5;
        r.c.tick(r.t,&replay);
        CHECK(r.c.running());
    }
    r.c.tick(r.t+5);
    CHECK(!r.c.running() && r.c.fault()==Fault::Encoder && !r.c.sensor().known());
    // With five confirmations at 100 ms an anomalous value cannot be
    // followed by five good samples before the 500 ms hard safety deadline.
    Rig boundary;
    Settings config;
    config.encoderPollMs=100;
    config.encoderStableSamples=5;
    CHECK(boundary.c.apply(config));
    for (int i=0;i<5;++i) boundary.read(0,100);
    CHECK(boundary.c.hour(1) && boundary.c.setMode(Mode::Manual));
    for (int i=0;i<10;++i) boundary.read(0,100);
    boundary.read(300,100);
    for (int i=0;i<5;++i) boundary.read(0,100);
    CHECK(!boundary.c.sensor().known() && boundary.c.mode()==Mode::Off);
    // A changed calibration can move the zero crossing away from raw zero.
    Rig calibrated(Record{{},120,true});
    calibrated.hold(3975);
    CHECK(calibrated.c.hour(11));
    calibrated.hold(3978);
    CHECK(calibrated.c.sensor().known() && calibrated.c.sensor().position()==32);
    calibrated.hold(4095);
    CHECK(!calibrated.c.sensor().known() && calibrated.c.hour(3));
    calibrated.hold(4095,40); // Replenish the physical budget after the hand adjustment.
    calibrated.hold(2);
    CHECK(calibrated.c.sensor().position()/cfg::turn==3);
    Rig slow;
    slow.manual();
    CHECK(slow.c.forward());
    slow.read(0,100);
    CHECK(!slow.c.running() && slow.c.fault()==Fault::Deadline);
    Rig lost;
    lost.manual();
    CHECK(lost.c.forward());
    lost.read(0,5,0,false);
    CHECK(lost.c.fault()==Fault::Encoder && !lost.c.running());
    CHECK(!lost.c.resetFault());
    lost.hold(0,50);
    CHECK(lost.c.fault()==Fault::Encoder && lost.c.resetFault() && !lost.c.forward());
}
static void limits() {
    Rig r;
    Settings s;
    s.manualLimitSec=1;
    CHECK(r.c.apply(s));
    r.manual();
    CHECK(r.c.forward() && !r.c.hour(1) && !r.c.apply(s) && !r.c.forward());
    r.hold(0,39);
    CHECK(r.c.running());
    r.read(0);
    CHECK(!r.c.running() && r.c.pause()==15000 && !r.c.forward());
    CHECK(r.c.setMode(Mode::Off));
    r.hold(0,40);
    s.manualPauseSec=1;
    CHECK(r.c.apply(s) && r.c.pause()==14000 && r.c.hour(0));
    r.sync(0);
    CHECK(!r.c.setMode(Mode::Auto) && r.c.setMode(Mode::Manual));
    r.hold(0,559);
    CHECK(!r.c.forward());
    r.read(0);
    CHECK(!r.c.running() && r.c.forward() && r.c.stop() && !r.c.forward());
    r.hold(0,40);
    CHECK(r.c.forward() && r.c.setMode(Mode::Off) && !r.c.running());
    Rig jam;
    s.manualLimitSec=30;
    s.noMotionWarnSec=1;
    CHECK(jam.c.apply(s));
    jam.manual();
    CHECK(jam.c.forward());
    jam.hold(0,30);
    jam.hold(3);
    jam.hold(2,39);
    CHECK(jam.c.running());
    jam.read(3);
    CHECK(jam.c.fault()==Fault::Stall && !jam.c.running());
}
static void settings() {
    for (const auto& f:fields) {
        Settings s;
        s.*f.member=f.max;
        CHECK(valid(s));
        s.*f.member=f.max+1;
        CHECK(!valid(s));
        s.*f.member=f.min;
        CHECK(valid(s));
        if (f.min) { s.*f.member=f.min-1; CHECK(!valid(s)); }
    }
    for (int i=2;i<=5;++i) {
        Rig v;
        Settings s;
        s.encoderStableSamples=i;
        CHECK(v.c.apply(s));
        v.hold(77,i-1);
        CHECK(!v.c.healthy());
        v.read(77);
        CHECK(v.c.healthy() && v.c.hour(5));
        s.encoderStableSamples=(i==2?3:2);
        CHECK(v.c.apply(s) && !v.c.sensor().known());
    }
    for (unsigned m=0;m<60;++m) CHECK(minuteCenter(m)*60/cfg::counts==m);
    Rig r;
    r.hold(4090);
    CHECK(r.c.hour(5));
    Record write;
    r.sync(50000);
    CHECK(!r.c.prepareSave(write,true));
    r.read(4090);
    r.sync(49999);
    Settings s;
    s.autoStepMin=6;
    CHECK(r.c.apply(s) && !r.c.saved());
    CHECK(r.c.prepareSave(write,true) && !r.c.setMode(Mode::Manual) && !r.c.apply({}));
    r.c.finishSave(false);
    CHECK(!r.c.calibrated() && r.c.sensor().known());
    CHECK(r.c.prepareSave(write,true));
    r.c.finishSave(true);
    CHECK(r.c.calibrated() && !r.c.sensor().known() && !r.c.saved());
    CHECK(write.settings.autoStepMin==2 && r.c.sensor().angle()==minuteCenter(0)*16);
    CHECK(!r.c.prepareSave(write,true));
    CHECK(r.c.prepareSave(write,false));
    r.c.finishSave(false);
    CHECK(!r.c.saved());
    CHECK(r.c.prepareSave(write,false));
    r.c.finishSave(true);
    CHECK(r.c.saved() && !r.c.prepareSave(write,false));
    Rig reboot(write);
    reboot.hold(4090);
    CHECK(reboot.c.settings()==s && reboot.c.sensor().angle()==minuteCenter(0)*16);
    CHECK(!reboot.c.sensor().known() && !reboot.c.fresh() && reboot.c.mode()==Mode::Off);
    write.offset=4096;
    CHECK(Controller(write).settings()==Settings{});
}
static void timing() {
    Rig r;
    Settings s;
    s.ntpStaleSec=60;
    CHECK(r.c.apply(s));
    r.t=UINT32_MAX-200;
    r.hold(0);
    r.sync(100000);
    r.c.tick(r.t+59999);
    CHECK(r.c.fresh() && r.c.syncAge()==59999);
    r.t+=60000;
    r.c.tick(r.t);
    CHECK(!r.c.fresh() && !r.c.sensor().known());
    r.sync(160000);
    CHECK(r.c.fresh() && r.c.syncAge()==0);
    Rig j;
    j.automatic();
    CHECK(j.c.running());
    j.sync(61000+cfg::clockJumpMs+1);
    CHECK(j.c.mode()==Mode::Off && !j.c.running() && j.c.fresh());
    Rig stale;
    CHECK(stale.c.apply(s));
    stale.automatic(cfg::cycleMs-5000);
    stale.hold(0,2360);
    CHECK(!stale.c.fresh() && !stale.c.running() && stale.c.mode()==Mode::Off);
    Rig late;
    late.automatic(cfg::maxCorrectionMs);
    CHECK(late.c.fault()==Fault::Excess);
    Rig ambiguous;
    ambiguous.automatic(cfg::cycleMs/2-1000);
    CHECK(ambiguous.c.fault()==Fault::Ambiguous);
    Rig jam;
    jam.automatic();
    jam.hold(0,200);
    CHECK(jam.c.fault()==Fault::Stall && jam.c.mode()==Mode::Off);
    Rig limit;
    s.autoLimitSec=1;
    CHECK(limit.c.apply(s));
    limit.automatic();
    limit.hold(0,40);
    CHECK(limit.c.fault()==Fault::AutoLimit);
    Journal log;
    for (int i=0;i<120;++i) log.append(i,Event::Hour);
    CHECK(log.revision()==120 && log.count()==100 && log.recent(99)->at==20 && !log.recent(100));
    log.clear();
    CHECK(log.revision()==121 && !log.recent(0));
}
int main() {
    observation();
    gaps();
    limits();
    settings();
    timing();
    std::puts("PASS observation, gaps, manual, limits, calibration, persistence, NTP, AUTO faults, events");
}
