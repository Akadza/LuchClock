// Run the same control and virtual sensor code as the S3 without an IDF toolchain.
#include "luch/console.hpp"
#include "luch/virtual.hpp"
#include <iostream>
#include <charconv>
#include <string>
using namespace luch;
namespace {
struct Bench {
    Controller c;
    Virtual model;
    Record nv;
    Ms time=0;
    void step() {
        time+=cfg::controlMs;
        Sample sample{};
        const bool got=model.poll(sample,c,time);
        const auto revision=c.journal().revision();
        c.tick(time,got?&sample:nullptr);
        if (revision!=c.journal().revision()) status();
    }
    void status() const {
        std::cout << "t=" << time << " mode=" << name(c.mode()) << " run=" << c.running()
                  << " fault=" << name(c.fault()) << " healthy=" << c.healthy()
                  << " known=" << c.sensor().known() << " fresh=" << c.fresh()
                  << " raw=" << c.sensor().last().raw << " actual_ms=" << model.motor.dialMs();
        if (c.sensor().known()) std::cout << " measured_ms=" << Ms(c.sensor().position())*cfg::hourMs/cfg::turn;
        if (c.fresh()) std::cout << " target_ms=" << c.local()%cfg::cycleMs;
        std::cout << " lead_ms=" << c.runLead() << " remaining_ms=" << c.remaining() << " measured_drive_ms_per_minute=" << c.measuredDrive() << " wait_ms=" << c.wait() << " pause_ms=" << c.pause() << '\n';
    }
    bool command(const std::string& line) {
        if (line.rfind("advance ",0)==0) {
            Ms dt=0;
            const auto end=line.data()+line.size();
            const auto r=std::from_chars(line.data()+8,end,dt);
            if (r.ec!=std::errc{} || r.ptr!=end || dt>24*cfg::hourMs || dt%cfg::controlMs) return false;
            for (Ms i=0;i<dt;i+=cfg::controlMs) step();
            return true;
        }
        Command cmd;
        if (!parse(line.c_str(),cmd)) return false;
        switch (cmd.op) {
            case Op::SimTime: {
                const Reference ref{Ms(cmd.value)*1000,time};
                if (c.syncAge()==0) return false;
                c.tick(time,nullptr,&ref);
                break;
            }
            case Op::SimJam: model.motor.jammed=cmd.value!=0; break;
            case Op::SimMagnet: model.magnet=cmd.value; break;
            case Op::SimLink: model.link=cmd.value!=0; break;
            default:
                if (!execute(c,cmd,nv)) return false;
                if (cmd.op==Op::Save || cmd.op==Op::Calibrate) c.finishSave(true);
                if (cmd.op==Op::Settings) {
                    for (const auto& f:fields) std::cout << f.name << '=' << c.settings().*f.member << '\n';
                }
                if (cmd.op==Op::Event) {
                    const auto& e=*c.journal().recent(cmd.value);
                    std::cout << "event=" << name(e.kind) << " at=" << e.at << " value=" << unsigned(e.value) << '\n';
                }
        }
        return true;
    }
};
}
int main() {
    Bench bench;
    std::string line;
    std::cout << "LuchClock virtual bench. advance MS (multiples of 5), time SEC, hour H, manual, forward, run_for SEC, stop, auto, off, jam 0/1, link 0/1, magnet 0..255, reset, status, quit\n";
    for (unsigned i=0;i<20;++i) bench.step();
    while (std::getline(std::cin,line)) {
        if (!line.empty() && line.back()=='\r') line.pop_back();
        if (line=="quit") break;
        if (line.empty() || line[0]=='#') continue;
        if (!bench.command(line)) std::cout << "blocked or invalid\n";
        bench.status();
    }
}
