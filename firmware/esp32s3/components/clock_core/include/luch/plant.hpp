#pragma once
#include "config.hpp"
#include <numeric>

namespace luch {
// Independent reference in dial milliseconds. No tracker or filter in the plant.
// The denominator is kept across steps, so 1 ms repeated 12000 times == 12 s.
class Plant {
public:
    explicit Plant(Ms initialMs = 0, std::uint32_t driveMs = cfg::nominalDriveMsPerMinute)
        : drive_(driveMs ? driveMs : cfg::nominalDriveMsPerMinute),
          phase_((initialMs % cfg::cycleMs) * drive_) {}
    void advance(Ms elapsed, bool run) {
        if (!run || jammed) return;
        const Ms revolution = Ms(drive_) * 720;
        phase_ = (phase_ + (elapsed % revolution) * cfg::minuteMs) % (cfg::cycleMs * drive_);
    }
    Ms phase() const { return phase_; } // Exact numerator for repeat-state checks.
    Ms dialMs() const { return phase_ / drive_; }
    std::uint16_t raw(int noise = 0) const {
        const Ms period = cfg::hourMs * drive_;
        // Use the time within one revolution of the minutes shaft.
        constexpr auto divisor = std::gcd(cfg::counts, cfg::hourMs);
        const auto n = static_cast<std::int64_t>((phase_ % period) * (cfg::counts / divisor) / (period / divisor));
        return static_cast<std::uint16_t>((n + noise) & (cfg::counts - 1));
    }
    bool jammed = false;
private:
    std::uint32_t drive_;
    Ms phase_;
};
}
