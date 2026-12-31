#pragma once
#include "sdkconfig.h"
#include "luch/controller.hpp"
#include "esp_timer.h"
#include "freertos/FreeRTOS.h"
#include "freertos/queue.h"
#include "freertos/task.h"

namespace bench {
using namespace luch;
inline Ms millis() { return Ms(esp_timer_get_time())/1000; }
#if CONFIG_LUCH_VIRTUAL
inline constexpr bool simulate=true, legacy=false, output=true;
inline constexpr int sda=-1, scl=-1, runPin=-1;
inline constexpr char profile[]="virtual";
#else
inline constexpr bool simulate=false;
inline constexpr int sda=CONFIG_LUCH_SDA, scl=CONFIG_LUCH_SCL, runPin=CONFIG_LUCH_RUN_PIN;
inline constexpr bool output=runPin>=0;
#if CONFIG_LUCH_ACE
inline constexpr bool legacy=true;
inline constexpr char profile[]="ace128";
#else
inline constexpr bool legacy=false;
inline constexpr char profile[]="as5600";
#endif
// No strapping pins, flash/PSRAM, native USB, UART console or DevKit RGB LED.
constexpr bool usable(int pin) {
    return (pin>=1 && pin<=18 && pin!=3) || pin==21 || (pin>=39 && pin<=42) || pin==47;
}
static_assert(usable(sda) && usable(scl) && sda!=scl, "Choose explicit bench pins in menuconfig");
static_assert(runPin==-1 || (usable(runPin) && runPin!=sda && runPin!=scl), "Invalid bench output");
#endif
inline constexpr char partition[]="luchcfg";
inline constexpr unsigned controlStack=5120, sensorStack=4096, networkStack=6144, senderStack=9216;
inline constexpr unsigned controlPriority=12, sensorPriority=9, networkPriority=4;
inline constexpr unsigned consolePollMs=20, networkPollMs=250;
extern QueueHandle_t samples, sensorSettings, netSettings, times;
void setupOutput();
void drive(bool on);
void sensorTask(void*);
void networkTask(void*);
bool loadRecord(Record& boot);
bool saveRecord(const Record& next);
}
