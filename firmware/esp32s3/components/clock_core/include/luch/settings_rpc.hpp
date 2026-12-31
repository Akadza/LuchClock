#pragma once
#include "controller.hpp"

namespace luch::settings {
enum class Action : std::uint8_t { Read, Apply, Save, Committed, Failed };
struct Request {
    Action action{};
    Ms deadline{};
    std::uint32_t revision{};
    Settings values{};
};
enum class Status : std::uint8_t { Ok, Blocked, Stale, Invalid, Failed };
struct Reply {
    Status status{};
    std::uint32_t revision{};
    bool saved{}, editable{}, write{};
    Settings values{};
    Record record{};
};
// Authoritative decision at the owner tick. No networking, locks or flash writes.
inline Reply handle(Controller& c, const Request& r, bool updating) {
    Reply out;
    using A=Action;
    auto& result=out.status;
    if (r.action==A::Committed || r.action==A::Failed) {
        if (!c.saving()) result=Status::Invalid;
        else {
            c.finishSave(r.action==A::Committed);
            if (r.action==A::Failed) result=Status::Failed;
        }
    } else if (c.now()>=r.deadline) result=Status::Stale;
    else if (r.action!=A::Read) {
        if (r.revision!=c.settingsRevision()) result=Status::Stale;
        else if (!c.remoteEditable() || updating) result=Status::Blocked;
        else if (!valid(r.values) || r.values.ntpStaleSec<=r.values.ntpRequestSec)
            result=Status::Invalid;
        else if (r.action==A::Apply) {
            if (!c.apply(r.values)) result=Status::Blocked;
        } else if (r.action==A::Save) {
            if (!c.stageRemote(r.values,out.record)) result=Status::Blocked;
            else out.write=c.saving();
        } else result=Status::Invalid;
    }
    out.values=c.settings();
    out.revision=c.settingsRevision();
    out.saved=c.saved();
    out.editable=!updating && c.remoteEditable();
    return out;
}
}
