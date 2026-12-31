#pragma once
#include "luch/console.hpp"

namespace luch::v1 {
constexpr std::size_t bodyBytes=1536, replyBytes=1024;
struct Snapshot {
    Ms uptime;
    Mode mode;
    Fault fault;
    bool running, sensorOK, known, fresh, linkTime;
    Sample sample;
    unsigned position, target;
};
inline Snapshot snapshot(const Controller& c) {
    const auto& s=c.sensor();
    return {c.now(),c.mode(),c.fault(),c.running(),
        s.valid() && s.last().usable() && c.now()-s.last().at<cfg::gapMs,
        s.known(),c.fresh(),c.syncAge()<cfg::linkTimeLimitMs,s.last(),unsigned(Ms(s.position())*3600/cfg::turn),
        unsigned(c.local()%cfg::cycleMs/1000)};
}
struct Notice {
    const char* code;
    const char* level;
    std::uint32_t value;
};
Notice notice(Entry e);
bool hex(const char* s, std::size_t len);
class Session {
public:
    bool established() const { return connected_; }
    const char* sessionID() const { return established() ? id_ : ""; }
    void reconnect() { connected_=false; result_[0]=0; }
    bool hello(const char* boot, const char* version);
    bool exchange(const Snapshot& state, const Notice* next);
    bool accept(const char* reply);
    const char* body() const { return body_; }
    Ms confirmed() const { return eventAck_; }
private:
    char body_[bodyBytes]{};
    char id_[33]{}, result_[33]{};
    bool connected_=false, supported_=false, sentNotice_=false, pending_=false;
    Ms attempt_=0, eventAck_=0;
};
}
