#include "luch/group.hpp"

namespace luch::group {
namespace {
constexpr Ms earliest = Ms(cfg::earliestEpoch) * 1000;
constexpr Ms phaseLimit = cfg::maxCorrectionMs - cfg::gapMs - cfg::clockJumpMs;
static_assert(cfg::maxCorrectionMs > cfg::gapMs + cfg::clockJumpMs);
static_assert(phaseLimit < cfg::hourMs / 2);
constexpr unsigned seam = cfg::deadband + cfg::unit;
bool member(unsigned slot) { return slot >= 1 && slot <= 4; }
unsigned bit(unsigned slot) { return 1u << (slot-1); }
unsigned weight(unsigned mask) {
    unsigned n = 0;
    for (; mask; mask &= mask-1) ++n;
    return n;
}
bool fit(const Controller& c) {
    return c.healthy() && c.fresh() && c.calibrated() && !c.sensor().legacy() &&
           c.fault()==Fault::None && c.local() >= earliest;
}
bool comparable(const Reading& r, Ms elapsed, Ms wall) {
    // Sender time at dispatch must fit the receiver's request/response
    // interval, expanded only by the allowed difference of the references.
    if (!r.eligible || r.hour > unknown || r.wall < earliest ||
        r.age >= cfg::gapMs-elapsed || r.wall > UINT64_MAX-r.age) return false;
    const auto sent = r.wall + r.age;
    return sent > wall ? sent-wall <= cfg::clockJumpMs :
                          wall-sent <= cfg::clockJumpMs + elapsed;
}
}

Reading capture(const Controller& c) {
    if (!c.settings().groupEnabled || !fit(c) || c.running() || c.saving() ||
        c.wait() || c.pause() || c.mode()==Mode::Manual) return {};
    const auto& sensor = c.sensor();
    const auto age = c.now() - sensor.last().at;
    const auto h = sensor.known() ? std::uint8_t(sensor.position()/cfg::turn) : unknown;
    return {sensor.last().at, c.local()-age, age, sensor.angle(), h, true};
}

std::uint8_t referenceHour(std::uint16_t angle, Ms wall) {
    constexpr auto turn = std::int64_t(cfg::hourMs * cfg::turn);
    constexpr auto bound = std::int64_t(phaseLimit * cfg::turn);
    auto h = (wall / cfg::hourMs) % 12;
    auto delta = std::int64_t(angle * cfg::hourMs) - std::int64_t((wall % cfg::hourMs) * cfg::turn);
    if (delta > turn/2) { h = (h+11)%12; delta -= turn; }
    else if (delta < -turn/2) { h = (h+1)%12; delta += turn; }
    return delta < -bound || delta > bound ? unknown : std::uint8_t(h);
}

void Consensus::cancel() {
    open_ = false;
    streak_ = 0;
}

bool Consensus::bind(const Peer& from) {
    if (!member(from.slot) || from.slot==request_.receiver || from.boot==Epoch{} ||
        from.session==Epoch{}) return false;
    for (const auto& s : slots_) {
        if (s.peer.session==from.session || (s.peer.slot!=from.slot && s.peer.boot==from.boot))
            return false;
    }
    cancel();
    slots_[from.slot-1] = Slot{from};
    return true;
}

void Consensus::unbind(std::uint8_t slot) {
    if (!member(slot) || slot==request_.receiver) return;
    cancel();
    slots_[slot-1] = {};
}

Request Consensus::begin(const Controller& c) {
    if (!c.settings().groupEnabled) slots_ = {};
    unsigned peers=0;
    for (const auto& s : slots_) if (s.peer.slot) ++peers;
    if (open_ || peers<2 || !member(request_.receiver) ||
        request_.epoch==Epoch{} || request_.round==UINT64_MAX) {
        cancel();
        return {};
    }
    start_ = last_ = c.now();
    seen_ = 0;
    open_ = true;
    ++request_.round;
    return request_;
}

bool Consensus::observe(const Peer& from, const Reply& r, Ms now) {
    if (!open_ || now<last_ || now-start_ > cfg::exchangeMs || r.protocol!=version ||
        !member(from.slot) || from.slot==request_.receiver || (seen_ & bit(from.slot)) ||
        r.request.receiver!=request_.receiver || r.request.epoch!=request_.epoch ||
        r.request.round!=request_.round) return false;
    auto& s = slots_[from.slot-1];
    if (!(s.peer==from) || !(r.sender==from) ||
        r.serial<=s.serial || !r.reading.eligible || r.reading.sampleAt<=s.lastSample) return false;
    last_ = now;
    seen_ |= bit(from.slot);
    s.serial = r.serial;
    s.lastSample = r.reading.sampleAt;
    s.reading = r.reading;
    return true;
}

Decision Consensus::finish(const Controller& c) {
    Decision d;
    const auto now = c.now();
    const auto previous = streak_;
    streak_ = 0;
    const bool timely = open_ && now>=last_ && now-start_<=cfg::exchangeMs;
    open_ = false;
    if (!c.settings().groupEnabled) { slots_ = {}; return d; }
    if (!fit(c)) { d.state = State::Fault; return d; }
    d.state = State::Suspended;
    if (!timely) return d;

    const auto self = request_.receiver;
    const auto local = capture(c);
    // Compare hour residuals, not hour labels. Each slot appears once.
    std::array<std::uint8_t,12> votes{};
    for (unsigned i=1; i<=4; ++i) {
        if (i!=self && !(seen_ & bit(i))) continue;
        const auto& r = i==self ? local : slots_[i-1].reading;
        if (!comparable(r,i==self ? 0 : now-start_,c.local()) || r.hour==unknown) continue;
        const auto h = referenceHour(r.angle,r.wall);
        if (h==unknown) continue;
        d.valid |= bit(i);
        votes[(r.hour+12-h)%12] |= bit(i);
    }
    if (weight(d.valid)<3) return d;
    d.state = State::Ambiguous;
    for (unsigned i=0; i<votes.size(); ++i) {
        if (weight(votes[i])<3) continue;
        d.agree = votes[i];
        d.state = i==0 ? State::Active : State::Fault;
        break;
    }
    const auto h = referenceHour(local.angle,local.wall);
    if (d.state!=State::Active || (d.agree & bit(self)) || !comparable(local,0,c.local()) ||
        c.mode()!=Mode::Off || h==unknown || local.angle<=seam || local.angle>=cfg::turn-seam)
        return d;

    const auto revision = c.journal().revision();
    if (previous && now>=lastConfirmation_ && now-lastConfirmation_>=minSpacing &&
        now-lastConfirmation_<=cfg::gapMs && revision_==revision && expected_==h &&
        reported_==local.hour && angle_==local.angle && local.sampleAt>lastSample_)
        streak_ = previous;
    lastConfirmation_ = now;
    lastSample_ = local.sampleAt;
    revision_ = revision;
    expected_ = h;
    reported_ = local.hour;
    angle_ = local.angle;
    if (streak_<confirmations) ++streak_;
    d.streak = streak_;
    if (streak_==confirmations) d.candidateHour = h;
    return d;
}
}
