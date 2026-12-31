#include "check.hpp"
#include "luch/plant.hpp"
#include "clock_tracker.h"
using namespace luch;
int main() {
    Plant motor;
    motor.advance(12000,true);
    CHECK(motor.dialMs()==60000 && motor.raw()==68);
    motor.advance(123456789u,false);
    CHECK(motor.dialMs()==60000 && motor.raw()==68);
    motor.jammed=true;
    motor.advance(8000,true);
    CHECK(motor.dialMs()==60000);
    Plant edge(cfg::cycleMs - 5);
    CHECK(edge.raw()==4095);
    edge.advance(1,true);
    CHECK(edge.dialMs()==0 && edge.raw()==0 && edge.raw(-1)==4095);
    Plant fractional(0,13000);
    for (int i=0;i<13000;++i) fractional.advance(1,true);
    CHECK(fractional.dialMs()==60000);
    for (int i=0;i<719;++i) fractional.advance(13000,true);
    CHECK(fractional.dialMs()==0);
    position_math::ClockTracker tracker(65520);
    CHECK(tracker.setHour(11) && tracker.advance(0,16) && tracker.position()==0);
    std::puts("PASS continuous drive, no coast, rational time, 12h wrap");
}
