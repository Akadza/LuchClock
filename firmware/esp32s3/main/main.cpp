#include "uplink.hpp"
#include "platform.hpp"
#include "ota_client.hpp"
#include "luch/console.hpp"
#include "luch/virtual.hpp"
#include "esp_idf_version.h"
#include "esp_log.h"
#include "esp_heap_caps.h"
#include <cstdio>
#include <inttypes.h>

static_assert(ESP_IDF_VERSION == ESP_IDF_VERSION_VAL(6,1,1));
static_assert(configTICK_RATE_HZ==1000, "Control timing requires 1 ms scheduler ticks");
namespace bench {
QueueHandle_t samples, sensorSettings, netSettings, times;
namespace {
QueueHandle_t commands, replies;
#if CONFIG_LUCH_AS5600
QueueHandle_t edits, confirmations;
#endif
Record startup;
struct Reply {
    bool ok;
    Mode mode;
    Fault fault;
    bool running, valid, healthy, known, fresh, calibrated, saved;
    std::uint16_t offset;
    std::uint32_t position;
    std::uint16_t angle;
    Ms uptime, runtime, wait, pause, clock, syncAge, revision, remaining, lead, measured;
    unsigned configRevision;
    Sample sample;
    Settings settings;
    Record write;
    Entry entry;
    unsigned stack;
};
void publish(const Settings& settings) {
    xQueueOverwrite(sensorSettings,&settings);
    xQueueOverwrite(netSettings,&settings);
}
void control(void*) {
    static Controller c(startup,legacy);
    Virtual model;
    auto wake=xTaskGetTickCount();
    for (;;) {
        Sample sample{};
        Reference reference{};
        Command cmd{};
        const bool request=xQueueReceive(commands,&cmd,0)==pdTRUE;
        bool received=!simulate && xQueueReceive(samples,&sample,0)==pdTRUE;
        bool synced=xQueueReceive(times,&reference,0)==pdTRUE;
        const auto now=millis();
        if constexpr (simulate) {
            received=model.poll(sample,c,now);
            if (request && cmd.op==Op::SimTime) {
                reference={Ms(cmd.value)*1000,now};
                synced=true;
            }
        }
        const bool wasRunning=c.running();
        c.tick(now,received?&sample:nullptr,synced?&reference:nullptr);
        const bool updating=ota::control(c);
        Record write{};
        bool ok=false;
        if (request) {
            const bool allowed=cmd.op==Op::Off || cmd.op==Op::Stop || cmd.op==Op::Status ||
                cmd.op==Op::Settings || cmd.op==Op::Event || cmd.op==Op::Commit;
            if (updating && !allowed) ok=false;
            else if (simulate && cmd.op==Op::SimTime) ok=true;
            else if (simulate && cmd.op==Op::SimJam) { model.motor.jammed=cmd.value!=0; ok=true; }
            else if (simulate && cmd.op==Op::SimMagnet) { model.magnet=cmd.value; ok=true; }
            else if (simulate && cmd.op==Op::SimLink) { model.link=cmd.value!=0; ok=true; }
            else if (output || (cmd.op!=Op::Auto && cmd.op!=Op::Forward && cmd.op!=Op::Timed)) ok=execute(c,cmd,write);
            if (ok && cmd.op==Op::Set) publish(c.settings());
        }
        if (wasRunning!=c.running()) drive(c.running());
#if CONFIG_LUCH_AS5600
        settings::Request edit;
        if (xQueueReceive(edits,&edit,0)==pdTRUE) {
            const auto before=c.settingsRevision();
            const auto answer=settings::handle(c,edit,updating);
            if (before!=c.settingsRevision()) publish(c.settings());
            xQueueOverwrite(confirmations,&answer);
        }
#endif
        publishTelemetry(c);
        if (request) {
            const auto& s=c.sensor();
            const auto* entry=c.journal().recent(cmd.op==Op::Event?cmd.value:0);
            const Reply reply{ok,c.mode(),c.fault(),c.running(),s.valid(),c.healthy(),s.known(),
                c.fresh(),c.calibrated(),c.saved(),c.offset(),s.position(),s.angle(),now,c.runtime(),
                c.wait(),c.pause(),c.local()%cfg::cycleMs,c.syncAge(),c.journal().revision(),
                c.remaining(),c.runLead(),c.measuredDrive(),unsigned(c.settingsRevision()),s.last(),c.settings(),write,entry?*entry:Entry{},unsigned(uxTaskGetStackHighWaterMark(nullptr))};
            xQueueOverwrite(replies,&reply);
        }
        if (xTaskDelayUntil(&wake,pdMS_TO_TICKS(cfg::controlMs))==pdFALSE) {
            // Skip missed ticks. Never fabricate sensor observations to catch up.
            vTaskDelay(1);
            wake=xTaskGetTickCount();
        }
    }
}
Reply call(const Command& cmd) {
    Reply reply{};
    xQueueSend(commands,&cmd,portMAX_DELAY);
    xQueueReceive(replies,&reply,portMAX_DELAY);
    return reply;
}
void service(const char* line) {
    Command cmd;
    if (!parse(line,cmd)) { std::puts("invalid command or value"); return; }
    Reply r=call(cmd);
    if (r.ok && (cmd.op==Op::Save || cmd.op==Op::Calibrate)) {
        const auto ok=saveRecord(r.write);
        r=call({Op::Commit,unsigned(ok)});
        if (!ok) std::puts("NVS commit failed");
    }
    if (cmd.op==Op::Settings) {
        for (const auto& f:fields)
            std::printf("%s=%u [%u..%u]\n",f.name,unsigned(r.settings.*f.member),unsigned(f.min),unsigned(f.max));
    }
    if (r.ok && cmd.op==Op::Event)
        std::printf("at_ms=%" PRIu64 " event=%s value=%u\n",r.entry.at,name(r.entry.kind),unsigned(r.entry.value));
    std::printf("%s mode=%s run=%d fault=%s wait_ms=%" PRIu64 " pause_ms=%" PRIu64
                " runtime_ms=%" PRIu64 " valid=%d healthy=%d i2c=%d raw=%u status=0x%02x"
                " angle=%u known=%d position=%u fresh=%d target_ms=%" PRIu64
                " calibrated=%d offset=%u saved=%d revision=%" PRIu64 " uptime_ms=%" PRIu64 "\n",
                r.ok?"ok":"blocked",name(r.mode),r.running,name(r.fault),r.wait,r.pause,r.runtime,
                r.valid,r.healthy,r.sample.i2cOk,unsigned(r.sample.raw),unsigned(r.sample.status),
                unsigned(r.angle),r.known,unsigned(r.position),r.fresh,r.clock,r.calibrated,
                unsigned(r.offset),r.saved,r.revision,r.uptime);
    if (cmd.op==Op::Status) {
        std::printf("settings_revision=%u remaining_ms=%" PRIu64 " lead_ms=%" PRIu64 " measured_drive_ms_per_minute=%" PRIu64 "\n",
                    r.configRevision,r.remaining,r.lead,r.measured);
        std::printf("control_stack_free_min=%u internal_heap_free=%u largest=%u min_free=%u\n",
            r.stack,unsigned(heap_caps_get_free_size(MALLOC_CAP_INTERNAL)),
            unsigned(heap_caps_get_largest_free_block(MALLOC_CAP_INTERNAL)),
            unsigned(heap_caps_get_minimum_free_size(MALLOC_CAP_INTERNAL)));
        if (r.syncAge!=UINT64_MAX) std::printf("reference_age_ms=%" PRIu64 "\n",r.syncAge);
    }
}
void console() {
    std::puts("status settings event N | off manual forward run_for SEC stop auto reset hour 0..11 | set KEY VALUE save calibrate");
    if (simulate) std::puts("virtual only: time 0..43199 (local seconds) | jam 0/1 | magnet 0..255 | link 0/1");
    char line[lineBytes]{};
    unsigned n=0;
    bool discard=false;
    for (;;) {
        int ch=std::getchar();
        if (ch==EOF) { clearerr(stdin); vTaskDelay(pdMS_TO_TICKS(consolePollMs)); continue; }
        if (ch=='\r' || ch=='\n') {
            if (discard) std::puts("discarded input line");
            else if (n) { line[n]=0; service(line); }
            discard=false;
            n=0;
        } else if (ch==127 || ch==8) { if (n) --n; }
        else if (ch<32 || ch>126 || n+1>=sizeof(line)) discard=true;
        else line[n++]=char(ch);
    }
}
template<class T> QueueHandle_t mailbox() {
    auto handle=xQueueCreate(1,sizeof(T));
    ESP_ERROR_CHECK(handle?ESP_OK:ESP_ERR_NO_MEM);
    return handle;
}
void run(TaskFunction_t task, const char* label, unsigned stack, unsigned priority) {
    ESP_ERROR_CHECK(xTaskCreate(task,label,stack,nullptr,priority,nullptr)==pdPASS?ESP_OK:ESP_ERR_NO_MEM);
}
}
#if CONFIG_LUCH_AS5600
settings::Reply requestSettings(const settings::Request& r) {
    auto rpc=[](const settings::Request& message) {
        settings::Reply answer;
        xQueueSend(edits,&message,portMAX_DELAY);
        xQueueReceive(confirmations,&answer,portMAX_DELAY);
        return answer;
    };
    auto answer=rpc(r);
    if (!answer.write) return answer;
    // The control owner holds saving_ until it receives this private completion.
    const bool ok=saveRecord(answer.record);
    return rpc({ok ? settings::Action::Committed : settings::Action::Failed});
}
#endif
}
extern "C" void app_main() {
    using namespace bench;
    setupOutput();
    if (!loadRecord(startup)) {
        ESP_LOGE("clock","Invalid NVS or unknown settings version. Output disabled, storage preserved.");
        ota::bootFailure();
        return;
    }
    commands=mailbox<Command>();
    replies=mailbox<Reply>();
    samples=mailbox<Sample>();
    times=mailbox<Reference>();
    sensorSettings=mailbox<Settings>();
    netSettings=mailbox<Settings>();
#if CONFIG_LUCH_AS5600
    edits=mailbox<settings::Request>();
    confirmations=mailbox<settings::Reply>();
#endif
    initLink();
    ota::init();
    publish(startup.settings);
    ESP_LOGI("clock","profile=%s output_pin=%d startup=off",profile,runPin);
    run(control,"control",controlStack,controlPriority);
    if (!simulate) run(sensorTask,"sensor",sensorStack,sensorPriority);
    run(networkTask,"network",networkStack,networkPriority);
    console();
}
