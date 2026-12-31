#pragma once
#include "config.hpp"
#include "clock_tracker.h"
#include "movement_filter.h"

namespace luch {
struct Sample {
    Ms at;
    std::uint16_t raw;
    std::uint8_t status;
    bool i2cOk;
    bool usable() const {
        return i2cOk && (status & cfg::magnetMask) == cfg::magnetGood && raw < cfg::counts;
    }
    static Sample decode(Ms at, std::uint8_t status, std::uint8_t hi, std::uint8_t lo) {
        return {at, std::uint16_t(((hi & 15) << 8) | lo), status, true};
    }
};

class Observation {
    using Filter = position_math::MovementFilter;
public:
    explicit Observation(bool legacy=false): legacy_(legacy) {}
    bool legacy() const { return legacy_; }
    bool valid() const { return initialized_; }
    bool healthy(Ms now) const {
        return initialized_ && !gapRemaining_ && !switching_ && filter_.healthy()
            && now >= last_.at && now - last_.at < cfg::gapMs;
    }
    bool known() const { return tracker_.known(); }
    std::uint32_t position() const { return known() ? tracker_.position() : 0; }
    std::uint16_t angle() const { return filter_.angle(); }
    const Sample& last() const { return last_; }
    void reset();
    void policy(bool free);
    void expire(Ms now, bool moving);
    // True only for actual confirmed, trackable forward progress.
    bool feed(Sample sample, Ms now, bool moving, std::uint16_t offset, std::uint8_t stable);
    bool hour(std::uint8_t h, Ms now) { return healthy(now) && tracker_.setHour(h); }
    void rebase(std::uint16_t newAngle);
private:
    bool legacy_;
    Filter make(std::uint16_t angle, std::uint8_t stable);
    Filter filter_ = make(0, Settings{}.encoderStableSamples);
    position_math::ClockTracker tracker_{0};
    Sample last_{};
    Ms suspectSince_ = 0;
    bool received_ = false, initialized_ = false, free_ = true, switching_ = false;
    std::uint16_t candidate_ = 0;
    std::uint8_t count_ = 0, gapRemaining_ = 0;
};
}
