#pragma once
#include "platform.hpp"
#include <atomic>
#include "luch/settings_rpc.hpp"
namespace bench {
inline constexpr char enrollment[]="luchkeys";
inline std::atomic_bool connected{false};
#if CONFIG_LUCH_AS5600
settings::Reply requestSettings(const settings::Request& r);
void initLink();
void publishTelemetry(const Controller& c);
void sender(void*);
#else
inline void initLink() {}
inline void publishTelemetry(const Controller&) {}
#endif
}
