#include "esp_idf_version.h"
#include "esp_log.h"
#include "luch/plant.hpp"
#include "clock_tracker.h"
static_assert(ESP_IDF_VERSION == ESP_IDF_VERSION_VAL(6,1,1));
extern "C" void app_main() {
    // No GPIO access in the default build. Check the reference plant at the seam.
    luch::Plant plant(luch::cfg::cycleMs - 5);
    position_math::ClockTracker tracker(65520);
    plant.advance(1, true);
    if (!tracker.setHour(11) || !tracker.advance(0, 16) || tracker.position() || plant.raw()) {
        ESP_LOGE("clock", "virtual seam self-test failed");
        return;
    }
    ESP_LOGI("clock", "virtual drive OFF, seam self-test passed");
}
