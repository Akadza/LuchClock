#!/usr/bin/env bash
# Ephemeral CI key. No artifact or signing material leaves this container.
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:3072 -out "$tmp/sign.pem"
openssl pkey -in "$tmp/sign.pem" -pubout -out "$tmp/sign.pub"
printf 'CONFIG_SECURE_BOOT_SIGNING_KEY="%s/sign.pem"\n' "$tmp" >"$tmp/key.defaults"
idf.py -B "$tmp/build" -DSDKCONFIG="$tmp/sdkconfig" \
    -DSDKCONFIG_DEFAULTS="sdkconfig.defaults;tests/as5600.defaults;sdkconfig.ota.defaults;$tmp/key.defaults" build
grep -Fx 'CONFIG_SECURE_SIGNED_ON_UPDATE_NO_SECURE_BOOT=y' "$tmp/sdkconfig"
grep -q LUCH_OTA_SPKI "$tmp/build/compile_commands.json"
python3 -B tools/ota_preflight.py "$tmp/build" "$tmp/sign.pub" --sdkconfig "$tmp/sdkconfig"
