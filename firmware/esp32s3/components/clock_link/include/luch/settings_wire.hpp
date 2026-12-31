#pragma once
#include "link.hpp"
#include "luch/settings_rpc.hpp"

namespace luch::v1 {
// Only the authenticated sender owns this cache. One outstanding job per session.
class SettingsWire {
public:
    using Execute=settings::Reply (*)(const settings::Request&);
    const char* process(const char* session,const char* json,Ms pollStart,Execute run);
    bool acknowledged(const char* json) const;
private:
    char session_[33]{}, id_[33]{}, result_[bodyBytes]{};
};
}
