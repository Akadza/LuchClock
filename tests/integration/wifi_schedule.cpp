#include <cassert>
#include <ESP8266WiFi.h>
#include "../../src/network/wifi_manager.h"
#include "../../src/system_settings.h"
FakeSerial Serial;
FakeWiFi WiFi;
FakeESP ESP;
static uint32_t now=0;
static RuntimeSettings settings{};
unsigned long millis(){return now;}
const RuntimeSettings& settingsCurrent(){return settings;}
int main(){
 settings.wifiReconnectMs=1000;
 wifiSetup();wifiLoop();const auto reads=WiFi.reads;
 for(unsigned i=0;i<100;++i){wifiLoop();}
 assert(WiFi.reads==reads);
 now=249;wifiLoop();assert(WiFi.reads==reads);
 now=250;wifiLoop();assert(WiFi.reads==reads+1);
 now=999;wifiLoop();assert(WiFi.reconnects==0);
 now=1000;wifiLoop(); // last poll was at 999; next eligible poll is 1249
 assert(WiFi.reconnects==0);
 now=1249;wifiLoop();assert(WiFi.reconnects==1);
 WiFi.state=WL_CONNECTED;now=1499;wifiLoop();
 now=5000;wifiLoop();assert(WiFi.reconnects==1);
 WiFi.state=WL_DISCONNECTED;now=5250;wifiLoop();assert(WiFi.reconnects==2);
 now=UINT32_MAX-100;wifiSetup();wifiLoop();const auto before=WiFi.reads;
 now=149;wifiLoop();assert(WiFi.reads==before+1);
 now=899;wifiLoop();assert(WiFi.reconnects==3);
}
