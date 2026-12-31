#pragma once
#include <cstdint>
#include <cstddef>

namespace luch {
using Ms = std::uint64_t;
namespace cfg {
constexpr std::uint32_t counts = 4096;
constexpr std::uint32_t turn = 65536;
constexpr std::uint32_t unit = turn / counts;
constexpr std::uint32_t cycle = 12 * turn;
constexpr Ms minuteMs = 60000;
constexpr Ms hourMs = 60 * minuteMs;
constexpr Ms cycleMs = 12 * hourMs;
constexpr Ms nominalDriveMsPerMinute = 12000;
constexpr Ms fastDriveMsPerMinute = 11000, slowDriveMsPerMinute = 13000;
constexpr Ms measurementMinMs = minuteMs;
constexpr std::uint32_t rate = 120; // normalized units / second
constexpr std::uint16_t capacity = 128, initialCredit = 48;
constexpr std::uint16_t aceCapacity = 1024, aceInitial = 512, aceReverse = 512;
constexpr std::uint16_t reverseTolerance = 64, deadband = 32;
constexpr Ms anomalyMs = 500, gapMs = 500, idleGapMs = 5000;
constexpr Ms transitionMs = 1000, cooldownMs = 1000;
constexpr Ms controlMs = 5, maxControlGapMs = 100, i2cTimeoutMs = 10;
constexpr std::uint32_t i2cHz = 100000;
constexpr std::uint8_t sensorAddress = 0x36, statusReg = 0x0b, rawReg = 0x0c;
constexpr std::size_t journalSize = 100;
constexpr Ms clockJumpMs = 2000, maxCorrectionMs = 15 * minuteMs;
constexpr Ms autoStallMs = 5000, minStartErrorMs = 5000;
constexpr std::int32_t stopMargin = unit; // One 12-bit AS5600 count.
constexpr std::uint8_t magnetMask = 0x38, magnetGood = 0x20;
constexpr Ms linkTimeLimitMs = 24 * hourMs;
constexpr Ms exchangeMs = 200, networkTimeoutMs = 3000;
constexpr unsigned retryInitialMs=1000, retryMaxShift=3, retryJitterMs=250;
constexpr std::int64_t earliestEpoch=1704067200; // 2024-01-01 UTC
constexpr std::int64_t localUtcOffsetMs = 3 * 3600000;
constexpr char ntpServer[] = "192.168.3.2";
constexpr char controllerAddress[] = "192.168.3.86:8443";
}

// Single registry for defaults, allowed ranges, service console and storage.
#define LUCH_SETTINGS(X) \
    X(manualLimitSec, 900, 1, 900) \
    X(autoLimitSec, 900, 1, 900) \
    X(manualPauseSec, 15, 1, 300) \
    X(calibrationGuardSec, 10, 0, 29) \
    X(noMotionWarnSec, 300, 1, 900) \
    X(autoStepMin, 2, 1, 10) \
    X(wifiReconnectMs, 10000, 1000, 300000) \
    X(wifiDiagnosticMs, 15000, 1000, 300000) \
    X(ntpStaleSec, 86400, 60, 86400) \
    X(encoderPollMs, 25, 5, 100) \
    X(encoderProbeMs, 5000, 250, 10000) \
    X(encoderStableSamples, 2, 2, 5) \
    X(ntpRequestSec, 3600, 60, 86400) \
    X(correctionPolicy, 0, 0, 2) \
    X(groupEnabled, 0, 0, 1) \
    X(driveMsPerMinute, cfg::nominalDriveMsPerMinute, cfg::fastDriveMsPerMinute, cfg::slowDriveMsPerMinute)

struct Settings {
#define DECLARE(key,def,lo,hi) std::uint32_t key = def;
    LUCH_SETTINGS(DECLARE)
#undef DECLARE
};
struct Field {
    const char* name;
    std::uint32_t Settings::*member;
    std::uint32_t min, max;
};
inline constexpr Field fields[] = {
#define ENTRY(key,def,lo,hi) {#key, &Settings::key, lo, hi},
    LUCH_SETTINGS(ENTRY)
#undef ENTRY
};
#undef LUCH_SETTINGS
inline bool valid(const Settings& s) {
    for (const auto& f : fields)
        if (s.*f.member < f.min || s.*f.member > f.max) return false;
    return true;
}
inline bool operator==(const Settings& a, const Settings& b) {
    for (const auto& f : fields) if (a.*f.member != b.*f.member) return false;
    return true;
}
} // namespace luch
