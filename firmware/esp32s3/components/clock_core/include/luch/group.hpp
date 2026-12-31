#pragma once
#include "controller.hpp"

namespace luch::group {
// These are native values, not packed wire structs. Identity, epoch uniqueness
// and integrity are supplied by the enrolled, mutually authenticated channel.
using Epoch = std::array<std::uint8_t,16>;
constexpr std::uint8_t version = 1, unknown = 12, confirmations = 3;
constexpr Ms minSpacing = (cfg::gapMs + confirmations - 2) / (confirmations - 1);
static_assert(cfg::exchangeMs < minSpacing);

struct Peer {
    std::uint8_t slot = 0; // 1..4, from enrollment, never an IP or packet claim
    Epoch boot{}, session{};
    bool operator==(const Peer& other) const {
        return slot==other.slot && boot==other.boot && session==other.session;
    }
};
struct Request {
    std::uint8_t receiver = 0;
    Epoch epoch{}; // fresh receiver incarnation, also on protocol task restart
    Ms round = 0; // zero means do not send
};
struct Reading {
    Ms sampleAt = 0, wall = 0, age = 0; // local monotonic, local civil, age at capture
    std::uint16_t angle = 0;
    std::uint8_t hour = unknown;
    bool eligible = false;
};
Reading capture(const Controller& c);
// Hour of this particular minute hand at its sample time, if compatible.
// Only useful as a reference for a vote. Does not determine physical hour.
std::uint8_t referenceHour(std::uint16_t angle, Ms wall);

struct Reply {
    Peer sender{};
    Request request{};
    Ms serial = 0;
    Reading reading{};
    std::uint8_t protocol = version;
};
enum class State : std::uint8_t { Standalone, Suspended, Ambiguous, Active, Fault };
struct Decision {
    State state = State::Standalone;
    std::uint8_t valid = 0, agree = 0; // bit (slot - 1)
    std::uint8_t streak = 0, candidateHour = unknown; // advice, never permission to set
};

// One receiver on one owner task. No actuator, hour setter, or persistent state.
class Consensus {
public:
    Consensus(std::uint8_t self, Epoch epoch) : request_{self,epoch,0} {}
    Consensus(const Consensus&) = delete;
    Consensus& operator=(const Consensus&) = delete;
    // Called by the channel on authenticated session establishment / loss.
    // Changes abort the in-flight round and its accumulated confidence.
    bool bind(const Peer& from);
    void unbind(std::uint8_t slot);
    Request begin(const Controller& c);
    bool observe(const Peer& from, const Reply& reply, Ms now);
    Decision finish(const Controller& c);
private:
    struct Slot {
        Peer peer{};
        Ms serial = 0, lastSample = 0;
        Reading reading{};
    };
    void cancel();
    Request request_;
    std::array<Slot,4> slots_{};
    Ms start_ = 0, last_ = 0, lastConfirmation_ = 0, lastSample_ = 0, revision_ = 0;
    std::uint16_t angle_ = 0;
    std::uint8_t seen_ = 0, streak_ = 0, expected_ = unknown, reported_ = unknown;
    bool open_ = false;
};
}
