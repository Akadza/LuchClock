#include "check.hpp"
#include "luch/settings_rpc.hpp"
using namespace luch;
using namespace luch::settings;
int main() {
    Controller c;
    auto read=handle(c,{Action::Read,100},false);
    CHECK(read.editable && read.saved && read.status==Status::Ok);
    Request change{Action::Apply,100,read.revision,read.values};
    change.values.correctionPolicy=1;
    CHECK(handle(c,change,true).status==Status::Blocked);
    change.deadline=0;
    CHECK(handle(c,change,false).status==Status::Stale);
    change.deadline=100;
    change.values.groupEnabled=2;
    CHECK(handle(c,change,false).status==Status::Invalid);
    change.values.groupEnabled=0;
    change.values.ntpStaleSec=change.values.ntpRequestSec;
    CHECK(handle(c,change,false).status==Status::Invalid);
    change.values.ntpStaleSec=Settings{}.ntpStaleSec;
    auto a=handle(c,change,false);
    CHECK(a.status==Status::Ok && !a.saved && a.revision==read.revision+1);
    CHECK(handle(c,change,false).status==Status::Stale);
    change.revision=a.revision;
    change.action=Action::Save;
    change.values.autoStepMin=3;
    auto pending=handle(c,change,false);
    CHECK(pending.write && !pending.editable && pending.record.settings.autoStepMin==3);
    CHECK(c.settings().autoStepMin==2 && !c.apply({}) && !c.setMode(Mode::Manual));
    CHECK(handle(c,{Action::Failed},false).status==Status::Failed && c.settings()==a.values);
    CHECK(c.settingsRevision()==a.revision && !c.saved() && !c.saving());
    pending=handle(c,change,false);
    CHECK(pending.write);
    auto done=handle(c,{Action::Committed},false);
    CHECK(done.saved && done.values==change.values && done.revision==a.revision+1);
    CHECK(Controller(pending.record).settings()==done.values);
    change.revision=done.revision;
    const auto same=handle(c,change,false);
    CHECK(same.status==Status::Ok && same.saved && !same.write && same.revision==done.revision+1);
    CHECK(c.apply({}));
    change.revision=same.revision;
    CHECK(handle(c,change,false).status==Status::Stale);
    for (Ms t=25;t<=50;t+=25) {
        const Sample s{t,0,0x20,true};
        c.tick(t,&s);
    }
    CHECK(c.setMode(Mode::Manual));
    change.revision=c.settingsRevision();
    CHECK(handle(c,change,false).status==Status::Blocked);
    CHECK(!handle(c,{Action::Read,100},false).editable);
    std::puts("PASS settings: TTL, revision, OTA, manual, NVS failure, reboot, no-op save");
}
