#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
compiler=${CXX:-g++}
flags=(-std=c++17 -O2 -Wall -Wextra -Wpedantic -Werror -fsanitize=undefined -fno-sanitize-recover=all -Icomponents/clock_core/include -I../../src/encoder)
objects=()
for source in components/clock_core/*.cpp; do
  obj="$tmp/$(basename "$source" .cpp).o"
  "$compiler" "${flags[@]}" -c "$source" -o "$obj"
  objects+=("$obj")
done
for test in tests/*.cpp; do
  "$compiler" "${flags[@]}" "$test" "${objects[@]}" -o "$tmp/test"
  "$tmp/test"
done
"$compiler" "${flags[@]}" tools/bench.cpp "${objects[@]}" -o "$tmp/bench"
"$tmp/bench" <tests/demo.txt >"$tmp/results"
grep -q 'mode=auto run=1 fault=none' "$tmp/results"
grep -q 'mode=off run=0 fault=no_motion' "$tmp/results"
tail -1 "$tmp/results" | grep -q 'mode=off run=0 fault=none'
if grep -q 'blocked or invalid' "$tmp/results"; then cat "$tmp/results"; exit 1; fi
echo 'PASS interactive virtual bench and fault recovery'
python3 -B tests/ota_preflight.py
