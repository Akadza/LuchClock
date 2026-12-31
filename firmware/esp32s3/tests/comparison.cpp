// Controlled comparison. These candidates are host experiments, never GPIO policies.
#include "check.hpp"
#include "luch/plant.hpp"
#include "movement_filter.h"
#include <algorithm>
#include <array>
#include <cmath>
using namespace luch;
enum class Law { Timer, Frozen, Raw, Confirmed };
struct Score {
    double sum = 0, worst = 0, lead = 0;
    int count = 0;
    void add(double residual) {
        ++count;
        sum += std::abs(residual);
        worst = std::max(worst, std::abs(residual));
        lead = std::max(lead, -residual);
    }
};
static std::uint32_t randomStep(std::uint32_t& seed) {
    seed = seed * 1664525u + 1013904223u;
    return seed;
}
static void trial(Law law, int margin, Score& score, std::uint32_t speed, int lag,
                  int initial, int disturbance) {
    Plant motor(initial, speed);
    position_math::MovementFilter filter(motor.raw()*cfg::unit,cfg::rate,cfg::capacity,
        cfg::anomalyMs,cfg::reverseTolerance,2,cfg::initialCredit,cfg::deadband);
    std::uint32_t seed = 43u + speed + lag + initial;
    const auto period = Settings{}.encoderPollMs;
    for (Ms ms=period;ms<80000;ms+=period) {
        motor.advance(period,true);
        const int jitter = disturbance == 1 ? int(randomStep(seed)%3)-1 : 0;
        const bool spike = disturbance == 2 && ms == 1000;
        const auto raw = motor.raw(spike ? 300 : jitter);
        const bool accepted = filter.update(raw*cfg::unit,period);
        CHECK(filter.valid());
        const double current = initial + lag + ms;
        const double frozen = initial + lag;
        const double threshold = margin * double(cfg::hourMs)/cfg::counts;
        const auto target = law == Law::Frozen ? frozen : current;
        const auto measured = (law == Law::Raw ? raw*cfg::unit : filter.angle()) *
                              double(cfg::hourMs)/cfg::turn;
        // Timer assumes 5x speed, hence relative speed 4x. Others see the same samples.
        const bool stop = law==Law::Timer ? ms*4.0>=lag-threshold :
            (law==Law::Raw || accepted) && target-measured<=threshold;
        if (stop) {
            score.add(current - motor.dialMs());
            return;
        }
    }
    CHECK(false);
}
int main() {
    const char* names[] = {"timer","frozen","raw","confirmed"};
    std::puts("policy margin_counts n mean_abs_ms worst_abs_ms max_lead_ms");
    double bestMean=1e9, bestWorst=1e9;
    int bestMeanID=-1,bestWorstID=-1;
    for (auto law:{Law::Timer,Law::Frozen,Law::Raw,Law::Confirmed}) {
        for(int margin=0;margin<=5;++margin) {
            Score score;
            for (auto speed:{11000u,12000u,13000u})
                for(int lag:{15000,60000,96000,180000})
                    for(int initial:{111111,121212,181818,200004})
                        for(int disturbance=0;disturbance<3;++disturbance)
                            trial(law,margin,score,speed,lag,initial,disturbance);
            std::printf("%s %d %d %.1f %.1f %.1f\n",names[int(law)],margin,score.count,
                        score.sum/score.count,score.worst,score.lead);
            CHECK(score.count==144);
            const int id=int(law)*6+margin;
            if (score.sum<bestMean) { bestMean=score.sum; bestMeanID=id; }
            if (score.worst<bestWorst) { bestWorst=score.worst; bestWorstID=id; }
        }
    }
    CHECK(bestMeanID == int(Law::Confirmed)*6+int(cfg::stopMargin/cfg::unit));
    CHECK(bestWorstID==bestMeanID);
}
