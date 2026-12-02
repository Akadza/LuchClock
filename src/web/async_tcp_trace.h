#pragma once
#include "../../config.h"

#if HTTP_ASYNC_PROBE
#include <cstdint>
namespace async_trace {
enum class Kind : uint8_t {
  Rst=1, Abort=2, InvalidRequest=3, SlotRejected=4,
  Deadline=5, ResponseAllocation=6, DynamicAdmission=7, FlashAdmission=8, SlotSnapshot=9
};
#if HTTP_ASYNC_TRACE
void reject(Kind kind, uint16_t port);
void slotSnapshot(uint16_t port, uint8_t index, const char* path, bool pending, uint32_t age);
void drain();
#else
inline void drain() {}
#endif
}
#endif
