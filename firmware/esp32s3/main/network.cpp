#include "uplink.hpp"
#include "platform.hpp"
#include "esp_event.h"
#include "esp_log.h"
#include "esp_netif.h"
#include "esp_netif_sntp.h"
#include "esp_sntp.h"
#include "esp_wifi.h"
#include "nvs_flash.h"
#include <atomic>
#include <cstring>

namespace bench {
namespace {
constexpr char tag[]="network";
void station(void*,esp_event_base_t base,int32_t id,void*) {
    if (base==IP_EVENT && id==IP_EVENT_STA_GOT_IP) connected.store(true);
    if ((base==WIFI_EVENT && id==WIFI_EVENT_STA_DISCONNECTED) ||
        (base==IP_EVENT && id==IP_EVENT_STA_LOST_IP)) connected.store(false);
}
void syncTime(timeval* tv) {
    if (!tv || tv->tv_sec<cfg::earliestEpoch || tv->tv_usec<0 || tv->tv_usec>=1000000) return;
    const Reference ref{Ms(tv->tv_sec)*1000+Ms(tv->tv_usec/1000)+cfg::localUtcOffsetMs,millis()};
    xQueueOverwrite(times,&ref);
}
bool provisioned(wifi_config_t& wifi) {
    if (nvs_flash_init_partition(enrollment)!=ESP_OK) return false;
    nvs_handle_t nvs;
    if (nvs_open_from_partition(enrollment,"network",NVS_READONLY,&nvs)!=ESP_OK) return false;
    char ssid[33]{}, password[65]{};
    std::size_t sn=sizeof(ssid), pn=sizeof(password);
    const bool ok=nvs_get_str(nvs,"ssid",ssid,&sn)==ESP_OK && sn>=2 && sn<=sizeof(ssid)
               && nvs_get_str(nvs,"password",password,&pn)==ESP_OK && pn>=9 && pn<=sizeof(password);
    nvs_close(nvs);
    if (!ok) return false;
    std::memcpy(wifi.sta.ssid,ssid,sn-1);
    std::memcpy(wifi.sta.password,password,pn-1);
    wifi.sta.threshold.authmode=WIFI_AUTH_WPA2_PSK;
    return true;
}
bool begin() {
    wifi_config_t wifi{};
    if (!provisioned(wifi)) return false;
    if (nvs_flash_init()!=ESP_OK || esp_netif_init()!=ESP_OK ||
        esp_event_loop_create_default()!=ESP_OK || !esp_netif_create_default_wifi_sta()) return false;
    wifi_init_config_t init=WIFI_INIT_CONFIG_DEFAULT();
    if (esp_wifi_init(&init)!=ESP_OK || esp_wifi_set_storage(WIFI_STORAGE_RAM)!=ESP_OK ||
        esp_event_handler_register(WIFI_EVENT,WIFI_EVENT_STA_DISCONNECTED,station,nullptr)!=ESP_OK ||
        esp_event_handler_register(IP_EVENT,IP_EVENT_STA_GOT_IP,station,nullptr)!=ESP_OK ||
        esp_event_handler_register(IP_EVENT,IP_EVENT_STA_LOST_IP,station,nullptr)!=ESP_OK ||
        esp_wifi_set_mode(WIFI_MODE_STA)!=ESP_OK || esp_wifi_set_config(WIFI_IF_STA,&wifi)!=ESP_OK)
        return false;
    esp_sntp_config_t config=ESP_NETIF_SNTP_DEFAULT_CONFIG(cfg::ntpServer);
    config.start=false;
    config.sync_cb=syncTime;
    return esp_netif_sntp_init(&config)==ESP_OK && esp_wifi_start()==ESP_OK;
}
}
void networkTask(void*) {
    if (!begin()) {
        ESP_LOGW(tag,"Offline. Check enrollment and Wi-Fi initialization. No NVS erased.");
        vTaskDelete(nullptr);
        return;
    }
#if CONFIG_LUCH_AS5600
    ESP_ERROR_CHECK(xTaskCreate(sender,"controller_https",senderStack,nullptr,networkPriority,nullptr)==pdPASS?ESP_OK:ESP_ERR_NO_MEM);
#endif
    Settings settings;
    bool previous=false;
    Ms retry=0, diagnostic=0;
    std::uint32_t interval=0;
    for (;;) {
        xQueuePeek(netSettings,&settings,0);
        const auto now=millis();
        const bool online=connected.load();
        if (!online && (previous || now>=retry)) {
            if (esp_wifi_connect()!=ESP_OK) ESP_LOGW(tag,"Connect deferred");
            retry=now+settings.wifiReconnectMs;
        }
        if (online && (!previous || interval!=settings.ntpRequestSec)) {
            esp_sntp_set_sync_interval(settings.ntpRequestSec*1000);
            if (esp_netif_sntp_start()==ESP_OK) interval=settings.ntpRequestSec;
            else { interval=0; ESP_LOGW(tag,"SNTP start failed"); }
        }
        if (previous!=online || now>=diagnostic) {
            wifi_ap_record_t ap{};
            if (online && esp_wifi_sta_get_ap_info(&ap)==ESP_OK) ESP_LOGI(tag,"Wi-Fi RSSI=%d",int(ap.rssi));
            else ESP_LOGI(tag,"Wi-Fi awaiting IP");
            diagnostic=now+settings.wifiDiagnosticMs;
        }
        previous=online;
        vTaskDelay(pdMS_TO_TICKS(networkPollMs));
    }
}
}
