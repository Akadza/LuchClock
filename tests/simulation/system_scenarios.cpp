#include <cstdlib>
#include <vector>
#include <array>
#include <algorithm>
#include <ctime>
#include "../../config.h"
#include "../../src/storage/storage.h"
#include "../../src/encoder/encoder_calibration.h"
#include "../../src/network/time_manager.h"
#include <iostream>
#include <Arduino.h>
#include <Wire.h>
#include "../../src/application/controller.h"
#include "../../src/application/hardware.h"
#include "../../src/application/event_logger.h"
#include "../../src/encoder/encoder_reader.h"
#include "../../src/motor/motor_controller.h"
#define CHECK(x) do { if (!(x)) { std::cerr << "Failed line " << __LINE__ << ": " << #x << '\n'; std::exit(EXIT_FAILURE); } } while (false)
FakeSerial Serial;
FakeWire Wire;
static uint32_t nowMs=0;
static uint8_t output=LOW;
static uint64_t virtualMs=0;
static time_t epochBase=0;
static unsigned timeReads=0;
static uint64_t epochAt=0;
static void (*syncCallback)()=nullptr;
static bool networkUp=true;
static unsigned highWrites=0;
unsigned long millis(){return nowMs;}
void digitalWrite(uint8_t pin,uint8_t value){CHECK(pin==MOTOR_OUTPUT_PIN);if(value==HIGH && output!=HIGH)++highWrites;output=value;}
void pinMode(uint8_t,uint8_t){}
// Virtual EEPROM: pending bytes and committed bytes are independent.
class MemoryStorage final:public IStorage {
public:
 std::array<uint8_t,128> persisted{},buffer{};
 bool fail=false;
 unsigned writes=0;
 MemoryStorage(){persisted.fill(255);buffer=persisted;}
 void begin(size_t size) override{CHECK(size==buffer.size());buffer=persisted;}
 void read(size_t a,void* data,size_t n) override{CHECK(a+n<=buffer.size());memcpy(data,buffer.data()+a,n);}
 void write(size_t a,const void* data,size_t n) override{CHECK(a+n<=buffer.size());memcpy(buffer.data()+a,data,n);}
 bool commit() override{++writes;if(fail)return false;persisted=buffer;return true;}
};
static MemoryStorage mem;
IStorage& storage(){return mem;}
// Replace only the hardware clock and SNTP callback registration.
extern "C" time_t time(time_t* out) noexcept {
 ++timeReads;
 const time_t value=epochBase+static_cast<time_t>((virtualMs-epochAt)/1000);
 if(out)*out=value;
 return value;
}
void settimeofday_cb(void (*cb)()){syncCallback=cb;}
void configTime(const char*,const char*,const char*){}
static unsigned eventCountFor(EventCode code,EventLevel level){
 unsigned count=0;for(unsigned i=0;i<eventSize();++i)if(eventAt(i).code==code && eventAt(i).level==level)++count;return count;
}
class Encoder final:public IEncoder {
public:
 void setObservationPolicy(ObservationPolicy policy) override{::encoderSetObservationPolicy(policy);}
 bool encoderConnected() override{return ::encoderConnected();}
 bool encoderValid() override{return ::encoderValid();}
 bool encoderHealthy() override{return ::encoderHealthy();}
 bool encoderHourKnown() override{return ::encoderHourKnown();}
 int encoderClockHour() override{return ::encoderClockHour();}
 uint32_t encoderClockPosition() override{return ::encoderClockPosition();}
 bool encoderSetHour(uint8_t h) override{return ::encoderSetHour(h);}
 void encoderCalibrationChanged() override{::encoderCalibrationChanged();}
 int16_t encoderRawPosition() override{return ::encoderRawPosition();}
 int32_t encoderConfirmedAngle() override{return ::encoderConfirmedAngle();}
 int16_t encoderCalibratedPosition() override{return ::encoderCalibratedPosition();}
 int encoderMinutes() override{return ::encoderMinutes();}
 uint8_t address() override{return ::encoderAddressValue();}
 int16_t raw() override{return ::encoderRawValue();}
 uint16_t resolution() override{return ::encoderResolution();}
 const char* type() override{return ::encoderType();}
 const char* magnetState() override{return ::encoderMagnetState();}
};
IEncoder& encoder(){static Encoder e;return e;}
class Motor final:public IMotor {
public:
 MotorState motorState() override{return ::motorState();}
 void motorStop() override{::motorStop();}
 bool motorCommand(const String& a) override{return ::motorCommand(a);}
 const char* motorStateText() override{return ::motorStateText();}
 unsigned long motorWaitRemainingMs() override{return ::motorWaitRemainingMs();}
 bool motorCanForward() override{return ::motorCanForward();}
 bool motorCanReverse() override{return ::motorCanReverse();}
 unsigned long motorRunElapsedMs() override{return ::motorRunElapsedMs();}
 unsigned long motorManualPauseRemainingMs() override{return ::motorManualPauseRemainingMs();}
 bool motorAutoFault() override{return ::motorAutoFault();}
 bool motorResetAutoFault() override{return ::motorResetAutoFault();}
 void motorSetAutoMode(bool b) override{::motorSetAutoMode(b);}
 const char* motorFaultReason() override{return ::motorFaultReason();}
};
IMotor& motor(){static Motor m;return m;}
class Time final:public ITimeProvider {
public:
 bool timeIsValid() override{return ::timeIsValid();}
 bool timeIsFresh() override{return ::timeIsFresh();}
 unsigned long timeSyncAgeSeconds() override{return ::timeSyncAgeSeconds();}
 String timeLocalString() override{return ::timeLocalString();}
 bool localClock(uint32_t& ms,uint8_t& minute) override{
  const auto seconds=static_cast<uint32_t>(time(nullptr)%86400);
  ms=seconds*1000+static_cast<uint32_t>((virtualMs-epochAt)%1000);
  minute=(seconds/60)%60;return true;
 }
 String timeLastSyncString() override{return ::timeLastSyncString();}
};
ITimeProvider& clockTime(){static Time t;return t;}
class Network final:public INetworkStatus {
public:
 bool connected() override{return networkUp;}
 String ip() override{return "192.0.2.1";}
};
INetworkStatus& networkStatus(){static Network n;return n;}
class Calibration final:public ICalibration {
public:
 bool saved() override{return calibrationSavedFor(encoderResolution());}
 uint16_t offset() override{return calibrationOffsetFor(encoderResolution());}
 int16_t signedOffset() override{return calibrationSignedOffsetFor(encoderResolution());}
 bool needed(uint8_t m,int16_t r) override{return calibrationNeededFor(encoderResolution(),m,r);}
 bool save(uint8_t m,int16_t r) override{return calibrationSaveFor(encoderResolution(),m,r);}
 bool timeAllowed(uint8_t& m) override{return calibrationTimeAllowed(m);}
};
ICalibration& calibration(){static Calibration c;return c;}
static void tick(uint32_t ms=25){virtualMs+=ms;nowMs+=ms;timeLoop();encoderLoop(motorState()==MOTOR_STOPPED);motorLoop();controllerLoop();}
static void ticks(unsigned n){while(n--)tick();}
static void hold(unsigned ms){while(ms>=25){tick();ms-=25;}if(ms)tick(ms);}
static bool ok(CommandResult r){return r.code==ResultCode::Ok;}

// Independent known ACE-128 fixture, indexed by physical shaft position.
static const uint8_t codes[128]={
127,63,62,58,56,184,152,24,8,72,73,77,79,15,47,175,
191,159,31,29,28,92,76,12,4,36,164,166,167,135,151,215,
223,207,143,142,14,46,38,6,2,18,82,83,211,195,203,235,
239,231,199,71,7,23,19,3,1,9,41,169,233,225,229,245,
247,243,227,163,131,139,137,129,128,132,148,212,244,240,242,250,
251,249,241,209,193,197,196,192,64,66,74,106,122,120,121,125,
253,252,248,232,224,226,98,96,32,33,37,53,61,60,188,190,
254,126,124,116,112,113,49,48,16,144,146,154,158,30,94,95};
static unsigned rawPos=0;
static void position(unsigned p){rawPos=p%128;Wire.value=codes[rawPos];}
static void syncAt(unsigned h,unsigned m,unsigned s){
 epochBase=1764115200 - (1764115200 % 86400) + h*3600+m*60+s; // fixed synthetic date; TZ=UTC in CI
 epochAt=virtualMs;CHECK(syncCallback);syncCallback();tick();
}
static void checkInvariant(){
 const auto s=controller().snapshot();
 CHECK(s.encoderHealthy==encoderHealthy());
 CHECK(s.clockHourKnown==encoderHourKnown());
 CHECK(s.mode.mode==controller().state().mode);
 CHECK(!s.encoderHealthy || s.encoderValid);
 CHECK(!s.clockHourKnown || (s.encoderValid && s.clockPosition<786432 &&
       s.clockPosition%65536==static_cast<uint32_t>(encoderConfirmedAngle())));
 CHECK(output==LOW || (s.mode.mode=="manual" && s.encoderValid && !s.fault));
 CHECK(!s.fault || output==LOW);
 CHECK(!s.mode.canForward || (s.encoderHealthy && !s.fault));
 CHECK(!s.mode.autoReady || (s.clockHourKnown && s.encoderHealthy && s.ntpRecent && !s.fault));
}
static void startManual(unsigned h=5){
 CHECK(encoderHealthy());
 if(motorAutoFault())CHECK(ok(controller().resetFault()));
 CHECK(ok(controller().setMode("manual")));hold(1000);
 CHECK(ok(controller().setClockHour(h)));checkInvariant();
}
static void boot(unsigned p){
 CHECK(ok(controller().setMode("off")));motorSetup();
 Wire.connected=true;position(p);settingsSetup();calibrationSetup();encoderSetup();timeSetup();controllerSetup();
 hold(100);CHECK(encoderHealthy() && !encoderHourKnown() && output==LOW);
}
static void expectLost(bool moving){
 CHECK(!encoderHourKnown() && controller().state().mode=="off" && output==LOW);
 CHECK(motorAutoFault()==moving);
 if(moving)CHECK(String(motorFaultReason())=="encoder_lost");
}
static void scenario(const char* name){std::cout<<"SCENARIO "<<name<<std::endl;}
int main(){
 setenv("TZ","UTC",1);tzset();
 scenario("S01 boot without NTP, manual allowed, AUTO forbidden");
 boot(0);CHECK(!timeIsFresh() && !controller().state().canAuto);
 startManual();CHECK(!ok(controller().setMode("auto")));CHECK(ok(controller().command("forward")));
 CHECK(ok(controller().command("stop")));hold(1000);
 scenario("S02 synthetic NTP 11:59:50 and independent shaft hour");
 syncAt(11,59,50);CHECK(timeIsFresh() && clockTime().timeLocalString()=="11:59:50");
 CHECK(controller().state().canAuto && !calibrationSaved());
 CHECK(ok(controller().setMode("auto")));hold(1000);CHECK(controller().state().autoReady && output==LOW);
 hold(10000);CHECK(clockTime().timeLocalString()=="12:00:01" && encoderClockHour()==5);
 scenario("S03 twelve-hour physical run at 5.625 seconds per ACE step");
 CHECK(ok(controller().setMode("manual")));hold(1000);CHECK(ok(controller().setClockHour(0)));
 uint32_t expected=encoderClockPosition();
 for(unsigned i=0;i<1536;++i){
   hold(5625);position(rawPos+1);ticks(2);
   expected=(expected+512)%786432;
   CHECK(encoderHealthy() && encoderClockPosition()==expected);checkInvariant();
 }
 CHECK(expected==0 && encoderClockHour()==0);
 scenario("S04 normal speeds 5 and 6 seconds with motor active");
 RuntimeSettings cfg=settingsCurrent();cfg.manualLimitSec=900;cfg.noMotionWarnSec=15;
 CHECK(ok(controller().changeSettings(cfg,false)));CHECK(ok(controller().command("forward")));
 for(unsigned i=0;i<20;++i){hold(i%2?5000:6000);position(rawPos+1);ticks(2);CHECK(output==HIGH);checkInvariant();}
 CHECK(ok(controller().command("stop")));hold(1000);
 scenario("S05 one/two invalid or far valid samples; preserve hour and reject launches");
 for(unsigned count=1;count<=2;++count){
  for(uint8_t bad:{uint8_t(255),codes[(rawPos+20)%128]}){
   const auto c=encoderClockPosition();Wire.value=bad;ticks(count);
   CHECK(encoderValid() && !encoderHealthy() && encoderClockPosition()==c);
   CHECK(!ok(controller().command("forward")) && !ok(controller().setMode("auto")));
   position(rawPos);ticks(2);CHECK(encoderHealthy() && encoderClockPosition()==c);checkInvariant();
  }
 }
 scenario("S06 reverse jitter across 12-hour boundary, repeated returns");
 boot(127);syncAt(12,0,0);startManual(11);hold(6000);position(0);ticks(2);
 CHECK(encoderClockPosition()==0);
 for(int i=0;i<40;++i){position(127);tick();CHECK(encoderClockPosition()==0 && !encoderHealthy());
 position(0);tick();CHECK(encoderHealthy() && encoderClockPosition()==0);checkInvariant();}
 scenario("S07 long invalid while moving, exact timeout and latch");
 CHECK(ok(controller().command("forward")));Wire.value=255;tick();ticks(19);
 CHECK(encoderValid() && encoderHourKnown() && output==HIGH);
 tick();expectLost(true);CHECK(encoderConnected() && !encoderValid());
 CHECK(!ok(controller().resetFault()));position(0);ticks(2);
 CHECK(encoderHealthy() && motorAutoFault() && !encoderHourKnown());
 const auto starts=highWrites;CHECK(ok(controller().resetFault()));CHECK(highWrites==starts && output==LOW);
 scenario("S08 changing far/invalid/reverse/forward candidates never extend deadline");
 startManual();hold(10000);CHECK(ok(controller().command("forward")));
 for(unsigned i=0;i<20;++i){Wire.value=(i%4==0?codes[1]:i%4==1?codes[127]:i%4==2?255:codes[40]);tick();}
 CHECK(encoderValid() && output==HIGH);
 Wire.value=255;tick();expectLost(true);position(0);ticks(2);CHECK(ok(controller().resetFault()));
 scenario("S09 I2C failure stops immediately; restoration does not clear latch");
 startManual();CHECK(ok(controller().command("forward")));Wire.connected=false;tick();expectLost(true);
 CHECK(!encoderConnected());Wire.connected=true;hold(4975);CHECK(!encoderConnected());hold(100);
 CHECK(encoderHealthy() && motorAutoFault() && !encoderHourKnown());CHECK(ok(controller().resetFault()));
 scenario("S10 replay reported field log: large reverse, far forward, invalid 216");
 boot(113); // reported initial raw position inferred from the logged offset
 startManual();Wire.value=122;hold(600);expectLost(false);
 CHECK(encoderHealthy() && !encoderHourKnown()); // new baseline
 startManual();Wire.value=120;ticks(2);CHECK(encoderHealthy());
 Wire.value=248;hold(600);expectLost(false);
 startManual();Wire.value=216;hold(600);expectLost(false);
 position(7);ticks(2);CHECK(encoderHealthy() && !encoderHourKnown());
 scenario("S11 motion stops: confirmed steps reset no-motion timer; jitter does not");
 startManual();cfg=settingsCurrent();cfg.noMotionWarnSec=15;cfg.manualLimitSec=60;
 CHECK(ok(controller().changeSettings(cfg,false)));CHECK(ok(controller().command("forward")));
 for(int i=0;i<4;++i){hold(5600);position(rawPos+1);ticks(2);CHECK(output==HIGH);}
 hold(14975);CHECK(output==HIGH);tick();CHECK(output==LOW && String(motorFaultReason())=="no_motion");
 CHECK(ok(controller().resetFault()));
 scenario("S12 manual limit, pause snapshot, OFF and no spontaneous restart");
 startManual();cfg=settingsCurrent();cfg.manualLimitSec=2;cfg.manualPauseSec=5;cfg.noMotionWarnSec=60;
 CHECK(ok(controller().changeSettings(cfg,false)));CHECK(ok(controller().command("forward")));hold(1975);CHECK(output==HIGH);tick();
 CHECK(output==LOW && motorManualPauseRemainingMs()==5000);
 hold(1000);CHECK(!ok(controller().command("forward")) && !ok(controller().setMode("auto")));
 cfg.manualPauseSec=1;CHECK(ok(controller().changeSettings(cfg,false)));CHECK(motorManualPauseRemainingMs()==4000);
 CHECK(ok(controller().setMode("off")));hold(4000);CHECK(output==LOW && !motorManualPauseRemainingMs());
 scenario("S13 real time manager: stale threshold, clock jump, resync and Wi-Fi loss");
 startManual();cfg=settingsCurrent();cfg.ntpStaleSec=60;CHECK(ok(controller().changeSettings(cfg,false)));
 syncAt(8,30,0);CHECK(ok(controller().setMode("auto")));hold(1000);
 networkUp=false;hold(58950);CHECK(timeIsFresh());hold(50);CHECK(!timeIsFresh() && !controller().state().autoReady && output==LOW);
 CHECK(encoderHourKnown());CHECK(ok(controller().setMode("manual")));hold(1000);
 CHECK(ok(controller().command("forward")));CHECK(ok(controller().command("stop")));hold(1000);
 networkUp=true;syncAt(7,0,0);CHECK(timeIsFresh() && timeSyncAgeSeconds()==0 && encoderHourKnown() && output==LOW);
 scenario("S14 real calibration, guard boundary, EEPROM commit rollback, restart");
 boot(10);syncAt(9,15,50);CHECK(!ok(controller().calibrate()));
 syncAt(9,15,0);startManual();const auto oldOffset=calibrationOffset();
 mem.fail=true;CHECK(!ok(controller().calibrate()) && calibrationOffset()==oldOffset && encoderHourKnown());
 mem.fail=false;CHECK(ok(controller().calibrate()) && calibrationSaved() && !encoderHourKnown());
 CHECK(encoderMinutes()==15);const unsigned commits=mem.writes;
 CHECK(!ok(controller().calibrate()) && mem.writes==commits);
 const auto saved=calibrationOffset();cfg=settingsCurrent();cfg.ntpStaleSec=7200;
 CHECK(ok(controller().changeSettings(cfg,true)));cfg.ntpStaleSec=3600;CHECK(ok(controller().changeSettings(cfg,false)));
 boot(10);CHECK(calibrationSaved() && calibrationOffset()==saved && settingsCurrent().ntpStaleSec==7200 && !encoderHourKnown());
 scenario("S15 stable samples 2..5 and poll limits");
 for(unsigned n=2;n<=5;++n){
  cfg=settingsCurrent();cfg.encoderStableSamples=n;cfg.encoderPollMs=100;CHECK(ok(controller().changeSettings(cfg,false)));
  hold(1000);startManual();hold(6000);const auto c=encoderClockPosition();
  position(rawPos+1);hold(n*100);CHECK(encoderHealthy() && encoderClockPosition()==(c+512)%786432);checkInvariant();
  CHECK(ok(controller().setMode("off")));
 }
 scenario("S16 delayed poll loses continuity, no motion restart");
 cfg=settingsCurrent();cfg.encoderPollMs=25;cfg.encoderStableSamples=2;CHECK(ok(controller().changeSettings(cfg,false)));hold(1000);startManual();
 CHECK(ok(controller().command("forward")));tick(500);expectLost(true);
 std::cout<<"All 16 virtual system scenarios passed"<<std::endl;
 scenario("S17 stopped ACE, identical angle after bounded poll gaps, preserve hour");
 boot(58);syncAt(16,16,0);startManual(4);
 const uint32_t idlePosition=encoderClockPosition();
 for(unsigned gap:{500U,1500U,4999U}){
   tick(gap);
   CHECK(encoderValid() && encoderHourKnown() && encoderClockPosition()==idlePosition);
   CHECK(!encoderHealthy() && !ok(controller().command("forward")) && !ok(controller().setMode("auto")));
   ticks(settingsCurrent().encoderStableSamples-1);
   CHECK(encoderHealthy() && encoderClockPosition()==idlePosition && controller().state().mode=="manual");
   CHECK(output==LOW);checkInvariant();
 }
 scenario("S18 stopped gap at hard limit, changed angle, invalid sample, pending anomaly");
 tick(5000);expectLost(false);ticks(2);startManual(4);
 position(rawPos+1);tick(1000);expectLost(false);ticks(2);startManual(4);
 Wire.value=255;tick(1000);expectLost(false);position(rawPos);ticks(2);startManual(4);
 Wire.value=255;tick();CHECK(!encoderHealthy());position(rawPos);tick(1000);expectLost(false);
 ticks(2);startManual(4);
 scenario("S19 new observation changes while gap confirmation pending");
 tick(1000);CHECK(encoderHourKnown() && !encoderHealthy());position(rawPos+1);tick();expectLost(false);
 ticks(2);startManual(4);
 scenario("S20 gap with stopped motor followed by I2C failure");
 tick(1000);CHECK(encoderHourKnown() && !encoderHealthy());Wire.connected=false;tick();expectLost(false);
 CHECK(!encoderConnected());Wire.connected=true;hold(5100);CHECK(encoderHealthy() && !encoderHourKnown());
 std::cout<<"All 4 stopped poll gap regressions passed"<<std::endl;
 scenario("S21 set actual hour in OFF and MANUAL, not AUTO or moving");
 CHECK(controller().state().mode=="off" && controller().state().canSetClockHour);
 CHECK(ok(controller().setClockHour(4)) && encoderClockHour()==4 && output==LOW);
 CHECK(controller().state().mode=="off" && !ok(controller().setClockHour(12)));
 syncAt(8,0,0);CHECK(ok(controller().setMode("auto")));hold(1000);
 CHECK(!controller().state().canSetClockHour && !ok(controller().setClockHour(3)) && encoderClockHour()==4);
 CHECK(ok(controller().setMode("manual")));CHECK(!controller().state().canSetClockHour && !ok(controller().setClockHour(3)));hold(1000);
 CHECK(ok(controller().setClockHour(3)) && encoderClockHour()==3);
 CHECK(ok(controller().command("forward")));CHECK(!controller().state().canSetClockHour && !ok(controller().setClockHour(2)));
 CHECK(ok(controller().setMode("off")));CHECK(!controller().state().canSetClockHour);hold(1000);
 CHECK(controller().state().canSetClockHour && ok(controller().setClockHour(2)) && output==LOW);
 Wire.value=255;tick();CHECK(!controller().state().canSetClockHour && !ok(controller().setClockHour(1)));
 position(rawPos);ticks(2);CHECK(encoderHealthy() && encoderClockHour()==2);


 scenario("S22 OFF free mechanical adjustment, keep validation and invalidate only hour on reverse/fast motion");
 boot(10);CHECK(ok(controller().setClockHour(4)));
 const uint32_t offStart=encoderClockPosition();
 position(9);tick();CHECK(!encoderHealthy() && encoderClockPosition()==offStart);
 position(10);ticks(2);CHECK(encoderHealthy() && encoderClockPosition()==offStart);
 position(9);ticks(2);CHECK(encoderHealthy() && encoderRawPosition()==9 && !encoderHourKnown() && output==LOW);
 position(60);ticks(2);CHECK(encoderHealthy() && encoderRawPosition()==60 && !encoderHourKnown());
 CHECK(ok(controller().setClockHour(4)));hold(6000);const auto offForward=encoderClockPosition();
 position(61);ticks(2);CHECK(encoderHealthy() && encoderClockPosition()==(offForward+512)%786432);
 position(80);ticks(2);CHECK(encoderHealthy() && encoderRawPosition()==80 && !encoderHourKnown());
 CHECK(!ok(controller().setMode("auto")));CHECK(ok(controller().setClockHour(11)));
 const auto handoff=encoderClockPosition();syncAt(12,0,0);
 CHECK(ok(controller().setMode("auto")));hold(1000);
 CHECK(controller().state().autoReady && encoderClockPosition()==handoff && output==LOW);
 CHECK(ok(controller().setMode("manual")));hold(1000);
 position(79);hold(525);expectLost(false);ticks(2);
 CHECK(encoderHealthy() && encoderRawPosition()==79 && !encoderHourKnown());
 CHECK(ok(controller().setClockHour(3)));Wire.value=255;tick();
 CHECK(!encoderHealthy() && encoderHourKnown());ticks(20);
 CHECK(!encoderValid() && !encoderHourKnown());position(79);ticks(2);CHECK(encoderHealthy());
 CHECK(ok(controller().setClockHour(3)));Wire.connected=false;tick();expectLost(false);
 Wire.connected=true;hold(5100);CHECK(encoderHealthy() && !encoderHourKnown());
 scenario("S23 OFF ordinary forward wrap preserves 12-hour coordinate");
 position((127+128-calibrationOffset())%128);ticks(2);
 CHECK(encoderHealthy() && encoderCalibratedPosition()==127);
 CHECK(ok(controller().setClockHour(11)));hold(6000);position(rawPos+1);ticks(2);
 CHECK(encoderHealthy() && encoderHourKnown() && encoderClockPosition()==0);
 CHECK(ok(controller().setMode("manual")));hold(1000);
 CHECK(encoderHourKnown() && encoderClockPosition()==0 && output==LOW);
 scenario("S24 hour loss event severity, once per loss, real event logger");
 boot(10);
 const auto lost=EventCode::CLOCK_HOUR_LOST,reset=EventCode::CLOCK_HOUR_RESET;
 const auto critical=EventLevel::Critical,warning=EventLevel::Warning;
 CHECK(String(eventCodeText(lost))=="CLOCK_HOUR_LOST" && String(eventLevelText(critical))=="critical");
 CHECK(String(eventCodeText(reset))=="CLOCK_HOUR_RESET" && String(eventLevelText(warning))=="warning");
 CHECK(eventCountFor(lost,critical)==0 && eventCountFor(reset,warning)==0);
 CHECK(ok(controller().setClockHour(4)));
 position(9);tick();position(10);ticks(2);
 CHECK(encoderHourKnown() && eventCountFor(lost,critical)==0 && eventCountFor(reset,warning)==0);
 position(9);ticks(2);
 CHECK(!encoderHourKnown() && encoderHealthy() && eventCountFor(reset,warning)==1 && eventCountFor(lost,critical)==0);
 position(8);ticks(2);hold(1000);CHECK(eventCountFor(reset,warning)==1);
 startManual(4);eventReset();position(7);tick();
 CHECK(encoderHourKnown() && eventSize()==0);hold(500);expectLost(false);
 CHECK(eventCountFor(lost,critical)==1 && eventCountFor(reset,warning)==0);
 hold(1000);CHECK(encoderHealthy() && eventCountFor(lost,critical)==1 && !motorAutoFault());
 startManual(4);syncAt(12,0,0);CHECK(ok(controller().setMode("auto")));hold(1000);eventReset();
 position(6);hold(525);expectLost(false);CHECK(eventCountFor(lost,critical)==1);hold(1000);
 CHECK(eventCountFor(lost,critical)==1);
 startManual(4);CHECK(ok(controller().command("forward")));eventReset();Wire.value=255;hold(525);expectLost(true);
 CHECK(eventCountFor(lost,critical)==1 && eventCountFor(EventCode::ENCODER_LOST,critical)==1);
 position(6);ticks(2);CHECK(ok(controller().resetFault()));CHECK(ok(controller().setClockHour(4)));eventReset();
 Wire.connected=false;tick();expectLost(false);CHECK(eventCountFor(lost,critical)==1);
 Wire.connected=true;hold(5100);CHECK(encoderHealthy() && eventCountFor(lost,critical)==1);
 CHECK(ok(controller().setClockHour(4)));eventReset();cfg=settingsCurrent();cfg.encoderStableSamples=3;
 CHECK(ok(controller().changeSettings(cfg,false)));hold(100);
 CHECK(!encoderHourKnown() && eventCountFor(reset,warning)==1 && eventCountFor(lost,critical)==0);
 syncAt(12,30,0);CHECK(ok(controller().setClockHour(4)));eventReset();
 CHECK(ok(controller().calibrate()));CHECK(!encoderHourKnown() && eventCountFor(lost,critical)==0);
 scenario("S25 event revision tracks every append and reset even when buffer full");
 const uint32_t revisionBeforeReset=eventRevision();eventReset();
 CHECK(eventRevision()==revisionBeforeReset+1 && eventSize()==0);
 for(unsigned i=0;i<MAX_LOG_ENTRIES+3;++i){
   const uint32_t before=eventRevision();eventAdd("Same message");
   CHECK(eventRevision()==before+1 && eventSize()==std::min(i+1,unsigned(MAX_LOG_ENTRIES)));
 }
 const uint32_t fullRevision=eventRevision();eventReset();
 CHECK(eventRevision()==fullRevision+1 && eventSize()==0);
 scenario("S26 observation policy handoff preserves hour and blocks early motion");
 boot(10);CHECK(ok(controller().setClockHour(4)));const uint32_t beforePolicy=encoderClockPosition();
 CHECK(ok(controller().setMode("manual")));
 CHECK(!encoderHealthy() && !controller().state().canForward && output==LOW);
 CHECK(!ok(controller().command("forward")));
 tick();CHECK(encoderHealthy() && encoderClockPosition()==beforePolicy);
 hold(1000);CHECK(controller().state().canForward);
 CHECK(ok(controller().setMode("off")));CHECK(encoderHealthy() && encoderClockPosition()==beforePolicy);
 hold(100);syncAt(12,0,0);
 CHECK(ok(controller().setMode("auto")));CHECK(!encoderHealthy() && !controller().state().autoReady);
 hold(1000);CHECK(encoderHealthy() && controller().state().autoReady && encoderClockPosition()==beforePolicy && output==LOW);
 CHECK(ok(controller().setMode("off")));CHECK(encoderHealthy());
 position(9);ticks(2);CHECK(encoderHealthy() && !encoderHourKnown() && output==LOW);
 scenario("S27 NTP background throttling, immediate sync and exact freshness");
 boot(10);cfg=settingsCurrent();cfg.ntpStaleSec=60;CHECK(ok(controller().changeSettings(cfg,false)));
 syncAt(12,0,0);const auto readsBefore=timeReads;
 for(unsigned i=0;i<100;++i)CHECK(timeLoop()==TIME_EVENT_NONE);
 CHECK(timeReads==readsBefore);
 // Callback is consumed immediately even inside the background interval.
 syncCallback();CHECK(timeLoop()==TIME_EVENT_NONE);CHECK(timeReads>readsBefore && timeSyncAgeSeconds()==0);
 // Advance only the virtual clock: no background work between these checks.
 virtualMs+=59999;nowMs+=59999;CHECK(timeIsFresh());
 virtualMs+=1;nowMs+=1;CHECK(!timeIsFresh());CHECK(timeLoop()==TIME_EVENT_STALE);
 CHECK(timeLoop()==TIME_EVENT_NONE);
 syncCallback();CHECK(timeLoop()==TIME_EVENT_RESTORED && timeIsFresh());
 // Freshness uses unsigned elapsed time across millis wrap, independently of polling.
 nowMs=UINT32_MAX-500;timeSetup();syncCallback();CHECK(timeLoop()==TIME_EVENT_FIRST_SYNC);
 virtualMs+=1000;nowMs+=1000;CHECK(timeSyncAgeSeconds()==1 && timeIsFresh());
 CHECK(timeLoop()==TIME_EVENT_NONE && timeSyncAgeSeconds()==1);
 boot(10);
 scenario("M01 AS5600 discovery, 12-bit values and 12-hour wrap");
 CHECK(ok(controller().setMode("off")));motorSetup();Wire.connected=false;Wire.asConnected=true;
 Wire.status=0x20;Wire.angle=4093;settingsSetup();calibrationSetup();encoderSetup();timeSetup();controllerSetup();hold(100);
 CHECK(encoderHealthy() && encoderResolution()==4096 && encoderRawValue()==4093);
 startManual(11);hold(1000);Wire.angle=0;hold(200);CHECK(encoderClockPosition()==0);
 scenario("M02 stationary magnet jitter does not advance");
 for(int i=0;i<40;++i){Wire.angle=i%2?4095:1;tick();CHECK(encoderHealthy() && encoderClockPosition()==0);}
 scenario("M03 sustained realistic forward movement and no-motion protection");
 cfg=settingsCurrent();cfg.noMotionWarnSec=2;cfg.manualLimitSec=60;CHECK(ok(controller().changeSettings(cfg,false)));
 CHECK(ok(controller().command("forward")));
 for(unsigned i=1;i<=40;++i){Wire.angle=i;hold(175);CHECK(encoderValid() && output==HIGH);checkInvariant();}
 scenario("M04 magnet missing, weak, strong and recovery");
 Wire.status=0;hold(600);expectLost(true);
 Wire.status=0x20;hold(100);CHECK(encoderHealthy() && motorAutoFault());CHECK(ok(controller().resetFault()));
 for(uint8_t status:{uint8_t(0x30),uint8_t(0x28)}){startManual();Wire.status=status;hold(600);expectLost(false);Wire.status=0x20;hold(100);}
 scenario("M05 independent AS calibration and no OTP writes");
 syncAt(9,15,0);startManual();CHECK(ok(controller().calibrate()));CHECK(calibrationSavedFor(4096)&&calibrationSavedFor(128));
 CHECK(encoderMinutes()==15 && !encoderHourKnown() && Wire.configWrites==0);
 scenario("M06 both sensors conflict on boot; no motor");
 CHECK(ok(controller().setMode("off")));motorSetup();Wire.connected=true;encoderSetup();controllerSetup();hold(100);
 CHECK(!encoderValid() && String(encoderType())=="conflict" && !ok(controller().setMode("manual")) && output==LOW);
 std::cout<<"All 6 AS5600 scenarios passed"<<std::endl;
}
