
#include <Arduino.h>
#include <ESP8266WiFi.h>

#include "../../config.h"
#include "wifi_manager.h"
#include "../system_settings.h"

static constexpr uint32_t wifiPollMs = 250;
static uint32_t lastPoll = 0;
static unsigned long lastReconnectAttempt = 0;
static unsigned long lastDiagnostic = 0;
static bool wasConnected = false;

#if PROFILING_ENABLED
// SDK callbacks can run during network yields. Record only fixed-size data;
// print later from wifiLoop. Keep the subscription handles alive.
static WiFiEventHandler traceConnected, traceDisconnected, traceGotIP, traceDhcpTimeout;
struct WifiTraceEvent {
  uint32_t count=0, at=0;
  unsigned detail=0;
  void note(unsigned value=0) { at=millis(); detail=value; ++count; }
};
static WifiTraceEvent connectedEvent, disconnectedEvent, ipEvent, dhcpEvent;
static uint32_t seenConnected=0, seenDisconnected=0, seenIP=0, seenDhcp=0;
static uint32_t lastHeartbeat=0;
static void printTraceEvent(const char* name, const WifiTraceEvent& event, uint32_t& seen) {
  // No yield between the snapshot and updating seen. Serial may yield afterwards.
  const WifiTraceEvent snapshot=event;
  if(snapshot.count==seen)return;
  const uint32_t delta=snapshot.count-seen;
  seen=snapshot.count;
  Serial.printf("[NET] event=%s at_ms=%lu count=%lu new=%lu detail=%u\n",
    name,(unsigned long)snapshot.at,(unsigned long)snapshot.count,
    (unsigned long)delta,snapshot.detail);
}
static void wifiTraceSetup() {
  traceConnected=WiFi.onStationModeConnected([](const WiFiEventStationModeConnected& e){
    connectedEvent.note(e.channel);
  });
  traceDisconnected=WiFi.onStationModeDisconnected([](const WiFiEventStationModeDisconnected& e){
    disconnectedEvent.note(static_cast<unsigned>(e.reason));
  });
  traceGotIP=WiFi.onStationModeGotIP([](const WiFiEventStationModeGotIP&){ipEvent.note();});
  traceDhcpTimeout=WiFi.onStationModeDHCPTimeout([](){dhcpEvent.note();});
  lastHeartbeat=millis();
}
static void wifiTracePoll(uint32_t now, wl_status_t status) {
  printTraceEvent("associated",connectedEvent,seenConnected);
  printTraceEvent("disconnected",disconnectedEvent,seenDisconnected);
  printTraceEvent("got_ip",ipEvent,seenIP);
  printTraceEvent("dhcp_timeout",dhcpEvent,seenDhcp);
  if(uint32_t(now-lastHeartbeat)>=5000){
    lastHeartbeat=now;
    const long rssi=status==WL_CONNECTED?WiFi.RSSI():0;
    Serial.printf("[NET] heartbeat at_ms=%lu wifi=%d rssi_dbm=%ld heap=%lu\n",
      (unsigned long)now,(int)status,rssi,(unsigned long)ESP.getFreeHeap());
  }
}
#endif

const char* wifiStatusText(wl_status_t status) {
  switch (status) {
    case WL_CONNECTED:
      return "CONNECTED";
    case WL_NO_SSID_AVAIL:
      return "SSID NOT FOUND";
    case WL_CONNECT_FAILED:
      return "CONNECT FAILED (password/auth?)";
    case WL_CONNECTION_LOST:
      return "CONNECTION LOST";
    case WL_DISCONNECTED:
      return "DISCONNECTED";
    case WL_IDLE_STATUS:
      return "IDLE";
    default:
      return "UNKNOWN";
  }
}

void printWifiDiagnostics() {
  wl_status_t status = WiFi.status();

  Serial.println();
  Serial.println("===== WIFI DIAGNOSTICS =====");

  Serial.print("SSID: ");
  Serial.println(WIFI_SSID);

  Serial.print("Status: ");
  Serial.print(wifiStatusText(status));
  Serial.print(" (");
  Serial.print((int)status);
  Serial.println(")");

  Serial.print("WiFi mode: ");
  Serial.println((int)WiFi.getMode());

  Serial.print("MAC: ");
  Serial.println(WiFi.macAddress());

  Serial.print("IP: ");
  Serial.println(WiFi.localIP());

  if (status == WL_CONNECTED) {
    Serial.print("RSSI: ");
    Serial.print(WiFi.RSSI());
    Serial.println(" dBm");

    Serial.print("Gateway: ");
    Serial.println(WiFi.gatewayIP());
  }

  Serial.print("Free heap: ");
  Serial.print(ESP.getFreeHeap());
  Serial.println(" bytes");

  Serial.println("============================");
}

void wifiSetup() {
  WiFi.persistent(false);
  WiFi.mode(WIFI_STA);
  WiFi.hostname(DEVICE_HOSTNAME);
  WiFi.setAutoReconnect(true);

#if PROFILING_ENABLED
  wifiTraceSetup();
#endif
  Serial.println("[WiFi] Connecting...");
  WiFi.begin(WIFI_SSID, WIFI_PASSWORD);
#if PROFILING_ENABLED
  Serial.printf("[NET] sleep_mode=%d listen_interval=%u\n",
    (int)WiFi.getSleepMode(),(unsigned)WiFi.getListenInterval());
#endif

  lastReconnectAttempt = millis();
  lastDiagnostic = millis();
  lastPoll = uint32_t(millis()) - wifiPollMs;
  wasConnected = false;

  printWifiDiagnostics();
}

void wifiLoop() {
  const uint32_t now = millis();
  if (uint32_t(now-lastPoll) < wifiPollMs) return;
  lastPoll = now;
  const wl_status_t status=WiFi.status();
  bool connected = (status == WL_CONNECTED);
#if PROFILING_ENABLED
  wifiTracePoll(now,status);
#endif

  if (connected != wasConnected) {
    wasConnected = connected;

    if (connected) {
      Serial.println("[WiFi] Connected!");
      Serial.print("[WiFi] IP: ");
      Serial.println(WiFi.localIP());
      printWifiDiagnostics();
    } else {
      Serial.println("[WiFi] Disconnected!");
      printWifiDiagnostics();
    }
  }

  if (!connected &&
      uint32_t(millis() - lastReconnectAttempt) >= settingsCurrent().wifiReconnectMs) {

    lastReconnectAttempt = millis();

    Serial.println("[WiFi] Reconnecting...");
    WiFi.reconnect();
  }

  // Подробная диагностика каждые 15 секунд,
  // только пока соединение отсутствует.
  if (!connected &&
      uint32_t(millis() - lastDiagnostic) >= DEFAULT_WIFI_DIAGNOSTIC_MS) {

    lastDiagnostic = millis();
    printWifiDiagnostics();
  }
}
