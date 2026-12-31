#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
compiler=${CXX:-g++}
flags=(-std=c++17 -O2 -Wall -Wextra -Wpedantic -Werror -fsanitize=undefined -fno-sanitize-recover=all -Icomponents/clock_core/include -I../../src/encoder)
shopt -s nullglob
sources=(components/clock_core/*.cpp)
for test in tests/*.cpp; do
  "$compiler" "${flags[@]}" "$test" "${sources[@]}" -o "$tmp/test"
  "$tmp/test"
done
