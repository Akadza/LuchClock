#!/usr/bin/env bash
# Exercise OpenSSL with a disposable unprivileged PKI. Only root/path/ownership
# operations are adapted to the sandbox; issuance and verification are unchanged.
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
base=$(cd "$(dirname "$0")/.." && pwd)
sed -e "s|/etc/luchclock|$tmp/pki|g" \
    -e 's/\[\[ $(id -u) == 0 \]\] || usage/true/' \
    -e 's/(( uid > 0 )) || usage/true/' \
    -e 's/-o root -g root //g' -e 's/-o "$service_user" //g' \
    "$base/deploy/local-tls.sh" > "$tmp/local-tls.sh"
ca="$tmp/pki/ca-private"
tls="$tmp/pki/tls"
mkdir -p "$ca" "$tls"
# Simulate the original CA generated before the introduction of the CRL.
openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:secp384r1 -out "$ca/ca.key"
openssl req -new -x509 -key "$ca/ca.key" -sha384 -days 3650 -subj '/CN=LuchClock Local CA' \
    -addext 'basicConstraints=critical,CA:TRUE,pathlen:0' \
    -addext 'keyUsage=critical,keyCertSign,cRLSign' \
    -addext 'subjectKeyIdentifier=hash' -out "$ca/ca.crt"
openssl x509 -in "$ca/ca.crt" -outform DER -out "$tls/ca.cer"
cp "$tls/ca.cer" "$tmp/original.cer"
cp "$ca/ca.key" "$tmp/original.key"
bash "$tmp/local-tls.sh" 192.168.42.10 "$(id -un)"
cmp "$tmp/original.cer" "$tls/ca.cer"
cmp "$tmp/original.key" "$ca/ca.key"
openssl x509 -in "$tls/server.crt" -noout -ext crlDistributionPoints | grep -F 'URI:http://192.168.42.10/pki/ca.crl'
cp "$tls/server.crt" "$tmp/old.pem"
old_serial=$(openssl x509 -in "$tmp/old.pem" -noout -serial | cut -d= -f2)
cp "$tls/server.key" "$tmp/old.key"
bash "$tmp/local-tls.sh" --refresh-crl
cmp "$tmp/old.pem" "$tls/server.crt"
cmp "$tmp/old.key" "$tls/server.key"
bash "$tmp/local-tls.sh" 192.168.42.10 "$(id -un)"
cmp "$tmp/original.cer" "$tls/ca.cer"
if cmp -s "$tmp/old.pem" "$tls/server.crt"; then
    echo "Expected a new server certificate" >&2; exit 1
fi
bash "$tmp/local-tls.sh" --revoke "$old_serial"
openssl crl -inform DER -in "$tls/ca.crl" -out "$tmp/crl.pem"
openssl verify -CAfile "$tls/ca.crt" -CRLfile "$tmp/crl.pem" -crl_check -verify_ip 192.168.42.10 "$tls/server.crt"
if openssl verify -CAfile "$tls/ca.crt" -CRLfile "$tmp/crl.pem" -crl_check "$tmp/old.pem"; then
    echo "Revoked leaf accepted" >&2; exit 1
fi
echo "PASS local PKI migration, refresh, reissue and revocation"
