#include "uplink.hpp"
#if CONFIG_LUCH_AS5600
#include "luch/settings_wire.hpp"
#include <strings.h>
#include "ota_client.hpp"
#include "esp_http_client.h"
#include "esp_app_desc.h"
#include "esp_random.h"
#include "esp_log.h"
#include "nvs.h"
#include <cstdio>
#include <cstring>

namespace bench {
namespace {
constexpr char tag[]="uplink";
QueueHandle_t telemetry, outbox;
struct Access {
    char device[8]{}, auth[72]{}, ca[2048]{}, address[32]{};
    bool read() {
        nvs_handle_t n;
        if (nvs_open_from_partition(enrollment,"controller",NVS_READONLY,&n)!=ESP_OK) return false;
        std::size_t dl=sizeof(device), al=sizeof(auth)-7, cl=sizeof(ca), url=sizeof(address);
        std::memcpy(auth,"Bearer ",7);
        const bool ok=nvs_get_str(n,"device_id",device,&dl)==ESP_OK &&
            nvs_get_str(n,"token",auth+7,&al)==ESP_OK && nvs_get_str(n,"ca_pem",ca,&cl)==ESP_OK &&
            nvs_get_str(n,"address",address,&url)==ESP_OK;
        nvs_close(n);
        return ok && std::strcmp(address,cfg::controllerAddress)==0 &&
            std::strncmp(device,"clock-",6)==0 && device[6]>='1' && device[6]<='4' && device[7]==0 &&
            v1::hex(auth+7,64) && std::strncmp(ca,"-----BEGIN CERTIFICATE-----",27)==0;
    }
};
class Transport {
    esp_http_client_handle_t http_{};
    char url_[128]{}, response_[v1::replyBytes]{};
    std::size_t used_=0;
    bool failed_=false, finished_=false;
    Ms started_=0;
    bool settingsPending_=false;
    v1::SettingsWire settings_;
    static esp_err_t event(esp_http_client_event_t* e) {
        auto& self=*static_cast<Transport*>(e->user_data);
        if (e->event_id==HTTP_EVENT_ON_HEADER && e->header_key && e->header_value &&
            !strcasecmp(e->header_key,"X-LuchClock-Settings") &&
            std::strcmp(e->header_value,"1")==0) self.settingsPending_=true;
        if (e->event_id==HTTP_EVENT_ON_FINISH) self.finished_=true;
        if (e->event_id!=HTTP_EVENT_ON_DATA || !e->data_len) return ESP_OK;
        if (e->data_len<0 || self.used_+std::size_t(e->data_len)>=sizeof(self.response_) ||
            millis()-self.started_>cfg::networkTimeoutMs || std::memchr(e->data,0,e->data_len)) {
            self.failed_=true;
            return ESP_FAIL;
        }
        std::memcpy(self.response_+self.used_,e->data,e->data_len);
        self.used_+=e->data_len;
        return ESP_OK;
    }
    bool send(const Access& a, v1::Session& session,const char* path,const char* body) {
        const int n=std::snprintf(url_,sizeof(url_),"https://%s/api/v1/controllers/%s/%s",
            a.address,a.device,path);
        if (n<=0 || std::size_t(n)>=sizeof(url_)) return false;
        started_=millis();
        finished_=failed_=settingsPending_=false;
        used_=0;
        if (!http_) {
            esp_http_client_config_t config{};
            config.url=url_;
            config.cert_pem=a.ca;
            config.user_data=this;
            config.event_handler=event;
            config.disable_auto_redirect=true;
            config.timeout_ms=cfg::networkTimeoutMs;
            config.keep_alive_enable=true;
            http_=esp_http_client_init(&config);
            if (!http_) return false;
        }
        if (esp_http_client_set_url(http_,url_)!=ESP_OK ||
            esp_http_client_set_method(http_,HTTP_METHOD_POST)!=ESP_OK ||
            esp_http_client_set_header(http_,"Content-Type","application/json")!=ESP_OK ||
            esp_http_client_set_header(http_,"Authorization",a.auth)!=ESP_OK ||
            esp_http_client_set_post_field(http_,body,std::strlen(body))!=ESP_OK ||
            esp_http_client_perform(http_)!=ESP_OK) return false;
        const auto status=esp_http_client_get_status_code(http_);
        if (status==409) session.reconnect();
        response_[used_]=0;
        return status==200 && finished_ && !failed_ && millis()-started_<=cfg::networkTimeoutMs;
    }
public:
    bool post(const Access& a, v1::Session& session) {
        const bool hello=!session.established();
        if (!send(a,session,hello?"hello":"exchange",session.body()) || !session.accept(response_))
            return false;
        if (!hello && settingsPending_) {
            char poll[64];
            std::snprintf(poll,sizeof(poll),R"({"session_id":"%s"})",session.sessionID());
            const auto start=millis();
            if (!send(a,session,"settings/poll",poll)) close();
            else if (const char* body=settings_.process(session.sessionID(),response_,start,requestSettings)) {
                if (!send(a,session,"settings/result",body) || !settings_.acknowledged(response_)) close();
            }
        }
        // The exchange ACK is final even when the optional side request failed.
        return true;
    }
    void close() {
        if (http_) esp_http_client_cleanup(http_);
        http_=nullptr;
    }
};
}
void initLink() {
    telemetry=xQueueCreate(1,sizeof(v1::Snapshot));
    outbox=xQueueCreate(cfg::journalSize,sizeof(v1::Notice));
    ESP_ERROR_CHECK(telemetry && outbox?ESP_OK:ESP_ERR_NO_MEM);
}
void publishTelemetry(const Controller& c) {
    // No HTTP, formatting or waits in the control loop. Never evict an unacknowledged head.
    static Ms published=0, due=0;
    static std::uint32_t dropped=0;
    const auto& log=c.journal();
    if (dropped) {
        const v1::Notice notice{"event_overflow","warning",dropped};
        if (xQueueSend(outbox,&notice,0)==pdTRUE) dropped=0;
    }
    while (published<log.revision()) {
        const auto* entry=log.recent(log.revision()-1-published++);
        if (!entry) { ++dropped; continue; }
        auto notice=v1::notice(*entry);
        if (xQueueSend(outbox,&notice,0)!=pdTRUE) ++dropped;
    }
    if (c.now()>=due) {
        auto snapshot=v1::snapshot(c);
        xQueueOverwrite(telemetry,&snapshot);
        due=c.now()+cfg::exchangeMs;
    }
}
void sender(void*) {
    static Access access;
    static Transport transport;
    static v1::Session session;
    if (!access.read()) {
        ESP_LOGW(tag,"No matching controller enrollment. HTTPS exchange disabled.");
        vTaskDelete(nullptr);
        return;
    }
    char boot[33]{};
    unsigned retries=0;
    for (;;) {
        v1::Snapshot s{};
        if (!connected.load() || xQueuePeek(telemetry,&s,0)!=pdTRUE ||
            !s.linkTime || millis()-s.uptime>=2*cfg::exchangeMs) {
            transport.close();
            vTaskDelay(pdMS_TO_TICKS(networkPollMs));
            continue;
        }
        if (!boot[0]) {
            // Wi-Fi is active, enabling the hardware random source.
            std::uint8_t id[16];
            esp_fill_random(id,sizeof(id));
            for (unsigned i=0;i<sizeof(id);++i) std::snprintf(boot+2*i,3,"%02x",unsigned(id[i]));
        }
        const auto start=millis();
        const auto before=session.confirmed();
        const bool hello=!session.established();
        v1::Notice notice{};
        const bool queued=xQueuePeek(outbox,&notice,0)==pdTRUE;
        const bool built=hello ? session.hello(boot,esp_app_get_description()->version) :
            session.exchange(s,queued?&notice:nullptr);
        if (built && transport.post(access,session)) {
            if (session.confirmed()>before) xQueueReceive(outbox,&notice,0);
            if (session.established() && s.fresh) ota::session(access.device,access.auth,access.ca,boot,session.sessionID());
            retries=0;
            const auto dt=millis()-start;
            vTaskDelay(pdMS_TO_TICKS(hello || dt>=cfg::exchangeMs ? 1 : cfg::exchangeMs-dt));
        } else {
            transport.close();
            if (!retries) ESP_LOGW(tag,"Exchange interrupted, retaining pending events");
            const auto delay=(cfg::retryInitialMs<<retries)+esp_random()%cfg::retryJitterMs;
            if (retries<cfg::retryMaxShift) ++retries;
            vTaskDelay(pdMS_TO_TICKS(delay));
        }
    }
}
}
#endif
