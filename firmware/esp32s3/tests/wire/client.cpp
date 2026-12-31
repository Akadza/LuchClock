#include "../check.hpp"
#include "luch/link.hpp"
#include <cstring>

using namespace luch;
int main() {
    CHECK(std::strcmp(v1::notice({0,Event::LostHour,1}).level,"critical")==0);
    CHECK(std::strcmp(v1::notice({0,Event::LostHour,0}).level,"warning")==0);
    v1::Session s;
    constexpr auto boot="abcd0123456789abcdef0123456789ab";
    constexpr auto welcome=R"({"protocol_version":1,"session_id":"11111111111111111111111111111111"})";
    CHECK(!s.hello("x","v2") && !s.hello(boot,"bad\""));
    CHECK(s.hello(boot,"2.0.0-dev.1"));
    std::puts(s.body());
    CHECK(!s.accept("{}") && !s.accept("{") && !s.accept("[]"));
    CHECK(s.accept(welcome) && s.established());
    Controller c;
    auto e=v1::notice(*c.journal().recent(0));
    CHECK(s.exchange(v1::snapshot(c),&e));
    std::puts(s.body());
    CHECK(std::strstr(s.body(),"\"raw_angle\":null"));
    CHECK(!s.accept(R"({"protocol_version":1,"ack_sequence":2,"event_ack":1,"commands":[]})"));
    CHECK(!s.accept(R"({"protocol_version":1,"ack_sequence":1,"event_ack":7,"commands":[]})"));
    CHECK(s.confirmed()==0);
    for (Ms at:{25u,50u}) {
        Sample sample{at,0,0x20,true};
        Reference t{at+60000,at};
        c.tick(at,&sample,&t);
    }
    CHECK(c.hour(0));
    CHECK(s.exchange(v1::snapshot(c),&e));
    std::puts(s.body());
    CHECK(std::strstr(s.body(),"\"error_seconds\":-60"));
    CHECK(s.accept(R"({"protocol_version":1,"ack_sequence":2,"event_ack":1,"commands":[{"id":"0123456789abcdef0123456789abcdef","kind":"ping"}]})"));
    CHECK(s.confirmed()==1 && !s.accept(welcome));
    CHECK(s.exchange(v1::snapshot(c),nullptr));
    std::puts(s.body());
    CHECK(std::strstr(s.body(),R"("status":"ok")"));
    CHECK(!s.accept(R"({"protocol_version":1,"ack_sequence":3,"event_ack":1,"commands":[]})"));
    CHECK(s.accept(R"({"protocol_version":1,"ack_sequence":3,"event_ack":1,"result_ack":"0123456789abcdef0123456789abcdef","commands":[{"id":"0123456789abcdef0123456789abcdef","kind":"forward"}]})"));
    CHECK(s.exchange(v1::snapshot(c),nullptr));
    std::puts(s.body());
    CHECK(!c.running() && std::strstr(s.body(),R"("status":"unsupported")"));
    s.reconnect();
    CHECK(s.hello(boot,"2.0.0-dev.1") && s.accept(welcome));
    e=v1::notice({0,Event::Faulted,unsigned(Fault::Encoder)});
    CHECK(s.exchange(v1::snapshot(c),&e));
    std::puts(s.body());
    CHECK(s.confirmed()==1 && !std::strstr(s.body(),"command_id"));
    CHECK(s.accept(R"({"protocol_version":1,"ack_sequence":5,"event_ack":2,"commands":[]})"));
    CHECK(s.confirmed()==2);
}
