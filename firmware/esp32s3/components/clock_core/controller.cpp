#include "luch/controller.hpp"
#include "luch/ace.hpp"
#include "luch/correction.hpp"
#include <algorithm>

namespace luch {
std::uint16_t minuteCenter(unsigned minute, unsigned resolution) {
    const auto lo = (minute * resolution + 59) / 60;
    const auto hi = ((minute + 1) * resolution + 59) / 60 - 1;
    return lo + (hi-lo)/2;
}
Controller::Controller(const Record& boot, bool legacy) : sensor_(legacy) {
    if (boot.sane() && (!legacy || boot.offset%aceScale==0)) saved_ = boot;
    active_ = saved_.settings;
    event(Event::Boot);
}
void Controller::start() {
    running_ = true;
    started_ = progress_ = now_;
    event(Event::Forward);
}
void Controller::finishMeasurement() {
    // Diagnostic only. Do not feed a noisy or miscalibrated estimate back into AUTO.
    if (!measuring_ || !healthy() || runtime()<cfg::measurementMinMs ||
        runtime()>=manualLimit_+cfg::maxControlGapMs || distance_==0) return;
    const auto denominator=60*distance_;
    estimate_=(runtime()*cfg::turn + denominator/2)/denominator;
}
void Controller::halt() {
    if (!running_) return;
    measuring_ = false;
    running_ = false;
    waitUntil_ = now_ + cfg::cooldownMs;
    event(Event::Stop);
}
void Controller::disarm() {
    halt();
    if (mode_ == Mode::Off) return;
    mode_ = Mode::Off;
    const bool known = sensor_.known();
    sensor_.policy(true);
    if (known && !sensor_.known()) event(Event::LostHour,!sensor_.valid());
    event(Event::Off);
}
void Controller::trip(Fault fault) {
    disarm();
    if (fault_ == Fault::None) {
        fault_ = fault;
        event(Event::Faulted, static_cast<std::uint8_t>(fault));
    }
}
bool Controller::setMode(Mode m) {
    if (m == Mode::Off) { disarm(); return true; }
    if (mode_ == m) return true;
    if (!ready() || (m != Mode::Manual && m != Mode::Auto)) return false;
    if (m == Mode::Auto && (sensor_.legacy() || !sensor_.known() || !fresh() || pause())) return false;
    mode_ = m;
    sensor_.policy(false);
    waitUntil_ = now_ + cfg::transitionMs;
    nextAuto_ = waitUntil_;
    slot_ = m==Mode::Auto && active_.correctionPolicy==2 ?
        correction::nextSlot(active_,local()+cfg::transitionMs) : 0;
    event(m == Mode::Auto ? Event::Auto : Event::Manual);
    return true;
}
bool Controller::forward(Ms limitSec) {
    if (mode_ != Mode::Manual || !ready() || pause()) return false;
    if (limitSec>active_.manualLimitSec) return false;
    distance_=estimate_=0;
    measuring_=!sensor_.legacy();
    manualLimit_=(limitSec ? limitSec : active_.manualLimitSec)*1000;
    start();
    return true;
}
bool Controller::stop() {
    if (mode_ != Mode::Manual || !running_) return false;
    finishMeasurement();
    halt();
    return true;
}
bool Controller::resetFault() {
    if (mode_ != Mode::Off || !healthy() || saving_ || fault_ == Fault::None) return false;
    fault_ = Fault::None;
    event(Event::Reset);
    return true;
}
bool Controller::hour(unsigned h) {
    if (h >= 12 || !editable() || !ready() || !sensor_.hour(h, now_)) return false;
    event(Event::Hour, h);
    return true;
}
void Controller::activate(const Settings& s) {
    if (active_.encoderStableSamples != s.encoderStableSamples) {
        if (sensor_.known()) event(Event::LostHour);
        sensor_.reset();
        disarm();
    }
    active_ = s;
}
bool Controller::apply(const Settings& s) {
    if (!editable() || !valid(s)) return false;
    activate(s);
    ++settingsRevision_;
    event(Event::Applied);
    return true;
}
bool Controller::stageRemote(const Settings& next, Record& out) {
    if (!remoteEditable() || !valid(next)) return false;
    if (next==saved_.settings) return apply(next); // Already committed. Avoid flash wear.
    pending_=saved_;
    pending_.settings=next;
    out=pending_;
    saving_=true;
    savingCalibration_=false;
    return true;
}
bool Controller::prepareSave(Record& out, bool calibrate) {
    if (!editable()) return false;
    pending_ = saved_;
    if (calibrate) {
        if (!ready() || !fresh() || local()%cfg::minuteMs >= cfg::minuteMs-active_.calibrationGuardSec*1000)
            return false;
        const auto scale = sensor_.legacy() ? aceScale : 1;
        const auto target = minuteCenter((local()/cfg::minuteMs)%60, cfg::counts/scale)*scale;
        const auto raw = (sensor_.angle()/cfg::unit+cfg::counts-offset()) % cfg::counts;
        pending_.offset = (target + cfg::counts - raw) % cfg::counts;
        if (saved_.calibrated && pending_.offset == offset()) return false;
        pending_.calibrated = true;
    } else {
        if (saved()) return false;
        pending_.settings = active_;
    }
    out = pending_;
    saving_ = true;
    savingCalibration_ = calibrate;
    return true;
}
void Controller::finishSave(bool ok) {
    if (!saving_) return;
    saving_ = false;
    if (!ok) { event(Event::SaveFailed); return; }
    if (offset() != pending_.offset) {
        const auto newAngle = sensor_.angle() + (cfg::counts + pending_.offset - offset()) * cfg::unit;
        if (sensor_.known()) event(Event::LostHour);
        if (healthy()) sensor_.rebase(std::uint16_t(newAngle));
        else sensor_.reset();
    }
    if (!savingCalibration_) activate(pending_.settings);
    saved_ = pending_;
    ++settingsRevision_;
    event(savingCalibration_ ? Event::Calibrated : Event::Saved);
}
void Controller::synchronize(const Reference& sync) {
    if (sync.at > now_ || (synced_ && sync.at <= reference_.at) ||
        now_-sync.at >= Ms(active_.ntpStaleSec)*1000) return;
    if (synced_) {
        const auto expected = reference_.localMs + (sync.at - reference_.at);
        const auto difference = std::max(expected, sync.localMs) - std::min(expected, sync.localMs);
        if (difference > cfg::clockJumpMs) {
            if (mode_ == Mode::Auto) disarm();
            event(Event::ClockJump);
        }
    }
    if (!fresh()) event(Event::Sync);
    reference_ = sync;
    synced_ = true;
}
void Controller::automatic() {
    if (!fresh() || !sensor_.known()) { disarm(); return; }
    if (wait() || pause() || saving_ || !healthy()) return;
    // Signed shortest distance, with sub-unit precision. Keep the fractional
    // target so a stop threshold of a single encoder count is exact.
    const auto scaled = (local()%cfg::cycleMs)*cfg::turn;
    std::int32_t whole;
    if (!position_math::clockDelta(sensor_.position(), scaled/cfg::hourMs, whole)) {
        trip(Fault::Ambiguous);
        return;
    }
    const auto lag = std::int64_t(whole)*std::int64_t(cfg::hourMs) + std::int64_t(scaled%cfg::hourMs);
    if (lag > std::int64_t(cfg::maxCorrectionMs*cfg::turn)) { trip(Fault::Excess); return; }
    if (running_) {
        if (lag <= correction::stopThreshold(lead_)) halt();
    } else if (now_ >= nextAuto_) {
        if (active_.correctionPolicy==2) {
            if (local()<slot_) return;
            // Do not start twice in the same slot, even after an NTP correction.
            // A small positive time adjustment cannot shorten the monotonic limit.
            slot_=correction::nextSlot(active_,local()+1);
        }
        if (lag<correction::scaled(cfg::minStartErrorMs)) return;
        // Do not extend an already large catch-up beyond the correction window.
        lead_ = correction::lead(active_);
        if (lag > correction::scaled(cfg::maxCorrectionMs-lead_)) lead_=0;
        start();
        nextAuto_ = now_ + active_.autoStepMin*cfg::minuteMs;
    }
}
void Controller::tick(Ms now, const Sample* sample, const Reference* sync) {
    if (now < now_) { sensor_.reset(); trip(Fault::Deadline); return; }
    const bool deadline = running_ && now-now_ >= cfg::maxControlGapMs;
    const bool known = sensor_.known(), observed = sensor_.valid(), wasFresh = fresh();
    now_ = now;
    if (deadline) sensor_.reset();
    sensor_.expire(now, running_);
    const auto previousAngle=sensor_.angle();
    if (sample && measuring_ && !sample->usable()) measuring_=false;
    if (sample && sensor_.feed(*sample, now_, running_, offset(), active_.encoderStableSamples)
        && running_ && sample->at > started_) {
        progress_ = sample->at;
        if (measuring_) distance_+=std::uint16_t(sensor_.angle()-previousAngle);
    }
    if (known && !sensor_.known()) event(Event::LostHour,!sensor_.valid());
    if (observed && !sensor_.valid()) event(Event::LostSensor);
    if (deadline) trip(Fault::Deadline);
    else if (!sensor_.valid()) {
        if (running_) trip(Fault::Encoder);
        else disarm();
    }
    if (wasFresh && !fresh()) {
        if (mode_ == Mode::Auto) disarm();
        event(Event::TimeLost);
    }
    if (sync) synchronize(*sync);
    if (pauseUntil_ && !pause()) { pauseUntil_ = 0; event(Event::PauseEnd); }
    if (running_) {
        const bool automaticMode = mode_ == Mode::Auto;
        const Ms stall = active_.noMotionWarnSec*1000;
        const Ms limit = automaticMode ? Ms(active_.autoLimitSec)*1000 : manualLimit_;
        if (now_-progress_ >= (automaticMode ? std::min(stall,cfg::autoStallMs) : stall))
            trip(Fault::Stall);
        else if (runtime() >= limit) {
            if (automaticMode) trip(Fault::AutoLimit);
            else {
                finishMeasurement();
                halt();
                pauseUntil_ = now_ + active_.manualPauseSec*1000;
                event(Event::Limit);
            }
        }
    }
    if (mode_ == Mode::Auto) automatic();
}
}
