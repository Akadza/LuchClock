#include "luch/settings_wire.hpp"
#include "cJSON.h"
#include <cstdio>
#include <cstring>

namespace luch::v1 {
namespace {
constexpr unsigned maxTTL=8000;
struct Document {
    cJSON* root=nullptr;
    explicit Document(const char* json) {
        if (!json || std::strlen(json)>=replyBytes) return;
        // A job has only unescaped ASCII keys/tokens and canonical unsigned
        // integers. Validate their spelling before cJSON rounds to double.
        int depth=0;
        bool quoted=false;
        for (auto p=json;*p;++p) {
            if (*p=='\\' || static_cast<unsigned char>(*p)>126) return;
            if (*p=='"') { quoted=!quoted; continue; }
            if (quoted) {
                if (*p<' ') return;
                continue;
            }
            if (*p>='0' && *p<='9') {
                const auto digits=std::strspn(p,"0123456789");
                if (digits>10 || (*p=='0' && digits>1)) return;
                p+=digits-1;
                continue;
            }
            if (!std::strchr(" \t\r\n{},:",*p) || (*p=='{' && ++depth>2) ||
                (*p=='}' && --depth<0)) return;
        }
        if (!quoted && !depth) root=cJSON_ParseWithOpts(json,nullptr,true);
    }
    ~Document() { cJSON_Delete(root); }
};
const cJSON* get(const cJSON* root,const char* key) { return cJSON_GetObjectItemCaseSensitive(root,key); }
bool object(const cJSON* f, int n) { return cJSON_IsObject(f) && cJSON_GetArraySize(f)==n; }
bool number(const cJSON* root,const char* key,std::uint32_t& v) {
    const auto n=cJSON_GetNumberValue(get(root,key));
    if (!(n>=0 && n<=UINT32_MAX && std::uint32_t(n)==n)) return false;
    v=std::uint32_t(n);
    return true;
}
bool decodeJob(const cJSON* job,Ms start,settings::Request& r) {
    const auto* op=cJSON_GetStringValue(get(job,"op"));
    const auto* values=get(job,"values");
    std::uint32_t ttl;
    if (!object(job,5) || !op || !number(job,"revision",r.revision) ||
        !number(job,"ttl_ms",ttl) || !ttl || ttl>maxTTL || start>UINT64_MAX-ttl) return false;
    r.deadline=start+ttl;
    if (!std::strcmp(op,"read")) return !r.revision && object(values,0);
    if (!std::strcmp(op,"apply")) r.action=settings::Action::Apply;
    else if (!std::strcmp(op,"save")) r.action=settings::Action::Save;
    else return false;
    if (!object(values,std::size(fields))) return false;
    for (const auto& f:fields)
        if (!number(values,f.name,r.values.*f.member)) return false;
    return valid(r.values);
}
template<class... Args>
bool append(char (&out)[bodyBytes],std::size_t& len,const char* fmt,Args... args) {
    const int n=std::snprintf(out+len,sizeof(out)-len,fmt,args...);
    if (n<0 || std::size_t(n)>=sizeof(out)-len) return false;
    len+=n;
    return true;
}
bool encodeResult(char (&out)[bodyBytes],const char* session,const char* id,const settings::Reply& reply) {
    constexpr const char* states[]={"ok","blocked","stale","invalid","failed"};
    std::size_t n=0;
    if (!append(out,n,R"({"session_id":"%s","id":"%s","status":"%s")",
                session,id,states[unsigned(reply.status)])) return false;
    if (reply.status!=settings::Status::Ok) return append(out,n,"%s","}");
    if (!append(out,n,R"(,"revision":%u,"saved":%s,"editable":%s,"fields":{)",
                unsigned(reply.revision),reply.saved?"true":"false",reply.editable?"true":"false")) return false;
    for (const auto& f:fields)
        if (!append(out,n,R"(%s"%s":[%u,%u,%u])",&f==fields?"":",",f.name,
            unsigned(reply.values.*f.member),unsigned(f.min),unsigned(f.max))) return false;
    return append(out,n,"%s","}}");
}
}
const char* SettingsWire::process(const char* session,const char* json,Ms pollStart,Execute run) {
    Document doc(json);
    const auto* id=cJSON_GetStringValue(get(doc.root,"id"));
    if (!hex(session,32) || !hex(id,32) || !run) return nullptr;
    if (!std::strcmp(session,session_) && !std::strcmp(id,id_)) return result_;
    settings::Request r;
    settings::Reply out;
    if (decodeJob(doc.root,pollStart,r)) out=run(r);
    else out.status=settings::Status::Invalid;
    if (out.write || !encodeResult(result_,session,id,out)) {
        out.status=settings::Status::Failed;
        if (!encodeResult(result_,session,id,out)) return nullptr;
    }
    std::memcpy(session_,session,33);
    std::memcpy(id_,id,33);
    return result_;
}
bool SettingsWire::acknowledged(const char* json) const {
    Document doc(json);
    const auto* ack=cJSON_GetStringValue(get(doc.root,"ack"));
    return object(doc.root,1) && ack && id_[0] && std::strcmp(id_,ack)==0;
}
}
