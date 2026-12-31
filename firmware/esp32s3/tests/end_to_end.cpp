#include "check.hpp"
#include "luch/controller.hpp"
#include "luch/plant.hpp"
#include <algorithm>
#include <cstdio>

using namespace luch;
static long distance(Ms a, Ms b) {
    return long((a%cfg::cycleMs + cfg::cycleMs*3/2 - b%cfg::cycleMs)%cfg::cycleMs) - long(cfg::cycleMs/2);
}
// Independent physical truth, no reading logical time from the controller to advance the plant.
static void day(unsigned speed, int poll, int stable, bool jitter, unsigned step=2, unsigned policy=0) {
    const Ms start = cfg::cycleMs - 43000;
    Plant motor(start,speed);
    Controller c;
    Settings settings;
    settings.encoderStableSamples=stable;
    settings.encoderPollMs=poll;
    settings.autoStepMin=step;
    settings.correctionPolicy=policy;
    CHECK(c.apply(settings));
    std::uint32_t random = 127;
    Ms lastStart=0, lastStop=0, fixed=0;
    long worst=0, lead=0, maxLag=0, requested=0;
    int stops=0, wraps=0;
    const Ms initialTime=start+(step==1?30000:73000);
    for (Ms ms=0;ms<=24*cfg::hourMs;ms+=cfg::controlMs) {
        const bool running=c.running();
        const auto before=motor.dialMs();
        motor.advance(cfg::controlMs,running);
        wraps+=motor.dialMs()<before;
        if (!running && lastStop) CHECK(motor.dialMs()==fixed);
        const auto time=initialTime+ms;
        random=random*1664525u+1013904223u;
        int noise=jitter && ms>1000 ? int((random>>16)%3)-1 : 0;
        if (ms==4000 && Ms(poll*stable) < cfg::anomalyMs) noise=300;
        const Sample s{ms,motor.raw(noise),cfg::magnetGood,true};
        const Reference ref{time,ms};
        c.tick(ms,ms%poll==0?&s:nullptr,ms%cfg::hourMs==0?&ref:nullptr);
        if (ms==500) CHECK(c.hour(11) && c.setMode(Mode::Auto));
        CHECK(c.fault()==Fault::None);
        if (ms>=500) {
            CHECK(c.mode()==Mode::Auto && c.sensor().known());
            const auto estimated=Ms(c.sensor().position())*cfg::hourMs/cfg::turn;
            CHECK(std::abs(distance(motor.dialMs(),estimated))<6500);
        }
        const auto error=distance(time,motor.dialMs());
        maxLag=std::max(maxLag,error);
        if (c.running() && !running) {
            CHECK(!lastStart || ms-lastStart>=settings.autoStepMin*cfg::minuteMs);
            lastStart=ms;
            requested=c.runLead();
            CHECK(requested==long(policy*24500*step));
        }
        if (!c.running() && running) {
            CHECK(ms>lastStart && ms-lastStart<step*55000);
            ++stops;
            fixed=motor.dialMs();
            lastStop=ms;
            worst=std::max(worst,std::abs(error+requested));
            lead=std::max(lead,-error);
        }
    }
    std::printf("24h policy=%u drive=%u poll=%d stable=%d jitter=%d stops=%d wraps=%d worst_stop_ms=%ld max_lead_ms=%ld max_lag_ms=%ld\n",
                policy,speed,poll,stable,jitter,stops,wraps,worst,lead,maxLag);
    CHECK(wraps==2 && stops==int(1440/step) && worst<6500 && maxLag<long(55000*step));
}
int main() {
    day(11000,25,2,true);
    day(12000,25,2,false);
    day(13000,25,2,true);
    day(11750,5,3,false);
    day(12500,100,5,false);
    day(12000,25,2,false,1);
    day(11000,25,2,true,2,1);
    day(13000,25,2,true,2,1);
    day(12000,25,2,false,1,1);
    day(12000,25,2,false,10,1);
}
