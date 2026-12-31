#pragma once
#include "config.hpp"
namespace luch {
// Existing harness p1..p8 to PCF8574 P0..P7, common to ground. NOT Gray code.
// Same lookup as the original src/encoder/encoder_reader.cpp.
inline constexpr std::uint8_t aceCodes[128] = {
  127, 63, 62, 58, 56, 184, 152, 24, 8, 72, 73, 77, 79, 15, 47, 175,
  191, 159, 31, 29, 28, 92, 76, 12, 4, 36, 164, 166, 167, 135, 151, 215,
  223, 207, 143, 142, 14, 46, 38, 6, 2, 18, 82, 83, 211, 195, 203, 235,
  239, 231, 199, 71, 7, 23, 19, 3, 1, 9, 41, 169, 233, 225, 229, 245,
  247, 243, 227, 163, 131, 139, 137, 129, 128, 132, 148, 212, 244, 240, 242, 250,
  251, 249, 241, 209, 193, 197, 196, 192, 64, 66, 74, 106, 122, 120, 121, 125,
  253, 252, 248, 232, 224, 226, 98, 96, 32, 33, 37, 53, 61, 60, 188, 190,
  254, 126, 124, 116, 112, 113, 49, 48, 16, 144, 146, 154, 158, 30, 94, 95
};
constexpr unsigned aceScale=cfg::counts/128;
constexpr std::uint16_t decodeACE(std::uint8_t code) {
    for (unsigned i=0;i<128;++i) if (aceCodes[i]==code) return i*aceScale;
    return cfg::counts;
}
// Require exactly the configured sensor. A second expander is ambiguous.
constexpr bool matchesBus(bool legacy, bool asFound, unsigned expanderCount) {
    return legacy ? (!asFound && expanderCount==1) : (asFound && expanderCount==0);
}
}
