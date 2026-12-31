#pragma once
#include "ota_policy.hpp"
#include "cJSON.h"
#include <cstdio>

namespace bench::ota {
template<std::size_t N,class... Args>
bool format(char (&out)[N],const char* fmt,Args... args) {
    const int n=std::snprintf(out,N,fmt,args...);
    return n>0 && std::size_t(n)<N;
}
inline const char* boolean(bool b) { return b?"true":"false"; }
inline const cJSON* field(const cJSON* node,const char* k) {
    return cJSON_GetObjectItemCaseSensitive(node,k);
}
inline const char* str(const cJSON* node,const char* k) { return cJSON_GetStringValue(field(node,k)); }
inline bool number(const cJSON* node,const char* k,std::uint32_t& v) {
    const double n=cJSON_GetNumberValue(field(node,k));
    if (!(n>=0 && n<=UINT32_MAX && std::uint32_t(n)==n)) return false;
    v=std::uint32_t(n);
    return true;
}
inline bool v1reply(const cJSON* node) {
    std::uint32_t n=0;
    return number(node,"protocol_version",n) && n==1;
}
inline bool acknowledged(const Job& j,const cJSON* node,bool receipt) {
    std::uint32_t n=0;
    if (!v1reply(node) || !number(node,"ack_sequence",n)) return false;
    const auto* id=str(node,"job_id");
    const auto* status=str(node,"state");
    return receipt ? j.receipt(id,status,n) :
        same(id,j.image.id) && same(status,state(j.phase)) && n==j.sequence;
}
inline bool offer(const cJSON* node,const char* device,Image& i) {
    const auto* r=field(node,"release");
    std::uint32_t seq=0;
    char path[128]{};
    return same(str(node,"state"),"offered") && number(node,"ack_sequence",seq) && !seq &&
        copy(i.id,str(node,"job_id")) && digest(i.id) &&
        format(path,"/api/v1/controllers/%s/ota/jobs/%s/image",device,i.id) &&
        same(path,str(node,"download_path")) && same(targetProfile,str(r,"profile")) &&
        copy(i.sha,str(r,"sha256")) && copy(i.elf,str(r,"elf_sha256")) &&
        copy(i.key,str(r,"signing_key_sha256")) && copy(i.firmware,str(r,"firmware_version")) &&
        copy(i.idf,str(r,"idf_version")) && number(r,"size_bytes",i.size) &&
        number(r,"secure_version",i.security) && i.valid();
}
}
