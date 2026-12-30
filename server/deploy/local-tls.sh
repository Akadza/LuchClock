#!/usr/bin/env bash
# Generate a dedicated local CA and a server certificate for a private IPv4.
# Run as root; the CA key remains root-only, the leaf key belongs to the service.
set -euo pipefail
umask 077
if [[ $# != 2 || $(id -u) != 0 ]]; then
    echo "Usage: sudo bash deploy/local-tls.sh PRIVATE_IPV4 SERVICE_USER" >&2
    exit 1
fi
ip=$1
service_user=$2
[[ $service_user =~ ^[a-zA-Z0-9._-]+$ ]] || { echo "Invalid service user" >&2; exit 1; }
uid=$(id -u "$service_user")
(( uid > 0 )) || { echo "Invalid non-root service user" >&2; exit 1; }
[[ $ip =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]] || { echo "Invalid IPv4 address" >&2; exit 1; }
IFS=. read -r a b c d <<< "$ip"
for part in "$a" "$b" "$c" "$d"; do
    [[ $part == 0 || $part != 0* ]] && (( part <= 255 )) || { echo "Invalid IPv4 octet" >&2; exit 1; }
done
(( a == 10 || (a == 172 && b >= 16 && b <= 31) || (a == 192 && b == 168) )) || { echo "Use an RFC1918 private address" >&2; exit 1; }
command -v openssl >/dev/null
ca=/etc/luchclock/ca-private
tls=/etc/luchclock/tls
install -d -o root -g root -m 0700 "$ca"
install -d -o root -g root -m 0755 "$tls"
tmp=$(mktemp -d "$ca/.stage.XXXXXX")
trap 'rm -rf -- "$tmp"' EXIT
if [[ ! -e $ca/ca.key && ! -e $ca/ca.crt ]]; then
    openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:secp384r1 -out "$tmp/ca.key"
    openssl req -new -x509 -key "$tmp/ca.key" -sha384 -days 3650 -subj '/CN=LuchClock Local CA' \
        -addext 'basicConstraints=critical,CA:TRUE,pathlen:0' \
        -addext 'keyUsage=critical,keyCertSign,cRLSign' \
        -addext 'subjectKeyIdentifier=hash' -out "$tmp/ca.crt"
    install -o root -g root -m 0600 "$tmp/ca.key" "$ca/ca.key"
    install -o root -g root -m 0600 "$tmp/ca.crt" "$ca/ca.crt"
fi
[[ -s $ca/ca.key && -s $ca/ca.crt ]] || { echo "Incomplete CA files; restore them before continuing" >&2; exit 1; }
openssl x509 -in "$ca/ca.crt" -noout -checkend 31622400
openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:prime256v1 -out "$tmp/server.key"
openssl req -new -key "$tmp/server.key" -subj "/CN=$ip" -out "$tmp/server.csr"
cat > "$tmp/server.ext" <<EXT
[server]
basicConstraints=critical,CA:FALSE
keyUsage=critical,digitalSignature
extendedKeyUsage=serverAuth
subjectAltName=IP:$ip
subjectKeyIdentifier=hash
authorityKeyIdentifier=keyid,issuer
EXT
openssl x509 -req -in "$tmp/server.csr" -CA "$ca/ca.crt" -CAkey "$ca/ca.key" \
    -set_serial "0x$(openssl rand -hex 16)" -days 365 -sha256 -extfile "$tmp/server.ext" -extensions server -out "$tmp/server.crt"
openssl verify -CAfile "$ca/ca.crt" -purpose sslserver -verify_ip "$ip" "$tmp/server.crt"
openssl x509 -in "$ca/ca.crt" -outform DER -out "$tmp/ca.cer"
install -o "$service_user" -m 0600 "$tmp/server.key" "$tls/server.key"
install -o root -g root -m 0644 "$tmp/server.crt" "$tls/server.crt"
install -o root -g root -m 0644 "$ca/ca.crt" "$tls/ca.crt"
install -o root -g root -m 0644 "$tmp/ca.cer" "$tls/ca.cer"
sha256sum "$tls/ca.cer"
echo "HTTPS certificate installed. Import only the public CA certificate on trusted clients."
