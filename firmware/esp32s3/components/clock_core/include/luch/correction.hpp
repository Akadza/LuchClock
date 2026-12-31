#pragma once
#include "config.hpp"

namespace luch::correction {
// T measured from actual starts. D in ms of motor ON per dial minute.
// For constant D, d = T*D/60000, W = T-d, peak = max(L,W-L).
constexpr Ms halfSpan(Ms minutes, Ms drive) {
    return minutes*(cfg::minuteMs-drive)/2;
}
constexpr Ms lead(const Settings& s) {
    if (s.correctionPolicy==2) return halfSpan(s.autoStepMin,s.driveMsPerMinute);
    // One fixed minimax target across the entire assumed speed envelope.
    return s.correctionPolicy ? halfSpan(s.autoStepMin,cfg::fastDriveMsPerMinute) : 0;
}
// First eligible start at or after wall, with the *midpoint* of the
// nominal stroke on the common local-time grid. No reference to peer state.
constexpr Ms nextSlot(const Settings& s,Ms wall) {
    const Ms period=s.autoStepMin*cfg::minuteMs;
    const Ms halfOn=(s.autoStepMin*Ms(s.driveMsPerMinute)+1)/2;
    const Ms delay=(2*period-halfOn-wall%period)%period;
    return wall+delay;
}
constexpr std::int64_t scaled(Ms time) { return std::int64_t(time*cfg::turn); }
constexpr std::int64_t stopThreshold(Ms ahead) {
    return std::int64_t(cfg::stopMargin*cfg::hourMs)-scaled(ahead);
}
static_assert(cfg::fastDriveMsPerMinute<=cfg::nominalDriveMsPerMinute &&
    cfg::nominalDriveMsPerMinute<=cfg::slowDriveMsPerMinute &&
    2*cfg::slowDriveMsPerMinute<cfg::minuteMs);
}
