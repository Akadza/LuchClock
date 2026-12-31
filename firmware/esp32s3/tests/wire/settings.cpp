#include "../check.hpp"
#include "luch/settings_wire.hpp"
#include <string>
#include <iostream>
#include <cstring>

using namespace luch;
using namespace luch::settings;
static Controller c;
static unsigned writes=0, calls=0;
static Reply owner(const Request& req) {
    ++calls;
    auto reply=handle(c,req,false);
    if (!reply.write) return reply;
    ++writes;
    return handle(c,{Action::Committed},false);
}
int main(int argc, char** argv) {
    v1::SettingsWire codec;
    if (argc==2) {
        std::string line;
        while (std::getline(std::cin,line)) {
            const char* reply=codec.process(argv[1],line.c_str(),1,owner);
            CHECK(reply);
            std::cout << reply << std::endl;
        }
        return 0;
    }
    Controller time;
    auto config=time.settings();
    config.ntpStaleSec=120;
    CHECK(time.apply(config) && !v1::snapshot(time).linkTime);
    const Reference ref{cfg::hourMs,0};
    time.tick(0,nullptr,&ref);
    CHECK(v1::snapshot(time).linkTime && v1::snapshot(time).fresh);
    time.tick(120000);
    CHECK(v1::snapshot(time).linkTime && !v1::snapshot(time).fresh);
    time.tick(cfg::linkTimeLimitMs);
    CHECK(!v1::snapshot(time).linkTime);
    constexpr auto sid="0123456789abcdef0123456789abcdef";
    const std::string read=R"({"op":"read","id":"11111111111111111111111111111111","revision":0,"ttl_ms":7999,"values":{}})";
    CHECK(!codec.process(sid,"{}\n",0,owner));
    CHECK(!codec.process(sid,"[[[[[]]]]]",0,owner));
    auto* out=codec.process(sid,(read+"\n").c_str(),0,owner);
    CHECK(out && std::strstr(out,R"("revision":1)") && calls==1);
    CHECK(codec.acknowledged(R"({"ack":"11111111111111111111111111111111"})"));
    CHECK(!codec.acknowledged(R"({"ack":"22222222222222222222222222222222"})"));
    std::puts(out);
    auto values=Settings{};
    values.correctionPolicy=2;
    std::string save=R"({"op":"save","id":"22222222222222222222222222222222","revision":1,"ttl_ms":5000,"values":{)";
    for (const auto& f:fields)
        save+=(std::string(&f==fields?"":",")+"\""+f.name+"\":"+std::to_string(values.*f.member));
    save+="}}";
    CHECK(save.size()<v1::replyBytes);
    for (auto n:{"02","2.","2.000000000000000001","2e0","-0","42949672960"}) {
        auto malformed=save;
        const std::string key="\"correctionPolicy\":";
        malformed.replace(malformed.find(key)+key.size(),1,n);
        CHECK(!codec.process(sid,malformed.c_str(),1,owner) && calls==1 && !writes);
    }
    out=codec.process(sid,save.c_str(),1,owner);
    CHECK(out && std::strstr(out,R"("correctionPolicy":[2,0,2])") && writes==1 && calls==2);
    std::puts(out);
    const std::string original=out;
    CHECK(codec.process(sid,save.c_str(),10,owner)==original && writes==1 && calls==2);
    save.replace(save.find("2222"),4,"3333");
    save.insert(save.size()-2,",\"correctionPolicy\":0");
    out=codec.process(sid,save.c_str(),10,owner);
    CHECK(out && std::strstr(out,R"("status":"invalid")") && calls==2 && writes==1);
}
