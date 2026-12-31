#pragma once
#include "observation.hpp"
#include <array>

namespace luch {
enum class Mode : std::uint8_t { Off, Manual, Auto };
enum class Fault : std::uint8_t { None, Encoder, Deadline, Stall, AutoLimit, Ambiguous, Excess };
enum class Event : std::uint8_t {
    Boot, Off, Manual, Auto, Forward, Stop, Limit, Faulted, Reset, Hour, LostHour,
    LostSensor, Applied, Saved, Calibrated, SaveFailed, Sync, TimeLost, ClockJump, PauseEnd
};
struct Entry {
    Ms at;
    Event kind;
    std::uint8_t value;
};
class Journal {
public:
    void append(Ms at, Event kind, std::uint8_t value = 0) {
        ring_[revision_++ % ring_.size()] = {at, kind, value};
        if (count_ < ring_.size()) ++count_;
    }
    void clear() { ++revision_; count_ = 0; }
    Ms revision() const { return revision_; }
    std::size_t count() const { return count_; }
    const Entry* recent(std::size_t age) const {
        return age < count_ ? &ring_[(revision_-1-age) % ring_.size()] : nullptr;
    }
private:
    std::array<Entry, cfg::journalSize> ring_{};
    Ms revision_ = 0;
    std::size_t count_ = 0;
};

struct Record {
    Settings settings{};
    std::uint16_t offset = 0;
    bool calibrated = false;
    bool sane() const {
        return valid(settings) && offset < cfg::counts && (calibrated || offset == 0);
    }
};
struct Reference {
    Ms localMs; // absolute local time at the sync, never used for elapsed deadlines
    Ms at;
};
std::uint16_t minuteCenter(unsigned minute, unsigned resolution = cfg::counts);

class Controller {
public:
    explicit Controller(const Record& boot = {}, bool legacy = false);
    // One writer. All commands are processed just after tick on this same task.
    void tick(Ms now, const Sample* sample = nullptr, const Reference* sync = nullptr);
    bool setMode(Mode next);
    bool forward(Ms limitSec = 0);
    bool stop();
    bool resetFault();
    bool hour(unsigned h);
    bool apply(const Settings& next);
    // A worker commits a copy while starts are inhibited. Exactly one completion.
    bool remoteEditable() const {
        return editable() && mode_==Mode::Off && fault_==Fault::None && !pause();
    }
    std::uint32_t settingsRevision() const { return settingsRevision_; }
    bool stageRemote(const Settings& next, Record& out);
    bool prepareSave(Record& out, bool calibrate);
    void finishSave(bool ok);

    const Observation& sensor() const { return sensor_; }
    const Settings& settings() const { return active_; }
    bool saved() const { return active_ == saved_.settings; }
    bool saving() const { return saving_; }
    std::uint16_t offset() const { return saved_.offset; }
    bool calibrated() const { return saved_.calibrated; }
    Mode mode() const { return mode_; }
    Fault fault() const { return fault_; }
    bool running() const { return running_; }
    bool fresh() const { return synced_ && now_-reference_.at < Ms(active_.ntpStaleSec)*1000; }
    Ms syncAge() const { return synced_ ? now_-reference_.at : UINT64_MAX; }
    Ms local() const { return reference_.localMs + (now_-reference_.at); }
    Ms now() const { return now_; }
    Ms runtime() const { return running_ ? now_ - started_ : 0; }
    Ms measuredDrive() const { return estimate_; }
    Ms runLead() const { return running_ && mode_==Mode::Auto ? lead_ : 0; }
    Ms remaining() const {
        const Ms limit = mode_==Mode::Auto ? Ms(active_.autoLimitSec)*1000 : manualLimit_;
        return running_ && runtime()<limit ? limit-runtime() : 0;
    }
    Ms wait() const { return waitUntil_ > now_ ? waitUntil_ - now_ : 0; }
    Ms pause() const { return pauseUntil_ > now_ ? pauseUntil_ - now_ : 0; }
    bool healthy() const { return sensor_.healthy(now_); }
    const Journal& journal() const { return events_; }
private:
    void activate(const Settings& s);
    void start();
    void halt();
    void finishMeasurement();
    void disarm();
    void trip(Fault fault);
    void automatic();
    void synchronize(const Reference& sync);
    void event(Event kind, std::uint8_t value = 0) { events_.append(now_,kind,value); }
    bool editable() const { return !saving_ && !running_ && !wait() && mode_ != Mode::Auto; }
    bool ready() const { return !saving_ && !running_ && !wait() && healthy() && fault_==Fault::None; }
    Observation sensor_;
    Journal events_;
    Record saved_{}, pending_{};
    Settings active_{};
    Mode mode_ = Mode::Off;
    Fault fault_ = Fault::None;
    Ms now_ = 0, started_ = 0, progress_ = 0, waitUntil_ = 0, pauseUntil_ = 0, nextAuto_ = 0;
    std::uint32_t settingsRevision_ = 1;
    Ms distance_ = 0, estimate_ = 0;
    bool measuring_ = false;
    Ms lead_ = 0, manualLimit_ = 0, slot_ = 0;
    Reference reference_{};
    bool synced_ = false, running_ = false, saving_ = false, savingCalibration_ = false;
};
}
