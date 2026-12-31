#pragma once
#include "controller.hpp"
namespace luch {
enum class Op : std::uint8_t {
    Status, Settings, Event, Off, Manual, Auto, Forward, Timed, Stop, Reset, Hour,
    Set, Save, Calibrate, Commit, SimTime, SimJam, SimMagnet, SimLink
};
struct Command {
    Op op = Op::Status;
    std::uint32_t value = 0, field = 0;
};
constexpr std::size_t lineBytes=80;
bool parse(const char* line, Command& out);
bool execute(Controller& c, Command cmd, Record& toSave);
const char* name(Mode m);
const char* name(Fault f);
const char* name(Event e);
}
