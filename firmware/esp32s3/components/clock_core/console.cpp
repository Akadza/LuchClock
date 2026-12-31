#include "luch/console.hpp"
#include <cstring>

namespace luch {
namespace {
struct Spec { const char* keyword; Op op; std::uint32_t max; };
constexpr Spec commands[] = {
    {"status",Op::Status,0}, {"settings",Op::Settings,0}, {"event",Op::Event,cfg::journalSize-1},
    {"off",Op::Off,0}, {"manual",Op::Manual,0}, {"auto",Op::Auto,0},
    {"forward",Op::Forward,0}, {"run_for",Op::Timed,UINT32_MAX}, {"stop",Op::Stop,0}, {"reset",Op::Reset,0},
    {"hour",Op::Hour,11}, {"set",Op::Set,UINT32_MAX}, {"save",Op::Save,0},
    {"calibrate",Op::Calibrate,0}, {"time",Op::SimTime,43199}, {"jam",Op::SimJam,1},
    {"magnet",Op::SimMagnet,255}, {"link",Op::SimLink,1}
};
bool take(const char*& p, const char* key) {
    const auto len=std::strlen(key);
    if (std::strncmp(p,key,len)!=0 || (p[len] && p[len]!=' ')) return false;
    p+=len;
    while (*p==' ') ++p;
    return true;
}
bool number(const char* p, std::uint32_t max, std::uint32_t& result) {
    if (!*p) return false;
    std::uint64_t v=0;
    while (*p) {
        if (*p<'0' || *p>'9') return false;
        v=v*10+(*p++-'0');
        if (v>max) return false;
    }
    result=v;
    return true;
}
}
bool parse(const char* line, Command& out) {
    if (!line || std::strlen(line)>=lineBytes) return false;
    for (const auto& spec:commands) {
        const char* p=line;
        if (!take(p,spec.keyword)) continue;
        Command result{spec.op};
        if (spec.op==Op::Set) {
            for (const auto& f:fields) {
                if (take(p,f.name)) {
                    if (!number(p,f.max,result.value) || result.value<f.min) return false;
                    out=result;
                    return true;
                }
                ++result.field;
            }
            return false;
        }
        if (spec.max ? !number(p,spec.max,result.value) : *p!='\0') return false;
        out=result;
        return true;
    }
    return false;
}
bool execute(Controller& c, Command cmd, Record& out) {
    switch (cmd.op) {
        case Op::Status: case Op::Settings: return true;
        case Op::Event: return c.journal().recent(cmd.value)!=nullptr;
        case Op::Off: return c.setMode(Mode::Off);
        case Op::Manual: return c.setMode(Mode::Manual);
        case Op::Auto: return c.setMode(Mode::Auto);
        case Op::Forward: return c.forward();
        case Op::Timed: return cmd.value && c.forward(cmd.value);
        case Op::Stop: return c.stop();
        case Op::Reset: return c.resetFault();
        case Op::Hour: return c.hour(cmd.value);
        case Op::Set: {
            if (cmd.field>=std::size(fields)) return false;
            auto next=c.settings();
            next.*fields[cmd.field].member=cmd.value;
            return c.apply(next);
        }
        case Op::Save: case Op::Calibrate: return c.prepareSave(out,cmd.op==Op::Calibrate);
        case Op::Commit:
            if (!c.saving()) return false;
            c.finishSave(cmd.value==1);
            return cmd.value==1;
        default: return false;
    }
}
const char* name(Mode m) {
    constexpr const char* names[]={"off","manual","auto"};
    return names[unsigned(m)];
}
const char* name(Fault f) {
    constexpr const char* names[]={"none","encoder_lost","control_deadline","no_motion","auto_limit","ambiguous","excess"};
    return names[unsigned(f)];
}
const char* name(Event e) {
    constexpr const char* names[]={"boot","off","manual","auto","forward","stop","manual_limit",
        "fault","reset","hour","lost_hour","sensor_lost","applied","saved","calibrated","save_failed",
        "time_sync","time_lost","time_jump","pause_end"};
    static_assert(std::size(names)==unsigned(Event::PauseEnd)+1);
    return names[unsigned(e)];
}
}
