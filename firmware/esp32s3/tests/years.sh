#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
compiler=$(printenv CXX || echo g++)
"$compiler" -std=c++17 -O3 -Wall -Wextra -Wpedantic -Werror -Icomponents/clock_core/include \
  -I../../src/encoder -Itests tools/years.cpp components/clock_core/{controller,observation}.cpp -o "$tmp/years"
"$tmp/years"
