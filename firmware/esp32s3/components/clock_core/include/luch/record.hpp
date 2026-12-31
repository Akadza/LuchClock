#pragma once
#include "controller.hpp"

namespace luch {
// nvs_set_blob protects the complete value with NVS CRC. Never serialize
// compiler padding or a pointer-to-member. Change version when changing order.
using Words = std::array<std::uint32_t, 4 + std::size(fields)>;
constexpr std::uint32_t recordMagic = 0x4c554348;
constexpr std::uint32_t recordVersion = 3;
static_assert(std::size(fields)==16);
inline Words encode(const Record& r) {
    Words w{recordMagic, recordVersion, r.offset, r.calibrated ? 1u : 0u};
    unsigned i=4;
    for (const auto& field:fields) w[i++]=r.settings.*field.member;
    return w;
}
constexpr std::size_t recordV2Bytes=19*sizeof(std::uint32_t);
constexpr std::size_t oldRecordBytes=17*sizeof(std::uint32_t);
inline bool decode(const Words& w, Record& out, std::size_t bytes=sizeof(Words)) {
    const bool old=(w[1]==1 && bytes==oldRecordBytes) || (w[1]==2 && bytes==recordV2Bytes && w[17]<=1);
    if (!old && (w[1]!=recordVersion || bytes!=sizeof(Words))) return false;
    if (w[0]!=recordMagic || w[2]>=cfg::counts || w[3]>1) return false;
    Record next;
    next.offset=w[2];
    next.calibrated=w[3]!=0;
    unsigned i=4;
    for (const auto& field:fields) {
        if (i==bytes/sizeof(w[0])) break;
        next.settings.*field.member=w[i++];
    }
    if (!next.sane()) return false;
    out=next;
    return true;
}
}
