#include "check.hpp"
#include "luch/virtual.hpp"
#include <random>
#include <cstdio>

using namespace luch;
// Deterministic stress sequence. Frequencies are test inputs, not failure probabilities.
int main() {
    unsigned starts=0, faults=0;
    constexpr unsigned seeds=64, steps=80000;
    for (unsigned seed=1;seed<=seeds;++seed) {
        std::mt19937 g(seed);
        Controller c;
        const auto initial=g()%cfg::cycleMs;
        const auto speed=11000+g()%2001;
        Virtual plant(initial,speed);
        Ms t=0;
        for (unsigned i=0;i<steps;++i) {
            unsigned k=g()%4096;
            t+=k<2 ? cfg::gapMs : cfg::controlMs;
            if (k==3) plant.motor.jammed=!plant.motor.jammed;
            if (k==4) plant.link=false;
            if (k==5) plant.link=true;
            const auto prior=plant.motor.dialMs();
            const auto moving=c.running();
            Sample sample{};
            const bool got=plant.poll(sample,c,t);
            if (!moving) CHECK(prior==plant.motor.dialMs());
            if (got && g()%100==0) sample.status=0;
            Reference ref{t+cfg::minuteMs,t};
            c.tick(t,got?&sample:nullptr,(i==0 || k==10)?&ref:nullptr);
            if (k<18) c.setMode(Mode::Off);
            else if (k<24) c.setMode(Mode::Manual);
            else if (k<30) c.setMode(Mode::Auto);
            else if (k<45) c.forward();
            else if (k<58) c.stop();
            else if (k<68) c.resetFault();
            else if (k<86) c.hour((plant.motor.dialMs()/cfg::hourMs)%12);
            if (!moving && c.running()) ++starts;
            if (moving && c.fault()!=Fault::None) ++faults;
            const auto& s=c.sensor();
            const bool consistent=!s.known() || (s.valid() && s.position()<cfg::cycle &&
                s.position()%cfg::turn==s.angle());
            const bool safe=!c.running() || (c.mode()!=Mode::Off && s.valid() &&
                c.fault()==Fault::None && !c.pause() && !c.wait() && !c.saving());
            const bool trusted=c.mode()!=Mode::Auto || (s.known() && c.fresh());
            if (!consistent || !safe || !trusted) {
                std::fprintf(stderr,"seed=%u step=%u\n",seed,i);
                CHECK(consistent && safe && trusted);
            }
        }
    }
    CHECK(starts>0 && faults>0);
    std::printf("PASS %u transitions, starts=%u, trips during motion=%u\n",seeds*steps,starts,faults);
}
