#include "check.hpp"
#include "luch/group.hpp"

using namespace luch;
using namespace luch::group;
namespace {
constexpr Ms noon = cfg::cycleMs * 50000;
constexpr std::uint16_t raw[] = {4095,4060,20,48};
constexpr unsigned physical[] = {11,11,0,0};

// Oracle: enumerate all 12 positions without rounding the angle to seconds.
void arithmetic() {
    constexpr Ms limit = cfg::maxCorrectionMs - cfg::gapMs - cfg::clockJumpMs;
    for (unsigned h=0; h<12; ++h) for (unsigned a=0; a<cfg::turn; a+=cfg::unit) {
        const Ms at = h*cfg::hourMs + a*cfg::hourMs/cfg::turn;
        for (auto k : {Ms(0),limit-1,limit,limit+1,cfg::hourMs/2,cfg::hourMs-1}) {
            for (auto wall : {noon+at+k,noon+at-k}) {
                unsigned expected = unknown;
                for (unsigned j=0; j<12; ++j) {
                    const Ms p = (j*cfg::turn+a)*cfg::hourMs;
                    const Ms t = wall%cfg::cycleMs*cfg::turn;
                    const Ms delta = p>t ? p-t : t-p;
                    if (delta<=limit*cfg::turn || cfg::cycleMs*cfg::turn-delta<=limit*cfg::turn) {
                        CHECK(expected==unknown);
                        expected = j;
                    }
                }
                CHECK(referenceHour(a,wall)==expected);
            }
        }
    }
}

Record configured() {
    Record r;
    r.settings.groupEnabled=1;
    r.calibrated=true;
    return r;
}

void tick(Controller& c, Ms at, unsigned angle, Ms wall=0) {
    const Sample s{at,std::uint16_t(angle),cfg::magnetGood,true};
    const Reference ref{wall,at};
    c.tick(at,&s,wall ? &ref : nullptr);
}
constexpr Peer peer(unsigned i) {
    return {std::uint8_t(i+1),{std::uint8_t(10+i)},{std::uint8_t(20+i)}};
}

// Four actors, independent boot times. The wall crosses 11:59:59 -> 00:00:00
// during the first round, while some hands are early and some late.
struct Network {
    Controller c[4] = {Controller(configured()), Controller(configured()),
                       Controller(configured()), Controller(configured())};
    Consensus v[4] = {{1,{31}}, {2,{32}}, {3,{33}}, {4,{34}}};
    Ms serial = 0, t = 900;
    static Ms mono(unsigned i, Ms instant) { return instant + i*123456; }
    explicit Network(unsigned missingHours=0) {
        for (unsigned i=0; i<4; ++i) {
            tick(c[i],mono(i,t-50),raw[i],noon-150);
            tick(c[i],mono(i,t-25),raw[i]);
            if (!(missingHours & (1u<<i))) CHECK(c[i].hour(physical[i]));
            for (unsigned j=0; j<4; ++j) if (j!=i) CHECK(v[i].bind(peer(j)));
        }
    }
    void shift(unsigned i) { CHECK(c[i].hour((physical[i]+1)%12)); }

    std::array<Decision,4> exchange(unsigned senders=15, Ms spacing=minSpacing) {
        Request req[4];
        std::array<Decision,4> out;
        ++serial;
        for (unsigned i=0; i<4; ++i) {
            for (auto at=c[i].now()+25; at<mono(i,t); at+=25) tick(c[i],at,raw[i]);
            c[i].tick(mono(i,t));
            req[i]=v[i].begin(c[i]);
            CHECK(req[i].round);
        }
        for (unsigned j=0; j<4; ++j) {
            const auto sent = t+50*j;
            tick(c[j],mono(j,sent),raw[j]);
            if (!(senders & (1u<<j))) continue;
            const auto r=capture(c[j]);
            CHECK(r.eligible);
            for (unsigned i=0; i<4; ++i) if (i!=j) {
                const Reply reply{peer(j),req[i],serial,r};
                CHECK(v[i].observe(peer(j),reply,mono(i,sent+10)));
                CHECK(!v[i].observe(peer(j),reply,mono(i,sent+11)));
            }
        }
        for (unsigned i=0; i<4; ++i) {
            c[i].tick(mono(i,t+180));
            const auto rev=c[i].journal().revision();
            out[i]=v[i].finish(c[i]);
            CHECK(c[i].journal().revision()==rev && c[i].mode()==Mode::Off && !c[i].running());
        }
        t+=spacing;
        return out;
    }
};

void quorum() {
    Network n;
    for (auto d:n.exchange()) CHECK(d.state==State::Active && d.valid==15 && d.agree==15);
    n.shift(3);
    for (unsigned k=1; k<=confirmations; ++k) {
        const auto all=n.exchange();
        for (unsigned i=0; i<4; ++i) {
            const auto d=all[i];
            CHECK(d.state==State::Active && d.valid==15 && d.agree==7);
            CHECK(d.streak==(i==3 ? k : 0));
            CHECK(d.candidateHour==(i==3 && k==confirmations ? 0 : unknown));
        }
    }
    CHECK(n.c[3].sensor().position()/cfg::turn==1); // advice has no side effects
    n.shift(2);
    for (auto d:n.exchange()) CHECK(d.state==State::Ambiguous && !d.agree && !d.streak);
    CHECK(n.exchange(7)[0].state==State::Ambiguous); // 2:1
    n.shift(1);
    n.shift(0);
    for (auto d:n.exchange()) CHECK(d.state==State::Fault && d.agree==15 && d.candidateHour==unknown);
    Network m(8); // lost hour, still healthy and stationary
    for (unsigned k=0; k<confirmations; ++k) m.exchange();
    CHECK(m.exchange()[3].candidateHour==0 && !m.c[3].sensor().known());
    CHECK(m.exchange(3)[3].state==State::Suspended);
    CHECK(m.exchange()[3].streak==1);
    CHECK(m.exchange(7)[0].agree==7); // absent fourth controller not necessary
    m.v[3].unbind(1);
    auto replacement=peer(0);
    ++replacement.boot[0]; // duplicate boot identity
    CHECK(!m.v[3].bind(replacement));
    replacement.boot[0]=51;
    replacement.session[0]=61;
    CHECK(m.v[3].bind(replacement));
    auto req=m.v[3].begin(m.c[3]);
    const Reply retired{peer(0),req,100,capture(m.c[0])};
    CHECK(!m.v[3].observe(peer(0),retired,m.c[3].now()));
    CHECK(!m.v[3].observe(replacement,retired,m.c[3].now()));
    auto fresh=retired;
    fresh.sender=replacement;
    CHECK(m.v[3].observe(replacement,fresh,m.c[3].now()));
    CHECK(m.v[3].finish(m.c[3]).state==State::Suspended);
    Network seam(1);
    for (unsigned k=0; k<confirmations+1; ++k)
        CHECK(seam.exchange()[0].candidateHour==unknown); // 4095 at hour seam
}

// Sparse bench for the protocol only. Reintroduce independent ground truth
// after each one-hour observation gap, preserving monotonic clocks and sessions.
void hourlyBoundaries() {
    constexpr Ms epoch = 1798761600000ULL; // 2027-01-01 on the local civil scale
    Network n;
    for (Ms k=0;k<3653*24;++k) {
        const auto boundary = epoch+k*cfg::hourMs;
        const unsigned scenario = k/12%4, a = k/48%4;
        n.t=(k+1)*cfg::hourMs;
        for (unsigned i=0; i<4; ++i) {
            tick(n.c[i],n.mono(i,n.t-50),raw[i],boundary-150);
            tick(n.c[i],n.mono(i,n.t-25),raw[i]);
            const auto wrong = (scenario==1 && i==a) || (scenario==2 && (i+a)%2==0);
            CHECK(n.c[i].hour((physical[i]+k+wrong)%12));
        }
        const auto all=n.exchange(scenario==3 ? 15^(1u<<a) : 15);
        for (unsigned i=0; i<4; ++i) {
            const auto& d=all[i];
            unsigned mask = 15;
            if (scenario==1 || (scenario==3 && i!=a)) mask^=1u<<a;
            if (scenario==2) mask=0;
            CHECK(d.state==(scenario==2 ? State::Ambiguous : State::Active));
            CHECK(d.agree==mask && d.candidateHour==unknown);
        }
    }
}

// Every combination of known hours and unknowns, 13^4 cases.
void allSplits() {
    Controller local(configured());
    Consensus v(4,{42});
    for (unsigned i=0;i<3;++i) CHECK(v.bind(peer(i)));
    tick(local,25,48,noon);
    tick(local,50,48);
    Ms n=0;
    for (unsigned own=0;own<=unknown;++own) {
        if (own!=unknown) CHECK(local.hour(own));
        else {
            local=Controller(configured());
            tick(local,50+n-1,48,noon+50+n-1);
            tick(local,50+n,48);
        }
        for (unsigned code=0;code<13*13*13;++code) {
            ++n;
            tick(local,50+n,48);
            const auto req=v.begin(local);
            unsigned hist[13]{};
            ++hist[own];
            auto value=code;
            for (unsigned i=0;i<3;++i) {
                auto r=capture(local);
                ++hist[r.hour=value%13];
                value/=13;
                CHECK(v.observe(peer(i),Reply{peer(i),req,n,r},local.now()));
            }
            const auto d=v.finish(local);
            auto state=hist[unknown]>=2 ? State::Suspended : State::Ambiguous;
            for (unsigned h=0;h<unknown;++h) if (hist[h]>=3) state=h ? State::Fault : State::Active;
            CHECK(d.state==state && d.candidateHour==unknown);
        }
    }
}

void transport() {
    Network n;
    auto& c=n.c[3];
    auto& v=n.v[3];
    auto req=v.begin(c);
    CHECK(!v.bind(peer(3)) && !v.bind({}) && !v.bind(peer(0)));
    const Reply r{peer(0),req,9,capture(n.c[0])};
    auto invalid=[&](Reply bad){ CHECK(!v.observe(peer(0),bad,c.now())); };
    auto x=r;
    CHECK(!v.observe(peer(1),r,c.now()));
    ++x.request.round; invalid(x);
    x=r; ++x.request.epoch[0]; invalid(x);
    x=r; --x.request.receiver; invalid(x);
    x=r; ++x.protocol; invalid(x);
    x=r; x.reading.eligible=false; invalid(x);
    x=r; x.serial=0; invalid(x);
    auto p=peer(0);
    ++p.session[0]; CHECK(!v.observe(p,r,c.now()));
    p=peer(0); ++p.boot[0]; CHECK(!v.observe(p,r,c.now()));
    CHECK(!v.observe(peer(0),r,c.now()-1));
    CHECK(!v.observe(peer(0),r,c.now()+cfg::exchangeMs+1));
    CHECK(v.observe(peer(0),r,c.now()));
    invalid(r);
    CHECK(v.finish(c).state==State::Suspended);
    CHECK(v.finish(c).state==State::Suspended);
    x=r;
    x.request=v.begin(c);
    invalid(r);
    invalid(x);
    ++x.serial; invalid(x); // repeated sample
    ++x.reading.sampleAt;
    CHECK(v.observe(peer(0),x,c.now()));
    v.unbind(2);
    CHECK(v.finish(c).state==State::Suspended);
    Consensus reboot(4,{55});
    CHECK(reboot.bind(peer(0)));
    CHECK(reboot.begin(c).round==0);
    CHECK(reboot.bind(peer(1)));
    CHECK(reboot.begin(c).round==r.request.round);
    CHECK(!reboot.observe(peer(0),r,c.now()));
    Consensus emptyEpoch(4,{}), invalidId(5,{1});
    for (auto* broken:{&emptyEpoch,&invalidId}) {
        CHECK(broken->bind(peer(0)) && broken->bind(peer(1)));
        CHECK(broken->begin(c).round==0);
    }
    CHECK(c.apply({}));
    CHECK(!capture(c).eligible && !v.begin(c).round && v.finish(c).state==State::Standalone);
    CHECK(c.apply(configured().settings));
    x.request=v.begin(c);
    CHECK(!x.request.round && !v.observe(peer(0),x,c.now())); // must rebind
}

void limits() {
    auto decision=[](Ms age,Ms elapsed,Ms skew,unsigned h=0) {
        Network n;
        auto& c=n.c[3]; auto& v=n.v[3];
        const auto q=v.begin(c);
        auto r=capture(c);
        r.wall-=age;
        r.age=age;
        r.wall+=skew;
        r.hour=h;
        for (unsigned j=0;j<3;++j) v.observe(peer(j),Reply{peer(j),q,1,r},c.now());
        c.tick(c.now()+elapsed);
        return v.finish(c);
    };
    constexpr Ms age=cfg::gapMs-cfg::exchangeMs;
    CHECK(decision(age-1,cfg::exchangeMs,0).state==State::Active);
    CHECK(decision(age,cfg::exchangeMs,0).state==State::Suspended);
    CHECK(decision(0,cfg::exchangeMs+1,0).state==State::Suspended);
    CHECK(decision(0,0,cfg::clockJumpMs).state==State::Active);
    CHECK(decision(0,0,cfg::clockJumpMs+1).state==State::Suspended);
    CHECK(decision(0,0,0,255).state==State::Suspended);
    CHECK(decision(UINT64_MAX,0,0).state==State::Suspended);
    Network n(8);
    CHECK(n.exchange(15,minSpacing-1)[3].streak==1);
    CHECK(n.exchange(15,cfg::gapMs+1)[3].streak==1);
    CHECK(n.exchange()[3].streak==1);
    auto& c=n.c[3];
    CHECK(c.setMode(Mode::Manual));
    CHECK(!capture(c).eligible);
    for (unsigned i=0;i<cfg::transitionMs/25;++i) tick(c,c.now()+25,raw[3]);
    CHECK(c.forward() && !capture(c).eligible);
    CHECK(n.v[3].begin(c).round);
    CHECK(n.v[3].finish(c).candidateHour==unknown && c.running());
    const Sample invalid{c.now()+10,0,0,false};
    c.tick(invalid.at,&invalid);
    CHECK(!capture(c).eligible && n.v[3].finish(c).state==State::Fault);
    auto r=configured();
    r.calibrated=false;
    Controller uncalibrated(r);
    tick(uncalibrated,25,5,noon);
    tick(uncalibrated,50,5);
    CHECK(uncalibrated.healthy() && !capture(uncalibrated).eligible);
    r=configured();
    r.settings.ntpStaleSec=60;
    Controller stale(r);
    tick(stale,25,5,noon);
    tick(stale,60000,5);
    tick(stale,60024,5);
    CHECK(capture(stale).eligible);
    tick(stale,60025,5);
    CHECK(stale.healthy() && !capture(stale).eligible);
}
}

int main() {
    arithmetic();
    quorum();
    allSplits();
    hourlyBoundaries();
    transport();
    limits();
    std::puts("PASS group: 12x4096 phases, 13^4 splits, 87,672 hourly boundaries, 4 actors");
}
