#pragma once
#include "../../config.h"

#if HTTP_ASYNC_PROBE
#include <cstdint>
#include <cstddef>
namespace async_trace {
enum class Kind : uint8_t {
  Rst=1, Abort=2, InvalidRequest=3, SlotRejected=4,
  Deadline=5, ResponseAllocation=6, DynamicAdmission=7, FlashAdmission=8, SlotSnapshot=9,
  SlotReleased=10, SlotAccepted=11, SlotDispatched=12
};
#if HTTP_ASYNC_TRACE
void reject(Kind kind, uint16_t port);
void slotSnapshot(uint16_t port, uint8_t index, const char* path, bool pending, uint32_t age);
struct SlotObserver {
  static void accepted(size_t index,const char* path,uint32_t now,uint16_t port);
  static void dispatched(size_t index,uint32_t now);
  static void released(size_t index,uint32_t now,uint8_t reason);
};
void drain();
#if HTTP_ASYNC_PHY_DETAIL
void installPhyCapture();
#endif
#else
inline void drain() {}
#endif
}
#endif
