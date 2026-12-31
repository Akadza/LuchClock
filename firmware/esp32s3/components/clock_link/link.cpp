#include "luch/link.hpp"
#include "cJSON.h"
#include <cstdio>
#include <cstring>
#include <inttypes.h>

namespace luch::v1 {
bool hex(const char* s, std::size_t len) {
    return s && std::strlen(s)==len && std::strspn(s,"0123456789abcdef")==len;
}
Notice notice(Entry e) {
    switch (e.kind) {
        case Event::Faulted: return {name(static_cast<Fault>(e.value)),"critical",e.value};
        case Event::LostSensor: case Event::SaveFailed: return {name(e.kind),"error",e.value};
        case Event::LostHour: return {name(e.kind),e.value?"critical":"warning",e.value};
        case Event::ClockJump: case Event::Limit:
        case Event::TimeLost: return {name(e.kind),"warning",e.value};
        default: return {name(e.kind),"info",e.value};
    }
}
namespace {
const char* json(bool value) { return value?"true":"false"; }
const char* magnet(const Sample& s) {
    if (!s.i2cOk) return "unknown";
    if (!(s.status&0x20)) return "missing";
    if (s.status&0x10) return "weak";
    return (s.status&0x08)?"strong":"ok";
}
template<std::size_t N, class... Args>
bool write(char (&out)[N], const char* format, Args... args) {
    const int n=std::snprintf(out,N,format,args...);
    return n>0 && std::size_t(n)<N;
}
const cJSON* field(const cJSON* node, const char* key) { return cJSON_GetObjectItemCaseSensitive(node,key); }
const char* string(const cJSON* node, const char* key) { return cJSON_GetStringValue(field(node,key)); }
bool number(const cJSON* node, const char* key, Ms expected) {
    const auto* f=field(node,key);
    return cJSON_IsNumber(f) && cJSON_GetNumberValue(f)==double(expected);
}
}
bool Session::hello(const char* boot, const char* version) {
    if (established() || !hex(boot,32) || !version || !*version || std::strlen(version)>64 ||
        std::strspn(version,"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._-+")
            !=std::strlen(version)) return false;
    return write(body_,R"({"protocol_version":1,"boot_id":"%s","firmware_version":"%s"})",boot,version);
}
bool Session::exchange(const Snapshot& s, const Notice* next) {
    if (!established()) return false;
    char raw[12]="null", position[96]{}, target[64]{}, fault[128]{}, events[220]{}, result[128]{};
    if (s.sensorOK && !write(raw,"%u",unsigned(s.sample.raw))) return false;
    if (s.fresh && !write(target,R"(,"target_seconds":%u)",s.target)) return false;
    if (s.sensorOK && s.known) {
        const int error=(int(s.position)+64800-int(s.target))%43200-21600;
        if (s.fresh && error!=-21600) {
            if (!write(position,R"(,"position_seconds":%u,"error_seconds":%d)",s.position,error)) return false;
        } else if (!write(position,R"(,"position_seconds":%u)",s.position)) return false;
    }
    if (s.fault!=Fault::None && !write(fault,R"({"code":"%s","level":"critical","message":"%s"})",
                                        name(s.fault),name(s.fault))) return false;
    if (next && !write(events,R"(,"events":[{"sequence":%)" PRIu64 R"(,"code":"clock.%s","level":"%s","message":"%s %u"}])",
                       eventAck_+1,next->code,next->level,next->code,unsigned(next->value))) return false;
    if (result_[0] && !write(result,R"(,"result":{"command_id":"%s","status":"%s"})",result_,
                             supported_?"ok":"unsupported")) return false;
    sentNotice_=next!=nullptr;
    const auto* motion=s.fault==Fault::Stall?"stalled":s.running?"moving":"idle";
    pending_=write(body_,
        R"({"protocol_version":1,"session_id":"%s","sequence":%)" PRIu64 R"(,"uptime_ms":%)" PRIu64
        R"(,"telemetry":{"raw_angle":%s,"sensor_ok":%s,"motor_active":%s,"diagnostics":{"mode":"%s",)"
        R"("i2c_ok":%s,"magnet":"%s","motion":"%s","time_sync":"%s"%s%s,"active_faults":[%s]}}%s%s})",
        id_,++attempt_,s.uptime,raw,json(s.sensorOK),json(s.running),name(s.mode),
        json(s.sample.i2cOk),magnet(s.sample),motion,s.fresh?"synced":"unsynced",position,target,fault,events,result);
    return pending_;
}
bool Session::accept(const char* reply) {
    if (!reply || std::strlen(reply)>=replyBytes) return false;
    // The v1 Go response contains only short, unescaped ASCII tokens.
    int depth=0;
    for (auto p=reply;*p;++p) {
        if (*p=='\\') return false;
        if ((*p=='[' || *p=='{') && ++depth>4) return false;
        if ((*p==']' || *p=='}') && --depth<0) return false;
    }
    if (depth) return false;
    auto* parsed=cJSON_ParseWithOpts(reply,nullptr,true);
    if (!parsed) return false;
    struct Dispose { cJSON* value; ~Dispose() { cJSON_Delete(value); } } dispose{parsed};
    if (!cJSON_IsObject(parsed) || !number(parsed,"protocol_version",1)) return false;
    if (!established()) {
        const auto* id=string(parsed,"session_id");
        if (!hex(id,32)) return false;
        result_[0]=0;
        std::memcpy(id_,id,33);
        connected_=true;
        pending_=false;
        return true;
    }
    if (!pending_ || !number(parsed,"ack_sequence",attempt_) ||
        !number(parsed,"event_ack",eventAck_+unsigned(sentNotice_))) return false;
    const auto* result=string(parsed,"result_ack");
    if (result_[0] && (!result || std::strcmp(result_,result)!=0)) return false;
    const auto* commands=field(parsed,"commands");
    if (!cJSON_IsArray(commands) || cJSON_GetArraySize(commands)>1) return false;
    const auto* cmd=cJSON_GetArrayItem(commands,0);
    if (cmd) {
        const auto* id=string(cmd,"id");
        const auto* kind=string(cmd,"kind");
        if (!hex(id,32) || !kind) return false;
        std::memcpy(result_,id,33);
        supported_=std::strcmp(kind,"ping")==0;
    } else result_[0]=0;
    eventAck_+=unsigned(sentNotice_);
    pending_=false;
    return true;
}
}
