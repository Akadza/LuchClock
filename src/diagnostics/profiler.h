#pragma once
#include "../../config.h"
namespace profiling { void printBootDiagnostics(); }
#if PROFILING_ENABLED
#include <Arduino.h>
#include "profile_stats.h"
namespace profiling {
#define PROFILE_METRICS(X) X(loop) X(wifi) X(ntp) X(encoder) X(encoder_poll_gap) X(sensor_read) X(sensor_probe) X(motor) X(motor_gap) X(controller) X(http) X(http_root) X(http_status) X(http_events) X(http_settings) X(http_command) X(http_profile) X(http_other) X(eeprom_commit) X(http_status_snapshot) X(http_status_json) X(http_status_send) X(http_profile_json) X(http_profile_send) X(system_yield) X(heap_sample) X(time_event)
enum class Metric {
#define PROFILE_ENUM(name) name,
 PROFILE_METRICS(PROFILE_ENUM)
#undef PROFILE_ENUM
 count
};
void record(Metric metric,uint32_t elapsed);
void markGap(Metric metric);
void sampleHeap();
class Scope {
  Metric metric_;
  uint32_t start_;
public:
  explicit Scope(Metric metric):metric_(metric),start_(micros()){}
  ~Scope(){record(metric_,uint32_t(micros()-start_));}
  Scope(const Scope&)=delete;
  Scope& operator=(const Scope&)=delete;
};
#if PROFILING_EXPORT_ENABLED
String snapshotJson();
#endif
}
#define PROF_SCOPE(metric) profiling::Scope profileScope_##metric(profiling::Metric::metric)
#define PROF_GAP(metric) profiling::markGap(profiling::Metric::metric)
#define PROF_HEAP() profiling::sampleHeap()
#else
#define PROF_SCOPE(metric) ((void)0)
#define PROF_GAP(metric) ((void)0)
#define PROF_HEAP() ((void)0)
#endif
