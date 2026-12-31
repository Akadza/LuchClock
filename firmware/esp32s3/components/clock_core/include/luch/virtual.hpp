#pragma once
#include "plant.hpp"
#include "controller.hpp"

namespace luch {
struct Virtual {
    explicit Virtual(Ms initial=0, std::uint32_t drive=cfg::nominalDriveMsPerMinute)
        : motor(initial,drive) {}
    Plant motor;
    Ms previous=0, next=0;
    bool link=true;
    std::uint8_t magnet=cfg::magnetGood;
    bool poll(Sample& s, const Controller& c, Ms now) {
        motor.advance(now-previous,c.running());
        previous=now;
        if (now<next) return false;
        s={now,motor.raw(),magnet,link};
        next=now+(link?c.settings().encoderPollMs:c.settings().encoderProbeMs);
        return true;
    }
};
}
