#include "profiler.h"
#include <Arduino.h>
extern "C" {
#include <user_interface.h> // Complete SDK rst_info definition.
}
#if PROFILING_ENABLED && PROFILING_EXPORT_ENABLED
#include <ESP8266WiFi.h>
#endif

namespace profiling {
#if PROFILING_ENABLED && PROFILING_EXPORT_ENABLED
static uint32_t bootResetCode=0;
static String bootResetReason,bootResetInfo;
#endif

void printBootDiagnostics(){
  const uint32_t code=ESP.getResetInfoPtr()->reason;
  const String reason=ESP.getResetReason();
  const String info=ESP.getResetInfo();
  Serial.printf("[SYSTEM] Reset code: %lu\n",static_cast<unsigned long>(code));
  Serial.print(F("[SYSTEM] Reset reason: "));Serial.println(reason);
  Serial.print(F("[SYSTEM] Reset info: "));Serial.println(info);
#if PROFILING_ENABLED && PROFILING_EXPORT_ENABLED
  bootResetCode=code;
  bootResetReason=reason;
  bootResetInfo=info;
#endif
}
}
#if PROFILING_ENABLED
#include <stdio.h>
namespace profiling {
static constexpr unsigned metricCount=static_cast<unsigned>(Metric::count);
static Stats stats[metricCount];
static Gap gaps[metricCount];
static uint32_t heapSampleAt=0,heapFree=0,heapMin=UINT32_MAX,heapBlock=0,heapBlockMin=UINT32_MAX;
static uint8_t heapFragmentation=0,heapFragmentationMax=0;
static bool heapSampled=false;
void record(Metric metric,uint32_t elapsed){stats[static_cast<unsigned>(metric)].record(elapsed);}
void markGap(Metric metric){
  const unsigned i=static_cast<unsigned>(metric);
  gaps[i].mark(micros(),stats[i]);
}
void sampleHeap(){
  const uint32_t now=millis();
  if(heapSampled && uint32_t(now-heapSampleAt)<1000)return;
  PROF_SCOPE(heap_sample);
  heapSampled=true;heapSampleAt=now;
  heapFree=ESP.getFreeHeap();heapBlock=ESP.getMaxFreeBlockSize();
  heapFragmentation=ESP.getHeapFragmentation();
  if(heapFree<heapMin)heapMin=heapFree;
  if(heapBlock<heapBlockMin)heapBlockMin=heapBlock;
  if(heapFragmentation>heapFragmentationMax)heapFragmentationMax=heapFragmentation;
}
#if PROFILING_EXPORT_ENABLED
static const char* const names[]={
#define PROFILE_NAME(name) #name,
 PROFILE_METRICS(PROFILE_NAME)
#undef PROFILE_NAME
};
static void number(String& out,uint64_t value){
  char buf[24];snprintf(buf,sizeof(buf),"%llu",static_cast<unsigned long long>(value));out+=buf;
}
static void jsonString(String& out,const String& value){
  out+='"';
  for(unsigned i=0;i<value.length();++i){
    const unsigned char c=value[i];
    if(c=='"' || c=='\\'){out+='\\';out+=static_cast<char>(c);}
    else if(c<32){
      char escaped[7];
      snprintf(escaped,sizeof(escaped),"\\u%04x",static_cast<unsigned>(c));
      out+=escaped;
    }else out+=static_cast<char>(c);
  }
  out+='"';
}
String snapshotJson(){
  sampleHeap();
  String out;
  out.reserve(4096);
  out+=F("{\"schema\":1,\"version\":\"" FIRMWARE_VERSION "\",\"uptime_ms\":");number(out,millis());
  out+=F(",\"reset_code\":");number(out,bootResetCode);
  out+=F(",\"reset_reason\":");jsonString(out,bootResetReason);
  out+=F(",\"reset_info\":");jsonString(out,bootResetInfo);
  out+=F(",\"wifi_rssi_dbm\":");
  if(WiFi.status()==WL_CONNECTED)out+=static_cast<long>(WiFi.RSSI());
  else out+=F("null");
  out+=F(",\"heap_free\":");number(out,heapFree);
  out+=F(",\"heap_min\":");number(out,heapMin);
  out+=F(",\"heap_max_block\":");number(out,heapBlock);
  out+=F(",\"heap_min_block\":");number(out,heapBlockMin);
  out+=F(",\"heap_fragmentation\":");number(out,heapFragmentation);
  out+=F(",\"heap_fragmentation_max\":");number(out,heapFragmentationMax);
  out+=F(",\"bounds_us\":[100,1000,5000,10000,25000,100000,500000],\"metrics\":{");
  for(unsigned i=0;i<metricCount;++i){
    if(i)out+=',';
    out+='"';out+=names[i];out+=F("\":{\"count\":");number(out,stats[i].count);
    out+=F(",\"total_us\":");number(out,stats[i].totalUs);
    out+=F(",\"max_us\":");number(out,stats[i].maxUs);
    out+=F(",\"buckets\":[");
    for(unsigned b=0;b<8;++b){if(b)out+=',';number(out,stats[i].buckets[b]);}
    out+=F("]}");
  }
  out+=F("}}");return out;
}
#endif
}
#endif
