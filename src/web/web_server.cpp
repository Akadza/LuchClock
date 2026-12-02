#include <Arduino.h>
#include <ESP8266WiFi.h>
#include <time.h>

#include "../../config.h"
#include "web_server.h"
#include "../diagnostics/profiler.h"
#include "../application/controller.h"
#include "../application/event_logger.h"
#include "web_ui.h"
#include "../system_settings.h"

#if HTTP_TRANSPORT_PROBE
#include "raw_http_probe.h"
static RawHttpProbeServer server(WEB_PORT);
#elif HTTP_ASYNC_PROBE
#include "async_http_probe.h"
static AsyncHttpProbeServer server(WEB_PORT);
#else
#include <ESP8266WebServer.h>
static ESP8266WebServer server(WEB_PORT);
#endif

#if PROFILING_ENABLED && !HTTP_READONLY_PROBE
// Observe the existing send, without changing its timeout, content or TCP options.
// availableForWrite is local TCP send-buffer capacity, not an ACK counter.
class SlowSendTrace {
  WiFiClient& client_;
  const char* route_;
  unsigned bytes_;
  IPAddress peer_;
  unsigned port_;
  int stateBefore_, spaceBefore_;
  uint32_t started_;
public:
  SlowSendTrace(const char* route, unsigned bytes)
    :client_(server.client()),route_(route),bytes_(bytes),
     peer_(client_.remoteIP()),port_(client_.remotePort()),
     stateBefore_(client_.status()),spaceBefore_(client_.availableForWrite()),
     started_(millis()){}
  ~SlowSendTrace(){
    const uint32_t elapsed=uint32_t(millis()-started_);
    if(elapsed<250)return;
    const int stateAfter=client_.status();
    const int spaceAfter=client_.availableForWrite();
    const wl_status_t wifi=WiFi.status();
    const long rssi=wifi==WL_CONNECTED?WiFi.RSSI():0;
    Serial.printf("[NET] slow_send start_ms=%lu elapsed_ms=%lu route=%s body_bytes=%u peer=%u.%u.%u.%u:%u tcp=%d->%d sndbuf=%d->%d wifi=%d rssi_dbm=%ld\n",
      (unsigned long)started_,(unsigned long)elapsed,route_,bytes_,
      (unsigned)peer_[0],(unsigned)peer_[1],(unsigned)peer_[2],(unsigned)peer_[3],port_,
      stateBefore_,stateAfter,spaceBefore_,spaceAfter,(int)wifi,rssi);
  }
  SlowSendTrace(const SlowSendTrace&)=delete;
  SlowSendTrace& operator=(const SlowSendTrace&)=delete;
};
#endif

String jsonEscape(const String& source) {
  String result;
  result.reserve(source.length() + 8);

  for (unsigned int i = 0; i < source.length(); i++) {
    char c = source[i];

    if (c == '"' || c == '\\') {
      result += '\\';
      result += c;
    } else if (c == '\n') {
      result += F("\\n");
    } else if (c == '\r') {
      result += F("\\r");
    } else if (c == '\t') {
      result += F("\\t");
    } else if ((unsigned char)c >= 0x20) {
      result += c;
    }
  }

  return result;
}

String formatEventTime(time_t timestamp) {
  if (timestamp < 1700000000) {
    return "";
  }

  struct tm localTime;

  if (localtime_r(&timestamp, &localTime) == nullptr) {
    return "";
  }

  char buffer[32];

  strftime(
    buffer,
    sizeof(buffer),
    "%d.%m.%Y %H:%M:%S",
    &localTime
  );

  return String(buffer);
}

void handleRoot() {
  PROF_SCOPE(http_root);
  server.send_P(
    200,
    "text/html; charset=utf-8",
    WEB_UI
  );
}


void handleStatus() {
  PROF_SCOPE(http_status);
  const ControllerState snapshot=[](){
    PROF_SCOPE(http_status_snapshot);
    return controller().snapshot();
  }();
  const ModeState& state=snapshot.mode;
  String json;
  {
  PROF_SCOPE(http_status_json);
  json.reserve(1600);

  json += F("{\"device\":\"");json+=jsonEscape(snapshot.device);json+=F("\",");
  json += F("\"version\":\"" FIRMWARE_VERSION "\",\"api_version\":");

  json += String(API_VERSION);
  json += F(",\"event_revision\":");json += String((unsigned long)eventRevision());
  json += F(",\"wifi\":");
  json += (snapshot.wifi) ? "true" : "false";

  json += F(",\"ip\":\"");
  json += snapshot.ip;

  json += F("\",\"mode\":\"");
  json += state.mode;

  json += F("\",\"simulation\":false");

  json += F(",\"encoder_connected\":");
  json += snapshot.encoderConnected ? "true" : "false";
  json += F(",\"encoder_valid\":");
  json += snapshot.encoderValid ? "true" : "false";
  json += F(",\"encoder_healthy\":");json += snapshot.encoderHealthy?"true":"false";
  json += F(",\"clock_hour_known\":");json += snapshot.clockHourKnown?"true":"false";
  json += F(",\"clock_hour\":");json += String(snapshot.clockHour);
  json += F(",\"clock_position\":");json += String((unsigned long)snapshot.clockPosition);
  json += F(",\"encoder_address\":");
  json += String(snapshot.encoderAddress);
  json += F(",\"encoder_type\":\"");json += snapshot.encoderType;json += F("\"");
  json += F(",\"encoder_resolution\":");json += String(snapshot.encoderResolution);
  json += F(",\"encoder_magnet_state\":\"");json += snapshot.encoderMagnetState;json += F("\"");
  json += F(",\"encoder_raw\":");
  json += String(snapshot.encoderRaw);
  json += F(",\"encoder_position\":");
  json += String(snapshot.encoderPosition);
  json += F(",\"encoder_raw_position\":");json += String(snapshot.encoderRawPosition);
  json += F(",\"calibration_allowed\":");json += state.calibrationAllowed?"true":"false";
  json += F(",\"encoder_minutes\":");
  json += String(snapshot.encoderMinutes);
  json += F(",\"calibration_current\":");json += snapshot.calibrationCurrent?"true":"false";
  json += F(",\"clock_ms\":");json += String((unsigned long)snapshot.localClockMs);
  json += F(",\"calibration_saved\":");json += snapshot.calibrationSaved?"true":"false";
  json += F(",\"calibration_offset\":");json += String(snapshot.calibrationOffset);
  json += F(",\"calibration_signed_offset\":");json += String(snapshot.calibrationSignedOffset);

  json += F(",\"motor_run_ms\":");json += String(snapshot.motorRun);
  json += F(",\"motor_limit_ms\":");json += String(state.motorLimitMs);
  json += F(",\"manual_pause_ms\":");json += String(snapshot.manualPause);
  json += F(",\"auto_fault\":");json += snapshot.fault?"true":"false";
  json += F(",\"fault_reason\":\"");json += snapshot.faultReason;json += F("\"");
  json += F(",\"uptime_seconds\":");
  json += String(snapshot.uptime);

  json += F(",\"ntp_synced\":");
  json += snapshot.ntpSynced ? "true" : "false";

  json += F(",\"ntp_recent\":");
  json += snapshot.ntpRecent ? "true" : "false";

  json += F(",\"time_local\":\"");
  json += snapshot.localTime;

  json += F("\",\"last_ntp_sync\":\"");
  json += snapshot.lastSync;

  json += F("\",\"ntp_age_seconds\":");
  json += String(snapshot.ntpAge);

  json += F(",\"motor_state\":\"");
  json += snapshot.motorState;
  json += F("\",\"motor_wait_ms\":");
  json += String(snapshot.motorWait);
  json += F(",\"mode_transition\":");
  json += state.transition ? "true" : "false";
  json += F(",\"mode_wait_total_ms\":");
  json += String(snapshot.modeWaitTotal);
  json += F(",\"motor_wait_total_ms\":");
  json += String(snapshot.motorWaitTotal);
  json += F(",\"mode_wait_ms\":");
  json += String(state.waitMs);
  json += F(",\"auto_ready\":");
  json += state.autoReady ? "true" : "false";
  json += F(",\"can_forward\":");
  json += state.canForward ? "true" : "false";
  json += F(",\"can_reverse\":");
  json += state.canReverse ? "true" : "false";
  json += F(",\"can_stop\":");
  json += state.canStop ? "true" : "false";
  json += F(",\"can_auto\":");
  json += state.canAuto ? "true" : "false";

  json += F(",\"can_set_clock_hour\":");json += state.canSetClockHour?"true":"false";
  json += F(",\"can_manual\":");json += state.canManual?"true":"false";
  json += F(",\"can_off\":");json += state.canOff?"true":"false";
  json += F(",\"can_reset_fault\":");json += state.canResetFault?"true":"false";
  json += F(",\"show_fault_reset\":");json += state.showFaultReset?"true":"false";
  json += F(",\"settings_allowed\":");json += state.settingsAllowed?"true":"false";
  json += F("}");
  }

#if PROFILING_ENABLED && !HTTP_READONLY_PROBE
  SlowSendTrace trace("/api/status",json.length());
#endif
  PROF_SCOPE(http_status_send);
  server.sendHeader("Cache-Control", "no-store");

  server.send(
    200,
    "application/json; charset=utf-8",
    json
  );
}

#if !HTTP_READONLY_PROBE
static void sendResult(CommandResult r){
 const int status=r.code==ResultCode::Ok?200:r.code==ResultCode::Invalid?400:r.code==ResultCode::Blocked?409:500;
 if(status==200)server.send(200,"application/json","{\"ok\":true}");
 else {String json=F("{\"ok\":false,\"code\":\"");json+=status==400?"INVALID_REQUEST":status==409?"OPERATION_BLOCKED":"INTERNAL_ERROR";json+=F("\",\"message\":\"");json+=jsonEscape(r.message);json+=F("\"}");server.send(status,"application/json; charset=utf-8",json);}
}
void handleMode(){
  PROF_SCOPE(http_command);if(!server.hasArg("value")){sendResult({ResultCode::Invalid,"Missing mode"});return;}sendResult(controller().setMode(server.arg("value")));}
void handleCommand(){
  PROF_SCOPE(http_command);if(!server.hasArg("action")){sendResult({ResultCode::Invalid,"Missing action"});return;}sendResult(controller().command(server.arg("action")));}
#endif
void handleEvents() {
  PROF_SCOPE(http_events);
  String json;
  json.reserve(100 + eventSize() * 150);

  json += F("{\"event_revision\":");json += String((unsigned long)eventRevision());
  json += F(",\"events\":[");

  for (int i = (int)eventSize() - 1; i >= 0; i--) {
    if (i != (int)eventSize() - 1) {
      json += ',';
    }

    String eventTime = formatEventTime(eventAt(i).timestamp);

    if (eventTime.length() == 0) {
      eventTime = "После запуска: +";
      eventTime += String(eventAt(i).uptimeSeconds);
      eventTime += " с";
    }

    json += F("{\"time\":\"");
    json += jsonEscape(eventTime);

    json += F("\",\"message\":\"");
    json += jsonEscape(eventAt(i).message);

    json += F("\",\"code\":\"");json+=eventCodeText(eventAt(i).code);
    json += F("\",\"level\":\"");json+=eventLevelText(eventAt(i).level);
    json += F("\"}");
  }

  json += F("]}");

  server.sendHeader("Cache-Control", "no-store");

  server.send(
    200,
    "application/json; charset=utf-8",
    json
  );
}


#if !HTTP_READONLY_PROBE
static bool readSetting(const char* name,uint32_t& value) {
  if(!server.hasArg(name))return false;
  const String s=server.arg(name);
  if(s.length()==0 || s.length()>10)return false;
  for(unsigned int i=0;i<s.length();++i)if(s[i]<'0'||s[i]>'9')return false;
  const unsigned long v=strtoul(s.c_str(),nullptr,10);
  if(String(v)!=s)return false;
  value=v;return true;
}
#endif
void handleSettingsGet(){
  PROF_SCOPE(http_settings);
  const RuntimeSettings settings=controller().settings();
  String json="{", sep="";
  json+=sep+String(char(34))+"manualLimitSec"+char(34)+":"+String(settings.manualLimitSec);sep=",";
  json+=sep+String(char(34))+"autoLimitSec"+char(34)+":"+String(settings.autoLimitSec);sep=",";
  json+=sep+String(char(34))+"manualPauseSec"+char(34)+":"+String(settings.manualPauseSec);sep=",";
  json+=sep+String(char(34))+"calibrationGuardSec"+char(34)+":"+String(settings.calibrationGuardSec);sep=",";
  json+=sep+String(char(34))+"noMotionWarnSec"+char(34)+":"+String(settings.noMotionWarnSec);sep=",";
  json+=sep+String(char(34))+"autoStepMin"+char(34)+":"+String(settings.autoStepMin);sep=",";
  json+=sep+String(char(34))+"wifiReconnectMs"+char(34)+":"+String(settings.wifiReconnectMs);sep=",";
  json+=sep+String(char(34))+"wifiDiagnosticMs"+char(34)+":"+String(DEFAULT_WIFI_DIAGNOSTIC_MS);sep=",";
  json+=sep+String(char(34))+"ntpStaleSec"+char(34)+":"+String(settings.ntpStaleSec);sep=",";
  json+=sep+String(char(34))+"encoderPollMs"+char(34)+":"+String(settings.encoderPollMs);sep=",";
  json+=sep+String(char(34))+"encoderProbeMs"+char(34)+":"+String(DEFAULT_ENCODER_PROBE_MS);sep=",";
  json+=sep+String(char(34))+"encoderStableSamples"+char(34)+":"+String(settings.encoderStableSamples);sep=",";
  json+=","+String(char(34))+"_saved"+char(34)+":";
  json+=controller().settingsSaved()?"true":"false";
  json+=F(",\"_fields\":[");
  bool first=true;
#define FIELD(key,label,min,max,scale) if(!first)json+=',';first=false;json+=F("[\"" #key "\",\"" label "\",");json+=String((double)(min)/(scale),6);json+=',';json+=String((double)(max)/(scale),6);json+=',';json+=String(scale);json+=']';
  PUBLIC_SETTINGS(FIELD)
#undef FIELD
  json+=F("]}");
  server.sendHeader("Cache-Control","no-store");
  server.send(200,"application/json",json);
}
#if !HTTP_READONLY_PROBE
void handleSettingsPost(){
  PROF_SCOPE(http_settings);
  RuntimeSettings next=controller().settings();
  bool valid=true;
#define READ_FIELD(key,label,min,max,scale) if(!readSetting(#key,next.key))valid=false;
  PUBLIC_SETTINGS(READ_FIELD)
#undef READ_FIELD
  if(!valid){sendResult({ResultCode::Invalid,"Некорректные параметры"});return;}
  const String operation=server.arg("operation");
  if(operation!="apply" && operation!="save"){
    sendResult({ResultCode::Invalid,"Invalid operation"});return;
  }
  sendResult(controller().changeSettings(next,operation=="save"));
}
void handleCalibration(){
  PROF_SCOPE(http_command);sendResult(controller().calibrate());}
void handleFaultReset(){
  PROF_SCOPE(http_command);sendResult(controller().resetFault());}
void handleSetClockHour(){
  PROF_SCOPE(http_command);
  if(!server.hasArg("hour")){sendResult({ResultCode::Invalid,"Missing hour"});return;}
  const String hour=server.arg("hour");
  if(hour.length()==0 || hour.length()>2){sendResult({ResultCode::Invalid,"Invalid hour"});return;}
  for(unsigned int i=0;i<hour.length();++i)if(hour[i]<'0'||hour[i]>'9'){sendResult({ResultCode::Invalid,"Invalid hour"});return;}
  const int n=hour.toInt();
  if(n>11){sendResult({ResultCode::Invalid,"Hour out of range"});return;}
  sendResult(controller().setClockHour(static_cast<uint8_t>(n)));
}
#endif
#if PROFILING_EXPORT_ENABLED
static void handleProfiling(){
  PROF_SCOPE(http_profile);
  const String json=[](){
    PROF_SCOPE(http_profile_json);
    return profiling::snapshotJson();
  }();
#if PROFILING_ENABLED && !HTTP_READONLY_PROBE
  SlowSendTrace trace("/api/profiling",json.length());
#endif
  PROF_SCOPE(http_profile_send);
  server.sendHeader("Cache-Control","no-store");
  server.send(200,"application/json",json);
}
#endif
#if HTTP_READONLY_PROBE
static void dispatchProbe(const char* path) {
  if(strcmp(path,"/")==0)handleRoot();
  else if(strcmp(path,"/api/status")==0)handleStatus();
  else if(strcmp(path,"/api/events")==0)handleEvents();
  else if(strcmp(path,"/api/settings")==0)handleSettingsGet();
  else if(strcmp(path,"/api/profiling")==0)handleProfiling();
  else {PROF_SCOPE(http_other);server.send(404,"text/plain; charset=utf-8","Not found");}
}
#endif
void webSetup() {
#if HTTP_TRANSPORT_PROBE
  if(server.begin(&dispatchProbe))Serial.println("[WEB] raw lwIP read-only probe started");
  else Serial.println("[WEB] raw lwIP probe bind failed");
#elif HTTP_ASYNC_PROBE
  server.begin(&dispatchProbe);
  Serial.println("[WEB] async read-only probe start requested");
#else
#if PROFILING_EXPORT_ENABLED
  server.on("/api/profiling",HTTP_GET,handleProfiling);
#endif
  server.on("/", HTTP_GET, handleRoot);
  server.on("/api/status", HTTP_GET, handleStatus);
  server.on("/api/mode", HTTP_POST, handleMode);
  server.on("/api/command", HTTP_POST, handleCommand);
  server.on("/api/events", HTTP_GET, handleEvents);
  server.on("/api/settings", HTTP_GET, handleSettingsGet);
  server.on("/api/settings", HTTP_POST, handleSettingsPost);
  server.on("/api/reset-fault", HTTP_POST, handleFaultReset);
  server.on("/api/calibration", HTTP_POST, handleCalibration);
  server.on("/api/clock-hour", HTTP_POST, handleSetClockHour);

  server.onNotFound([]() {
    PROF_SCOPE(http_other);
    server.send(
      404,
      "text/plain; charset=utf-8",
      "Not found"
    );
  });

  server.begin();

  Serial.println("[WEB] HTTP server v" FIRMWARE_VERSION " started");
#endif
}

void webLoop(){
  PROF_SCOPE(http);
  const uint32_t started=millis();
  server.handleClient();
  const uint32_t elapsed=uint32_t(millis()-started);
  if(elapsed>=250)Serial.printf("[TIMING] HTTP handleClient=%lu ms start_ms=%lu\n",
    (unsigned long)elapsed,(unsigned long)started);
}
