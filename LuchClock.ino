#include <Arduino.h>

#include "config.h"
#include "src/system_settings.h"
#include "src/network/wifi_manager.h"
#include "src/network/time_manager.h"
#include "src/web/web_server.h"
#include "src/application/controller.h"
#include "src/application/event_logger.h"
#include "src/motor/motor_controller.h"
#include "src/encoder/encoder_reader.h"
#include "src/encoder/encoder_calibration.h"
#include "src/diagnostics/profiler.h"

void setup() {
  motorSetup(); // Safe output before serial and delays.
  Serial.begin(115200);
  delay(100);

  Serial.println();
  Serial.println("==================");
  Serial.println("LuchClock v" FIRMWARE_VERSION);
  Serial.println("==================");
  profiling::printBootDiagnostics();

  settingsSetup(); // Загрузка параметров из EEPROM.
  calibrationSetup(); // Загрузка сохранённого смещения энкодера.
  encoderSetup();
  wifiSetup();
  timeSetup();
  controllerSetup();
  webSetup();

  Serial.print("[SYSTEM] Device: ");Serial.println(DEVICE_NAME);
  Serial.println("[SYSTEM] Startup complete");
}

void loop() {
  PROF_SCOPE(loop);
  const uint32_t wifiStarted=millis();
  { PROF_SCOPE(wifi); wifiLoop(); }
  const uint32_t wifiElapsed=uint32_t(millis()-wifiStarted);
  if(wifiElapsed>=250)Serial.printf("[TIMING] WiFi loop=%lu ms\n",(unsigned long)wifiElapsed);

  const uint32_t timeStarted=millis();
  TimeEvent event;
  { PROF_SCOPE(ntp); event = timeLoop(); }
  const uint32_t timeElapsed=uint32_t(millis()-timeStarted);
  if(timeElapsed>=250)Serial.printf("[TIMING] NTP loop=%lu ms\n",(unsigned long)timeElapsed);

  if (event != TIME_EVENT_NONE) {
    PROF_SCOPE(time_event);
    switch (event) {
    case TIME_EVENT_FIRST_SYNC:
      eventAdd("Получено точное время NTP",EventCode::NTP_SYNC);
      break;

    case TIME_EVENT_STALE:
      eventAdd("NTP давно не синхронизировался",EventCode::NTP_STALE,EventLevel::Warning);
      break;

    case TIME_EVENT_RESTORED:
      eventAdd("Синхронизация NTP восстановлена",EventCode::NTP_RESTORED);
      break;

    case TIME_EVENT_THRESHOLD_CHANGED:
      eventAdd("Время соответствует новому порогу NTP");
      break;

    default:
      break;
    }
  }

  { PROF_SCOPE(encoder); encoderLoop(motorState()==MOTOR_STOPPED); }
  { PROF_SCOPE(motor); PROF_GAP(motor_gap); motorLoop(); }
  { PROF_SCOPE(controller); controllerLoop(); }
  webLoop();
  PROF_HEAP();

  { PROF_SCOPE(system_yield); yield(); }
}