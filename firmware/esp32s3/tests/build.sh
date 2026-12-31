#!/usr/bin/env bash
# CI-only configurations to exercise hardware paths. Never flash test pins.
set -euo pipefail
cd "$(dirname "$0")/.."
profile=${1:-virtual}
case "$profile" in
  signed) exec bash tests/signed.sh ;;
  virtual) expected=VIRTUAL ;;
  as5600) expected=AS5600 ;;
  ace) expected=ACE ;;
  *) exit 2 ;;
esac
defaults=sdkconfig.defaults
if [[ $profile != virtual ]]; then defaults+=";tests/$profile.defaults"; fi
build="build-ci-$profile"
mkdir -p "$build"
cp dependencies.lock "$build/expected.lock"
idf.py --version
idf.py -B "$build" -D "SDKCONFIG=$PWD/$build/sdkconfig" -D "SDKCONFIG_DEFAULTS=$defaults" build size
grep -Fx "CONFIG_LUCH_${expected}=y" "$build/sdkconfig"
grep -Fx 'CONFIG_ESPTOOLPY_FLASHSIZE_16MB=y' "$build/sdkconfig"
grep -Fx 'CONFIG_BOOTLOADER_APP_ROLLBACK_ENABLE=y' "$build/sdkconfig"
sha256sum "$build/luchclock.bin"
if [[ $profile == as5600 ]]; then
  cmp "$build/expected.lock" dependencies.lock
  json=$(find managed_components/espressif__cjson -name cJSON.c -print -quit)
  test -n "$json"
  gcc -O2 -c "$json" -o "$build/json.o"
  g++ -std=c++17 -O2 -Wall -Wextra -Werror -I"$(dirname "$json")" \
      -Icomponents/clock_link/include -Icomponents/clock_core/include -I../../src/encoder \
      components/clock_link/link.cpp components/clock_core/*.cpp tests/wire/client.cpp \
      "$build/json.o" -lm -o "$build/client"
  "$build/client" >"$build/frames.jsonl"
  g++ -std=c++17 -O2 -Wall -Wextra -Werror -I"$(dirname "$json")" \
      -Icomponents/clock_link/include -Icomponents/clock_core/include -I../../src/encoder \
      components/clock_link/*.cpp components/clock_core/*.cpp tests/wire/settings.cpp \
      "$build/json.o" -lm -o "$build/settings-wire"
  "$build/settings-wire" >"$build/settings.jsonl"
  g++ -std=c++17 -O2 -Wall -Wextra -Werror -DLUCH_TEST_OTA_JSON -I"$(dirname "$json")" \
      tests/ota.cpp "$build/json.o" -lm -o "$build/ota-test"
  "$build/ota-test"
fi
python3 -B tests/enroll_test.py
