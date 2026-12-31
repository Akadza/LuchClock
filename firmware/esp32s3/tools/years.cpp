// Ten calendar years (2027..2036). Two independent experiments: exact deterministic
// Controller cycles, and a continuous event model with non-repeating disturbances.
#include "check.hpp"
#include "luch/controller.hpp"
#include "luch/correction.hpp"
#include "luch/plant.hpp"
#include <algorithm>
#include <array>
#include <cmath>
#include <map>
#include <tuple>
#include <vector>
using namespace luch;
namespace {
constexpr Ms period=120000, poll=25, horizon=3653*24*cfg::hourMs;
constexpr unsigned cycles=horizon/period;
constexpr std::array<unsigned,4> drives{11000,12000,12500,13000};
constexpr double nominal=correction::halfSpan(2,cfg::nominalDriveMsPerMinute);
constexpr double robust=correction::halfSpan(2,cfg::fastDriveMsPerMinute);
struct Stroke {
    double lag, speed, on;
    double at(double t) const { return lag+t-std::min(t,on)*speed; }
};
using Four=std::array<Stroke,4>;
struct Stats {
    double area=0, absArea=0, square=0, peak=0, spread=0, duty=0, time=0;
    void line(double x,double y,double dt) {
        area+=dt*(x+y)/2;
        square+=dt*(x*x+x*y+y*y)/3;
        absArea+=dt*(x*y<0 ? (x*x+y*y)/std::abs(y-x) : std::abs(x)+std::abs(y))/2;
        peak=std::max({peak,std::abs(x),std::abs(y)});
        time+=dt;
    }
    void add(const Four& clocks) {
        auto compare=[&](double t) {
            double lo=clocks[0].at(t), hi=lo;
            for (const auto& c:clocks) {
                const double x=c.at(t);
                lo=std::min(lo,x);
                hi=std::max(hi,x);
            }
            spread=std::max(spread,hi-lo);
        };
        compare(0);
        for (const auto& c:clocks) {
            CHECK(c.on>0 && c.on<period-cfg::cooldownMs);
            const double stop=c.at(c.on);
            line(c.lag,stop,c.on);
            line(stop,c.at(period),period-c.on);
            duty+=c.on;
            compare(c.on);
        }
        compare(period);
    }
    void report(const char* label) const {
        CHECK(time==double(horizon)*4);
        std::printf("%-14s mean=%7.3f MAE=%7.3f RMS=%7.3f peak=%7.3f spread=%7.3f on=%.5f%%\n",
            label,area/time/1000,absArea/time/1000,std::sqrt(square/time)/1000,
            peak/1000,spread/1000,100*duty/time);
    }
};
struct Trace {
    std::vector<Stroke> runs;
    unsigned first=0, count=0;
    Stroke operator[](unsigned i) const {
        return runs[i<first ? i : first+(i-first)%count];
    }
};
// Start key after a long, clean stop: no pending sensor sample, movement
// credit saturated, transition/cooldown expired, progress + next deadlines reset.
// The journal never feeds back into the regulator. Verify another complete period.
Trace record(unsigned drive,unsigned policy,Ms phase=0) {
    constexpr Ms arm=500, start=arm+cfg::transitionMs;
    const Ms initial=cfg::cycleMs-48000-phase;
    Plant motor(initial,drive);
    Record nv;
    nv.settings.correctionPolicy=policy;
    nv.settings.driveMsPerMinute=drive;
    Controller c(nv);
    CHECK(nv.settings.encoderPollMs==poll && nv.settings.autoStepMin*cfg::minuteMs==period);
    using Key=std::tuple<Ms,Ms,unsigned,Ms,Ms>;
    std::map<Key,unsigned> seen;
    Trace trace;
    Ms lastStop=0;
    for (Ms ms=0;ms<14*24*cfg::hourMs;ms+=cfg::controlMs) {
        const auto now=cfg::cycleMs-start+ms-phase;
        const bool ran=c.running();
        motor.advance(cfg::controlMs,ran);
        const Sample s{ms,motor.raw(),cfg::magnetGood,true};
        const Reference ref{now,ms};
        c.tick(ms,ms%poll==0?&s:nullptr,ms%cfg::hourMs==0?&ref:nullptr);
        if (ms==arm) CHECK(c.hour(11) && c.setMode(Mode::Auto));
        CHECK(c.fault()==Fault::None);
        if (ms>=arm) CHECK(c.mode()==Mode::Auto && c.sensor().known() && c.fresh());
        if (ran && !c.running()) {
            lastStop=ms;
            trace.runs.back().on=(ms-start)%period;
            CHECK(trace.runs.back().on>0);
        }
        if (ms<start) continue;
        CHECK((!ran && c.running())==((ms-start)%period==0));
        if (ran || !c.running()) continue;
        const unsigned n=(ms-start)/period;
        const auto key=Key{now%cfg::cycleMs,motor.phase(),c.sensor().position(),c.syncAge(),c.runLead()};
        CHECK(c.healthy() && c.runtime()==0 && c.sensor().last().at==ms);
        if (n) {
            CHECK(ms-lastStop>10000);
            auto it=seen.emplace(key,n);
            if (!it.second && !trace.count) {
                trace.first=it.first->second;
                trace.count=n-trace.first;
            }
            if (trace.count && n==trace.first+2*trace.count) {
                CHECK(it.first->second==trace.first);
                for (unsigned i=trace.first;i<trace.first+trace.count;++i) {
                    const auto a=trace.runs[i], b=trace.runs[i+trace.count];
                    CHECK(a.lag==b.lag && a.on==b.on);
                }
                std::printf("D=%u transient=%u repeat=%u verified=%u\n",drive,trace.first,trace.count,n);
                return trace;
            }
        }
        const Ms full=cfg::cycleMs*drive;
        const auto delta=((now%cfg::cycleMs)*drive+full+full/2-motor.phase())%full;
        const double lag=(double(delta)-full/2)/drive;
        CHECK(std::abs(lag)<110000);
        if (n) CHECK(std::abs(trace.runs.back().at(period)-lag)<0.001);
        trace.runs.push_back({lag,60000./drive,0});
    }
    CHECK(false);
    return {};
}
Stats real(unsigned policy) {
    std::array<Trace,4> trace;
    for (unsigned i=0;i<4;i++) trace[i]=record(drives[i],policy);
    Stats stats;
    for (unsigned n=0;n<cycles;++n) {
        Four f;
        for (unsigned i=0;i<4;++i) f[i]=trace[i][n];
        stats.add(f);
    }
    stats.report(policy?"S3 robust":"S3 current");
    return stats;
}
// A common wall clock. Board i started phase[i] before the first reference
// boundary. Inspect every slope break, including a stop spanning that boundary.
double separation(const char* label, const std::array<Ms,4>& phase,unsigned policy=1) {
    std::array<Trace,4> trace;
    for (unsigned i=0;i<4;i++) trace[i]=record(drives[i],policy,phase[i]);
    Stats stats;
    for (unsigned n=0;n<cycles;++n) {
        Four current,next;
        for (unsigned i=0;i<4;++i) {
            current[i]=trace[i][n];
            next[i]=trace[i][n+1];
            auto part=[&](Stroke c,double a,double b) {
                const double boundary=std::clamp(c.on,a,b);
                stats.line(c.at(a),c.at(boundary),boundary-a);
                stats.line(c.at(boundary),c.at(b),b-boundary);
                stats.duty+=boundary-a;
            };
            part(current[i],phase[i],period);
            part(next[i],0,phase[i]);
        }
        auto endpoint=[&](double t) {
            if (t<0 || t>period) return;
            double lo=1e9, hi=-1e9;
            for (unsigned j=0;j<4;++j) {
                const double u=t+phase[j];
                const double e=u<period ? current[j].at(u) : next[j].at(u-period);
                lo=std::min(e,lo);
                hi=std::max(e,hi);
            }
            stats.spread=std::max(stats.spread,hi-lo);
        };
        endpoint(0);
        endpoint(period);
        for (unsigned i=0;i<4;++i) {
            endpoint(current[i].on-phase[i]);
            endpoint(period-phase[i]);
            endpoint(period-phase[i]+next[i].on);
        }
    }
    stats.report(label);
    return stats.spread;
}
// For arbitrary switching D and |b|<=B, x=e+L contracts into [lo,hi].
// Solve the two limiting affine equations as rationals (units ms).
constexpr double B=1500, aFast=11./49, aSlow=13./47;
constexpr double high=(period*(1-aFast)+(1+2*aFast+aFast*aSlow)*B)/(1-aFast*aSlow);
constexpr double low=period-aSlow*high-(1+aSlow)*B;
constexpr double switched=(high-B)/2;
static_assert(low>0 && low<48000+switched && high>48000+switched);
enum Pick { Current, Quarter, Center, Robust, Switched, Previous, Oracle };
Stats stress(Pick choice,const char* label) {
    std::uint32_t seed=0x5eed1234;
    auto random=[&](unsigned range) {
        seed=1664525u*seed+1013904223u;
        return (seed>>8)%range;
    };
    Stats stats;
    Four clocks{};
    std::array<double,4> prev{};
    prev.fill(nominal);
    for (auto& c:clocks) c.lag=48000;
    for (unsigned n=0;n<cycles;++n) {
        for (unsigned i=0;i<4;++i) {
            auto& c=clocks[i];
            const unsigned drive=11000+random(2001);
            const double ideal=correction::halfSpan(2,drive);
            const double targets[]={0,nominal/2,nominal,robust,switched,prev[i],ideal};
            // Independent, bounded stop perturbation [-1.5,+1.5] s.
            const double b=int(random(2*unsigned(B)+1))-B;
            c.speed=60000./drive;
            CHECK(c.lag>=cfg::minStartErrorMs && c.lag<cfg::maxCorrectionMs);
            c.on=(c.lag+targets[choice]+b)/(c.speed-1);
            prev[i]=ideal;
        }
        stats.add(clocks);
        for (auto& c:clocks) c.lag=c.at(period);
    }
    stats.report(label);
    return stats;
}
}
int main() {
    std::printf("2027..2036, T=%llu ms, starts per dial=%u, four dials=%u, errors in seconds\n",
                static_cast<unsigned long long>(period),cycles,cycles*4);
    const auto old=real(0), centered=real(1);
    CHECK(centered.peak<54000 && centered.peak<old.peak*0.56 && centered.square<old.square*0.3);
    CHECK(std::abs(centered.duty-old.duty)<60000);
    const auto offset=separation("quarters",{0,30000,60000,90000});
    const auto mid=separation("midpoints",{11000,12000,12500,13000});
    const auto calibrated=separation("calibrated",{11000,12000,12500,13000},2);
    CHECK(offset>centered.spread && mid<centered.spread && calibrated<mid);
    const auto a=stress(Current,"current");
    stress(Quarter,"quarter");
    const auto b=stress(Center,"nominal");
    const auto r=stress(Robust,"minimax");
    const auto switchedStats=stress(Switched,"switched");
    CHECK(switchedStats.peak<=switched+B+0.001);
    CHECK(r.peak<=high-robust+0.001);
    stress(Previous,"previous D");
    stress(Oracle,"known D");
    CHECK(r.peak<a.peak && r.peak<b.peak && b.square<a.square);
}
