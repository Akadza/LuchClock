#include "platform.hpp"
#include "luch/ace.hpp"
#include "luch/record.hpp"
#include "driver/gpio.h"
#include "driver/i2c_master.h"
#include "nvs_flash.h"
#include "esp_log.h"

namespace bench {
bool loadRecord(Record& boot) {
    if (nvs_flash_init_partition(partition)!=ESP_OK) return false;
    nvs_handle_t nvs;
    auto err=nvs_open_from_partition(partition,profile,NVS_READONLY,&nvs);
    if (err==ESP_ERR_NVS_NOT_FOUND) return true;
    if (err!=ESP_OK) return false;
    Words words{};
    std::size_t n=sizeof(words);
    err=nvs_get_blob(nvs,"record",words.data(),&n);
    nvs_close(nvs);
    return err==ESP_ERR_NVS_NOT_FOUND || (err==ESP_OK && n==sizeof(words) && decode(words,boot)
        && (!legacy || boot.offset%aceScale==0));
}
bool saveRecord(const Record& next) {
    if (!next.sane()) return false;
    nvs_handle_t nvs;
    if (nvs_open_from_partition(partition,profile,NVS_READWRITE,&nvs)!=ESP_OK) return false;
    const auto words=encode(next);
    const bool ok=nvs_set_blob(nvs,"record",words.data(),sizeof(words))==ESP_OK &&
                  nvs_commit(nvs)==ESP_OK;
    nvs_close(nvs);
    return ok;
}
void setupOutput() {
    if constexpr (output && !simulate) {
        const auto pin=gpio_num_t(runPin);
        ESP_ERROR_CHECK(gpio_set_level(pin,0));
        ESP_ERROR_CHECK(gpio_set_direction(pin,GPIO_MODE_OUTPUT));
    }
}
void drive(bool on) {
    if constexpr (output && !simulate) ESP_ERROR_CHECK(gpio_set_level(gpio_num_t(runPin),on));
}

namespace {
class Bus {
    i2c_master_bus_handle_t bus_{};
    i2c_master_dev_handle_t device_{};
    bool detect() {
        unsigned count=0;
        std::uint8_t address=cfg::sensorAddress;
        for (auto base:{0x20,0x38}) {
            for (int a=base;a<base+8;++a) {
                const auto rc=i2c_master_probe(bus_,a,cfg::i2cTimeoutMs);
                if (rc==ESP_OK) { ++count; if (legacy) address=a; }
                else if (rc!=ESP_ERR_NOT_FOUND) return false;
            }
        }
        const auto as=i2c_master_probe(bus_,cfg::sensorAddress,cfg::i2cTimeoutMs);
        if (as!=ESP_OK && as!=ESP_ERR_NOT_FOUND) return false;
        if (!matchesBus(legacy,as==ESP_OK,count)) return false;
        i2c_device_config_t dev{};
        dev.dev_addr_length=I2C_ADDR_BIT_LEN_7;
        dev.device_address=address;
        dev.scl_speed_hz=cfg::i2cHz;
        if (i2c_master_bus_add_device(bus_,&dev,&device_)!=ESP_OK) return false;
        if constexpr (legacy) {
            const std::uint8_t input=0xff;
            if (i2c_master_transmit(device_,&input,1,cfg::i2cTimeoutMs)!=ESP_OK) {
                disconnect();
                return false;
            }
        }
        return true;
    }
    void disconnect() {
        if (device_) ESP_ERROR_CHECK(i2c_master_bus_rm_device(device_));
        device_=nullptr;
    }
    bool reg(std::uint8_t r, std::uint8_t* data, unsigned size) {
        return i2c_master_transmit_receive(device_,&r,1,data,size,cfg::i2cTimeoutMs)==ESP_OK;
    }
public:
    void init() {
        i2c_master_bus_config_t config{};
        config.i2c_port=I2C_NUM_0;
        config.sda_io_num=gpio_num_t(sda);
        config.scl_io_num=gpio_num_t(scl);
        config.clk_source=I2C_CLK_SRC_DEFAULT;
        config.glitch_ignore_cnt=7;
        // External pull-ups. No access to AS5600 configuration or OTP.
        ESP_ERROR_CHECK(i2c_new_master_bus(&config,&bus_));
    }
    Sample read() {
        if (!device_ && !detect()) return {millis(),0,0,false};
        if constexpr (legacy) {
            std::uint8_t code;
            if (i2c_master_receive(device_,&code,1,cfg::i2cTimeoutMs)==ESP_OK)
                return {millis(),decodeACE(code),cfg::magnetGood,true};
        } else {
            std::uint8_t status=0, angle[2]{};
            if (reg(cfg::statusReg,&status,1) && reg(cfg::rawReg,angle,2))
                return Sample::decode(millis(),status,angle[0],angle[1]);
        }
        disconnect();
        return {millis(),0,0,false};
    }
};
}
void sensorTask(void*) {
    Bus bus;
    bus.init();
    Settings config;
    for (;;) {
        xQueuePeek(sensorSettings,&config,0);
        const auto start=millis();
        const auto sample=bus.read();
        xQueueOverwrite(samples,&sample);
        const auto elapsed=millis()-start;
        const auto delay=sample.i2cOk ? config.encoderPollMs : config.encoderProbeMs;
        vTaskDelay(pdMS_TO_TICKS(elapsed<delay ? delay-elapsed : 1));
    }
}
}
