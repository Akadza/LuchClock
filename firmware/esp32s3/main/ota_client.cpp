#include "ota_client.hpp"
#include "ota_codec.hpp"
#include "platform.hpp"
#include "esp_ota_ops.h"
#include "esp_image_format.h"
#include "esp_app_desc.h"
#include "esp_http_client.h"
#include "esp_system.h"
#include "esp_log.h"
#include "nvs.h"
#include "psa/crypto.h"
#include <strings.h>

namespace bench::ota {
namespace {
constexpr char tag[]="ota";
#if CONFIG_LUCH_AS5600 && CONFIG_SECURE_SIGNED_APPS_NO_SECURE_BOOT && CONFIG_SECURE_SIGNED_ON_UPDATE_NO_SECURE_BOOT && \
    CONFIG_SECURE_SIGNED_APPS_RSA_SCHEME && CONFIG_BOOTLOADER_APP_ROLLBACK_ENABLE && defined(LUCH_OTA_SPKI) && \
    !CONFIG_BOOTLOADER_APP_ANTI_ROLLBACK && !CONFIG_SECURE_BOOT
constexpr char fingerprint[]=LUCH_OTA_SPKI;
static_assert(sizeof(fingerprint)==65);
#else
constexpr char fingerprint[65]{};
#endif

struct Identity {
    const char *device{}, *auth{}, *ca{};
    char boot[33]{}, id[33]{};
    Ms at{};
};
QueueHandle_t sessions{};
Interlock lock;
std::atomic<std::uint32_t> lastControl{};
bool safe() {
    return lock.safe() && std::uint32_t(millis()-lastControl.load())<cfg::maxControlGapMs;
}
Job job;
const esp_partition_t *running{}, *slot{};
const esp_app_desc_t* app{};
char installed[65]{};
nvs_handle_t storage{};
bool halted=false;
void wait(unsigned ms) { vTaskDelay(pdMS_TO_TICKS(ms)); }
void halt() {
    halted=true;
    lock.inhibit();
    ESP_LOGE(tag,"OTA interlock held, inspect boot slots and pending record locally");
}
bool current(Identity& who) {
    return xQueuePeek(sessions,&who,0)==pdTRUE && millis()-who.at<=2*cfg::networkTimeoutMs;
}
void hex(char (&out)[65],const std::uint8_t* bytes) {
    constexpr char alphabet[]="0123456789abcdef";
    for (unsigned i=0;i<32;++i) {
        out[i*2]=alphabet[bytes[i]>>4];
        out[i*2+1]=alphabet[bytes[i]&15];
    }
    out[64]=0;
}
bool selected() { return running && running==esp_ota_get_boot_partition(); }
bool validApp(const esp_app_desc_t& a) {
    return version(a.version) && version(a.idf_ver) && std::strncmp(a.project_name,"luchclock",sizeof(a.project_name))==0;
}
bool matches(const esp_partition_t* part,const Image& img) {
    esp_app_desc_t a{};
    if (esp_ota_get_partition_description(part,&a)!=ESP_OK || !validApp(a)) return false;
    char elf[65]{};
    hex(elf,a.app_elf_sha256);
    return same(elf,img.elf) && same(a.version,img.firmware) && same(a.idf_ver,img.idf) &&
        a.secure_version==img.security;
}
bool save(Phase next,unsigned written,const char* code="") {
    if (!job.advance(next,written,code) ||
        nvs_set_blob(storage,"pending",&job,sizeof(job))!=ESP_OK || nvs_commit(storage)!=ESP_OK) {
        halt();
        return false;
    }
    return true;
}
void clear() {
    if (!terminal(job.phase) || !selected() ||
        nvs_erase_key(storage,"pending")!=ESP_OK || nvs_commit(storage)!=ESP_OK) {
        halt();
        return;
    }
    job=Job{};
    lock.release();
}
struct Request {
    esp_http_client_handle_t h{};
    char url[160]{}, etag[68]{}, range[72]{};
    bool bad=false;
    static esp_err_t event(esp_http_client_event_t* e) {
        if (e->event_id!=HTTP_EVENT_ON_HEADER) return ESP_OK;
        auto& self=*static_cast<Request*>(e->user_data);
        if (!e->header_key || !e->header_value) self.bad=true;
        else if (!strcasecmp(e->header_key,"ETag"))
            self.bad|=self.etag[0] || !copy(self.etag,e->header_value);
        else if (!strcasecmp(e->header_key,"Content-Range"))
            self.bad|=self.range[0] || !copy(self.range,e->header_value);
        else if (!strcasecmp(e->header_key,"Content-Encoding") && strcasecmp(e->header_value,"identity"))
            self.bad=true;
        return ESP_OK;
    }
    bool open(const Identity& who,const char* suffix,const char* json=nullptr,const char* requested=nullptr) {
        if (!format(url,"https://%s/api/v1/controllers/%s/ota/%s",cfg::controllerAddress,who.device,suffix)) return false;
        esp_http_client_config_t c{};
        c.url=url;
        c.cert_pem=who.ca;
        c.method=json?HTTP_METHOD_POST:HTTP_METHOD_GET;
        c.disable_auto_redirect=true;
        c.timeout_ms=cfg::networkTimeoutMs;
        c.user_data=this;
        c.event_handler=event;
        h=esp_http_client_init(&c);
        const int length=json?int(std::strlen(json)):0;
        return h && esp_http_client_set_header(h,"Authorization",who.auth)==ESP_OK &&
            (!json || esp_http_client_set_header(h,"Content-Type","application/json")==ESP_OK) &&
            (!requested || esp_http_client_set_header(h,"Range",requested)==ESP_OK) &&
            esp_http_client_open(h,length)==ESP_OK &&
            (!json || esp_http_client_write(h,json,length)==length);
    }
    ~Request() { if (h) esp_http_client_cleanup(h); }
};
struct Reply {
    cJSON* root{};
    bool post(const Identity& who,const char* method,const char* json) {
        Request req;
        if (!req.open(who,method,json)) return false;
        static char body[2048];
        const auto n=esp_http_client_fetch_headers(req.h);
        if (req.bad || n<=0 || n>=int(sizeof(body)) || esp_http_client_get_status_code(req.h)!=200 ||
            esp_http_client_is_chunked_response(req.h)) return false;
        if (esp_http_client_read_response(req.h,body,int(n))!=n ||
            !esp_http_client_is_complete_data_received(req.h) || std::memchr(body,0,n)) return false;
        body[n]=0;
        // The Go protocol emits flat ASCII tokens. Bound parser depth before cJSON recursion.
        unsigned depth=0;
        for (auto* p=body;*p;++p) {
            if (*p=='\\' || *p=='[' || (*p=='{' && ++depth>4) || (*p=='}' && depth--==0)) return false;
        }
        root=cJSON_ParseWithOpts(body,nullptr,1);
        return v1reply(root);
    }
    ~Reply() { cJSON_Delete(root); }
};
bool report() {
    // Retries preserve all logical fields except session_id (server may have restarted).
    for (unsigned attempt=0;attempt<3;++attempt) {
        if (attempt) wait(500u<<attempt);
        Identity who{};
        if (!current(who)) continue;
        char json[768];
        if (!format(json,R"({"protocol_version":1,"session_id":"%s","boot_id":"%s","firmware_version":"%s","running_elf_sha256":"%s","job_id":"%s","sequence":%u,"state":"%s","bytes_written":%u,"code":"%s","app_confirmed":%s,"safe_to_release":%s})",
            who.id,who.boot,app->version,installed,job.image.id,unsigned(job.sequence),state(job.phase),
            unsigned(job.bytes),job.code,boolean(job.phase==Phase::Done),boolean(terminal(job.phase)))) return false;
        Reply reply;
        if (reply.post(who,"report",json) && acknowledged(job,reply.root,false)) return true;
    }
    return false;
}
struct Writer {
    esp_ota_handle_t handle{};
    psa_hash_operation_t sha=PSA_HASH_OPERATION_INIT;
    bool started=false;
    unsigned written=0;
    bool begin() {
        started=safe() && selected() && psa_crypto_init()==PSA_SUCCESS &&
            psa_hash_setup(&sha,PSA_ALG_SHA_256)==PSA_SUCCESS &&
            esp_ota_begin(slot,OTA_WITH_SEQUENTIAL_WRITES,&handle)==ESP_OK;
        return started;
    }
    bool write(const std::uint8_t* data,unsigned n) {
        if (!safe() || n>job.image.size-written || psa_hash_update(&sha,data,n)!=PSA_SUCCESS ||
            esp_ota_write(handle,data,n)!=ESP_OK) return false;
        written+=n;
        return true;
    }
    bool finish() {
        std::uint8_t sum[32];
        std::size_t len=0;
        char digestHex[65]{};
        if (!safe() || written!=job.image.size ||
            psa_hash_finish(&sha,sum,sizeof(sum),&len)!=PSA_SUCCESS || len!=32) return false;
        hex(digestHex,sum);
        if (!same(digestHex,job.image.sha)) return false;
        // IDF checks the Secure Boot V2 signature with the existing app's trusted key.
        started=false; // esp_ota_end consumes the handle even on validation failure.
        return esp_ota_end(handle)==ESP_OK && matches(slot,job.image);
    }
    ~Writer() {
        if (started) esp_ota_abort(handle);
        psa_hash_abort(&sha);
    }
};
enum class Transfer { Retry, Progress, Complete, Abort };
Transfer receive(Writer& sink,Ms started,Ms progress) {
    Identity who{};
    if (!current(who)) return Transfer::Retry;
    char suffix[64],range[64],expected[72],etag[68];
    const unsigned size=job.image.size;
    if (!format(suffix,"jobs/%s/image",job.image.id) ||
        !format(range,"bytes=%u-%u",sink.written,size-1) ||
        !format(expected,"bytes %u-%u/%u",sink.written,size-1,size) ||
        !format(etag,"\"%s\"",job.image.sha)) return Transfer::Abort;
    Request req;
    if (!req.open(who,suffix,nullptr,range)) return Transfer::Retry;
    const auto length=esp_http_client_fetch_headers(req.h);
    const auto status=esp_http_client_get_status_code(req.h);
    if (length<0 || status==503) return Transfer::Retry;
    if (req.bad || status!=206 || !same(req.etag,etag) || !same(req.range,expected) ||
        length!=size-sink.written || esp_http_client_is_chunked_response(req.h)) return Transfer::Abort;
    static std::uint8_t buf[4096];
    while (sink.written<size) {
        const auto n=esp_http_client_read(req.h,reinterpret_cast<char*>(buf),sizeof(buf));
        if (n<=0) return Transfer::Retry;
        if (millis()-started>=deadlineMs || !sink.write(buf,n)) return Transfer::Abort;
        // Never keep a third TLS context alive just to send a progress report.
        if (sink.written<size && millis()-progress>=reportMs) return Transfer::Progress;
    }
    return esp_http_client_is_complete_data_received(req.h)?Transfer::Complete:Transfer::Abort;
}
const char* install() {
    Writer sink;
    if (!report()) return "start_unconfirmed";
    if (!sink.begin()) return "flash_begin";
    Ms started=millis(), progress=started;
    unsigned retries=0;
    for (;;) {
        if (millis()-started>=deadlineMs) return "download_timeout";
        const auto result=receive(sink,started,progress);
        if (result==Transfer::Complete) break;
        if (result==Transfer::Abort) return "image_transfer";
        if (result==Transfer::Retry) {
            if (++retries>3) return "download_lost";
            wait(500u<<retries);
        } else {
            if (!save(Phase::Download,sink.written) || !report()) return "progress_unconfirmed";
            progress=millis();
        }
    }
    if (!save(Phase::Verify,sink.written) || !report()) return "verify_unconfirmed";
    if (!sink.finish()) return "image_invalid";
    if (!save(Phase::Restart,sink.written) || !report()) return "restart_unconfirmed";
    if (!safe() || !selected() || esp_ota_set_boot_partition(slot)!=ESP_OK) return "boot_slot";
    if (esp_ota_get_boot_partition()!=slot || !esp_ota_check_rollback_is_possible() || !safe()) {
        halt();
        return "boot_uncertain";
    }
    esp_restart();
    return "restart_failed";
}
void poll() {
    Identity who{};
    if (!current(who)) return;
    char json[768];
    const bool pending=job.image.id[0]!=0;
    if (!format(json,R"({"protocol_version":1,"session_id":"%s","boot_id":"%s","firmware_version":"%s","running_elf_sha256":"%s","profile":"%s","signing_key_sha256":"%s","slot_bytes":%u,"secure_version":%u,"signed_updates":true,"rollback_enabled":true,"ready":%s,"pending_job_id":"%s"})",
        who.id,who.boot,app->version,installed,targetProfile,fingerprint,unsigned(slot->size),
        unsigned(app->secure_version),boolean(!pending && lock.ready() && selected()),job.image.id)) return;
    Image image{};
    {
        Reply reply;
        if (!reply.post(who,"poll",json)) return;
        const auto* offerNode=field(reply.root,"job");
        if (pending) {
            if (acknowledged(job,field(reply.root,"receipt"),true)) { clear(); return; }
            // Unknown job, unrelated ID or local/remote discrepancy: no automatic reinstall.
            if (!same(str(offerNode,"job_id"),job.image.id) || !terminal(job.phase)) return;
            if (selected() && report()) clear();
            return;
        }
        if (!offer(offerNode,who.device,image) ||
            !image.fits(installed,fingerprint,slot->size,app->secure_version)) return;
    }
    lock.request();
    for (unsigned i=0;i<50 && !safe();++i) wait(10);
    if (!safe() || !selected()) { lock.release(); return; }
    job.image=image;
    copy(job.original,installed);
    if (!save(Phase::Download,0)) return;
    const char* error=install();
    if (halted || !selected() || !lock.locked()) { halt(); return; }
    if (save(Phase::Failed,job.bytes,error) && report()) clear();
}
bool selfTest() {
    Ms stable=0;
    for (Ms start=millis();millis()-start<verifyMs;wait(20)) {
        if (!safe()) stable=0;
        else if (!stable) stable=millis();
        else if (millis()-stable>=stableMs) return true;
    }
    return false;
}
bool restore() {
    esp_ota_img_states_t stateNow=ESP_OTA_IMG_UNDEFINED, other=ESP_OTA_IMG_UNDEFINED;
    const auto status=esp_ota_get_state_partition(running,&stateNow);
    if (status!=ESP_OK || (stateNow!=ESP_OTA_IMG_VALID && stateNow!=ESP_OTA_IMG_PENDING_VERIFY)) return false;
    const bool pending=stateNow==ESP_OTA_IMG_PENDING_VERIFY;
    std::size_t n=sizeof(job);
    const auto result=nvs_get_blob(storage,"pending",&job,&n);
    if (result==ESP_ERR_NVS_NOT_FOUND) {
        if (pending) return false;
        ESP_LOGI(tag,"Signed %s VALID, standby %s, no pending job",running->label,slot->label);
        lock.release();
        return true;
    }
    if (result!=ESP_OK || n!=sizeof(job) || !job.valid() ||
        !same(job.image.key,fingerprint) || job.image.security!=app->secure_version) return false;
    const bool reverted=esp_ota_get_state_partition(slot,&other)==ESP_OK &&
        (other==ESP_OTA_IMG_INVALID || other==ESP_OTA_IMG_ABORTED) && matches(slot,job.image);
    if (same(installed,job.image.elf) && !matches(running,job.image)) return false;
    switch (recover(job,installed,selected(),pending,stateNow==ESP_OTA_IMG_VALID,reverted)) {
        case Recovery::Confirm:
            if (!esp_ota_check_rollback_is_possible() || !selfTest() || !selected() || !safe() ||
                esp_ota_mark_app_valid_cancel_rollback()!=ESP_OK) return false;
            [[fallthrough]];
        case Recovery::Success:
            return save(Phase::Done,job.image.size);
        case Recovery::Reverted:return save(Phase::Rollback,job.bytes,"boot_rollback");
        case Recovery::Failure:return save(Phase::Failed,job.bytes,"interrupted");
        case Recovery::RetryTerminal:
            // A new boot changes report identity. Poll for the previous receipt first.
            return true;
        case Recovery::Refuse:return false;
    }
    return false;
}
bool startup() {
    app=esp_app_get_description();
    slot=esp_ota_get_next_update_partition(running);
    if (!validApp(*app) || !selected() || !slot || slot==running ||
        nvs_open_from_partition(partition,"ota_v1",NVS_READWRITE,&storage)!=ESP_OK) return false;
    hex(installed,app->app_elf_sha256);
    esp_partition_pos_t pos{};
    pos.offset=running->address;
    pos.size=running->size;
    esp_image_metadata_t meta{};
    return digest(installed) && esp_image_verify(ESP_IMAGE_VERIFY,&pos,&meta)==ESP_OK && restore();
}
void worker(void*) {
    if (!startup()) {
        halt();
        bootFailure();
    }
    while (!halted) {
        Identity who{};
        if (!current(who)) { wait(networkPollMs); continue; }
        poll();
        wait(pollMs);
    }
    vTaskDelete(nullptr);
}
}
void bootFailure() {
    const auto* part=esp_ota_get_running_partition();
    esp_ota_img_states_t stateNow{};
    if (part && esp_ota_get_state_partition(part,&stateNow)==ESP_OK && stateNow==ESP_OTA_IMG_PENDING_VERIFY) {
        ESP_LOGE(tag,"Local self-test failed; asking bootloader to roll back");
        esp_ota_mark_app_invalid_rollback_and_reboot();
    }
}
void init() {
    running=esp_ota_get_running_partition();
    if (!digest(fingerprint)) {
        // Never confirm a pending unsigned build accidentally selected via service tooling.
        esp_ota_img_states_t s{};
        if (running && esp_ota_get_state_partition(running,&s)==ESP_OK && s==ESP_OTA_IMG_PENDING_VERIFY) {
            halt();
            bootFailure();
        }
        return;
    }
    lock.inhibit();
    sessions=xQueueCreate(1,sizeof(Identity));
    if (!sessions || !running || xTaskCreate(worker,"ota",12288,nullptr,networkPriority-1,nullptr)!=pdPASS) {
        halt();
        bootFailure();
    }
}
bool control(const luch::Controller& c) {
    if (!sessions) return lock.locked();
    lastControl.store(std::uint32_t(c.now()));
    return lock.control(!c.running() && !c.wait() && !c.saving() && c.saved() && c.mode()==Mode::Off &&
        c.healthy() && c.fault()==Fault::None);
}
void session(const char* device,const char* auth,const char* ca,const char* boot,const char* id) {
    if (!sessions) return;
    Identity who{device,auth,ca};
    if (!copy(who.boot,boot) || !copy(who.id,id) || !digest(who.boot) || !digest(who.id)) return;
    who.at=millis();
    xQueueOverwrite(sessions,&who);
}
}
