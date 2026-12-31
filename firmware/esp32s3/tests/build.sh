#!/usr/bin/env bash
# CI-only configurations to exercise hardware paths. Never flash test pins.
set -euo pipefail
cd "$(dirname "$0")/.."
profile=${1:-virtual}
case "$profile" in
  virtual) expected=VIRTUAL ;;
  as5600) expected=AS5600 ;;
  ace) expected=ACE ;;
  *) exit 2 ;;
esac
defaults=sdkconfig.defaults
if [[ $profile != virtual ]]; then defaults+=";tests/$profile.defaults"; fi
build="build-ci-$profile"
mkdir -p "$build"
idf.py --version
idf.py -B "$build" -D "SDKCONFIG=$PWD/$build/sdkconfig" -D "SDKCONFIG_DEFAULTS=$defaults" build size
grep -Fx "CONFIG_LUCH_${expected}=y" "$build/sdkconfig"
grep -Fx 'CONFIG_ESPTOOLPY_FLASHSIZE_16MB=y' "$build/sdkconfig"
grep -Fx 'CONFIG_BOOTLOADER_APP_ROLLBACK_ENABLE=y' "$build/sdkconfig"
sha256sum "$build/luchclock.bin"
