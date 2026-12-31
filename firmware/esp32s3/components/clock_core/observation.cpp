#include "luch/observation.hpp"
namespace luch {
Observation::Filter Observation::make(std::uint16_t angle, std::uint8_t stable) {
    if (legacy_) return Filter(angle, cfg::rate, cfg::aceCapacity, cfg::anomalyMs,
                               cfg::aceReverse, stable, cfg::aceInitial, 0);
    return Filter(angle, cfg::rate, cfg::capacity, cfg::anomalyMs, cfg::reverseTolerance,
                  stable, cfg::initialCredit, cfg::deadband);
}
void Observation::reset() {
    tracker_.loseContinuity();
    filter_.invalidate();
    initialized_ = switching_ = false;
    count_ = gapRemaining_ = 0;
}
void Observation::policy(bool free) {
    if (free_ == free) return;
    free_ = free;
    if (!initialized_) return;
    if (!filter_.healthy() || gapRemaining_) reset();
    else switching_ = true; // require a new observation, reset the credit on handoff
}
void Observation::expire(Ms now, bool moving) {
    if (!received_ || now < last_.at) return;
    const auto age = now - last_.at;
    if (!initialized_) {
        if (age >= cfg::gapMs) count_ = 0;
        return;
    }
    if ((!filter_.healthy() && now - suspectSince_ >= cfg::anomalyMs) ||
        age >= cfg::idleGapMs || (age >= cfg::gapMs &&
        (moving || gapRemaining_ || !filter_.healthy() || switching_))) reset();
}
bool Observation::feed(Sample s, Ms now, bool moving, std::uint16_t offset, std::uint8_t stable) {
    if (s.at > now || (received_ && s.at <= last_.at) || now - s.at >= cfg::gapMs) return false;
    expire(now, moving);
    const Ms dt = received_ ? s.at - last_.at : 0;
    received_ = true;
    last_ = s;
    if (!s.i2cOk) { reset(); return false; }
    const bool delayed = initialized_ && dt >= cfg::gapMs;
    if (!s.usable()) {
        count_ = 0;
        if (delayed || gapRemaining_ || switching_) reset();
        if (initialized_) {
            if (filter_.healthy()) suspectSince_ = s.at;
            filter_.missing(dt);
            if (!filter_.valid()) reset();
        }
        return false;
    }
    const auto angle = std::uint16_t((s.raw + offset) * cfg::unit);
    if (!initialized_) {
        if (!count_ || candidate_ != angle) { count_ = 0; candidate_ = angle; }
        if (++count_ < stable) return false;
        filter_ = make(angle, stable);
        tracker_.beginObservation(angle);
        initialized_ = true;
        return false;
    }
    if (delayed || gapRemaining_) {
        if (angle != filter_.angle()) { reset(); return false; }
        gapRemaining_ = delayed ? stable - 1 : gapRemaining_ - 1;
        filter_.update(angle, dt);
        return false;
    }
    if (switching_) {
        filter_ = make(filter_.angle(), stable);
        switching_ = false;
    }
    if (filter_.healthy()) suspectSince_ = s.at;
    const bool accepted = free_ ? filter_.updateFree(angle, dt) : filter_.update(angle, dt);
    if (!filter_.valid()) { reset(); return false; }
    if (!accepted) return false;
    if (!filter_.lastMovementTrackable()) { tracker_.beginObservation(filter_.angle()); return false; }
    if (!tracker_.advance(filter_.angle(), filter_.lastDelta())) { reset(); return false; }
    return filter_.lastDelta() != 0;
}
void Observation::rebase(std::uint16_t angle) {
    if (filter_.rebase(angle)) tracker_.beginObservation(angle);
}
}
