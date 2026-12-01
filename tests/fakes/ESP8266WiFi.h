#pragma once

#include <Arduino.h>
enum wl_status_t { WL_IDLE_STATUS, WL_NO_SSID_AVAIL, WL_CONNECTED, WL_CONNECT_FAILED, WL_CONNECTION_LOST, WL_DISCONNECTED };
constexpr int WIFI_STA=1;
struct FakeWiFi {
 wl_status_t state=WL_DISCONNECTED;
 unsigned reads=0,reconnects=0;
 wl_status_t status(){++reads;return state;}
 void persistent(bool){}
 void mode(int){}
 void hostname(const char*){}
 void setAutoReconnect(bool){}
 void begin(const char*,const char*){}
 int getMode(){return WIFI_STA;}
 const char* macAddress(){return "00:00:00:00:00:00";}
 const char* localIP(){return "192.0.2.1";}
 const char* gatewayIP(){return "192.0.2.254";}
 int RSSI(){return -50;}
 void reconnect(){++reconnects;}
};
struct FakeESP { unsigned getFreeHeap(){return 40000;} };
extern FakeWiFi WiFi;
extern FakeESP ESP;
