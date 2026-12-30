#!/usr/bin/env bash
# Local PKI. Existing CA files are never replaced. Serialize root-only PKI
# writes; the web process receives only the leaf key and public certificates/CRL.
set -euo pipefail
umask 077
usage() {
    echo "Usage: sudo bash deploy/local-tls.sh PRIVATE_IPV4 SERVICE_USER | --refresh-crl | --revoke SERIAL_HEX" >&2
    exit 1
}
[[ $(id -u) == 0 ]] || usage
mode=issue
if [[ $# == 1 && $1 == --refresh-crl ]]; then
    mode=refresh
elif [[ $# == 2 && $1 == --revoke ]]; then
    mode=revoke
    serial=${2^^}
    [[ $serial =~ ^[0-9A-F]{1,40}$ ]] || usage
elif [[ $# == 2 ]]; then
    ip=$1
    service_user=$2
    [[ $service_user =~ ^[a-zA-Z0-9._-]+$ ]] || usage
    uid=$(id -u "$service_user")
    (( uid > 0 )) || usage
    [[ $ip =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]] || usage
    IFS=. read -r a b c d <<< "$ip"
    for part in "$a" "$b" "$c" "$d"; do
        [[ $part == 0 || $part != 0* ]] && (( part <= 255 )) || usage
    done
    (( a == 10 || (a == 172 && b >= 16 && b <= 31) || (a == 192 && b == 168) )) || usage
else
    usage
fi
command -v openssl >/dev/null
command -v flock >/dev/null
ca=/etc/luchclock/ca-private
tls=/etc/luchclock/tls
install -d -o root -g root -m 0700 "$ca"
install -d -o root -g root -m 0755 "$tls"
exec 9>"$ca/.lock"
flock -x 9
tmp=$(mktemp -d "$ca/.stage.XXXXXX")
pub=$(mktemp -d "$tls/.stage.XXXXXX")
trap 'rm -rf -- "$tmp" "$pub"' EXIT
if [[ $mode == issue && ! -e $ca/ca.key && ! -e $ca/ca.crt ]]; then
    [[ ! -e $tls/ca.cer && ! -e $ca/index.txt ]] || { echo "Existing PKI state; restore CA files" >&2; exit 1; }
    openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:secp384r1 -out "$tmp/ca.key"
    openssl req -new -x509 -key "$tmp/ca.key" -sha384 -days 3650 -subj '/CN=LuchClock Local CA' \
        -addext 'basicConstraints=critical,CA:TRUE,pathlen:0' \
        -addext 'keyUsage=critical,keyCertSign,cRLSign' \
        -addext 'subjectKeyIdentifier=hash' -out "$tmp/ca.crt"
    install -o root -g root -m 0600 "$tmp/ca.key" "$ca/ca.key"
    install -o root -g root -m 0600 "$tmp/ca.crt" "$ca/ca.crt"
fi
[[ -s $ca/ca.key && -s $ca/ca.crt ]] || { echo "Incomplete CA files; restore them before continuing" >&2; exit 1; }
openssl x509 -in "$ca/ca.crt" -outform DER -out "$tmp/ca.cer"
if [[ -e $tls/ca.cer ]] && ! cmp -s "$tmp/ca.cer" "$tls/ca.cer"; then
    echo "Existing public CA does not match private CA; refusing to replace trust anchor" >&2
    exit 1
fi
# Migrate the original CA to an issuance index without changing its key/cert.
if [[ $mode == issue && ! -e $ca/index.txt && ! -e $ca/crlnumber && ! -e $ca/issued ]]; then
    install -d -o root -g root -m 0700 "$ca/issued"
    : > "$ca/index.txt"
    printf 'unique_subject = no\n' > "$ca/index.txt.attr"
    printf '1000\n' > "$ca/serial"
    printf '1000\n' > "$ca/crlnumber"
fi
[[ -f $ca/index.txt && -s $ca/crlnumber && -s $ca/serial && -d $ca/issued ]] ||
    { echo "Incomplete issuance database; restore it before continuing" >&2; exit 1; }
cat > "$tmp/ca.cnf" <<CONF
[ca]
default_ca = local
[local]
database = $ca/index.txt
new_certs_dir = $ca/issued
certificate = $ca/ca.crt
private_key = $ca/ca.key
serial = $ca/serial
crlnumber = $ca/crlnumber
default_md = sha256
default_days = 365
default_crl_days = 7
unique_subject = no
policy = policy_server
copy_extensions = none
crl_extensions = crl_ext
[policy_server]
commonName = supplied
[crl_ext]
authorityKeyIdentifier = keyid:always
CONF
if [[ $mode == issue ]]; then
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
crlDistributionPoints=URI:http://$ip/pki/ca.crl
EXT
    openssl ca -batch -config "$tmp/ca.cnf" -rand_serial -notext -extfile "$tmp/server.ext" \
        -extensions server -in "$tmp/server.csr" -out "$tmp/server.crt"
elif [[ $mode == revoke ]]; then
    [[ -f $ca/issued/$serial.pem ]] || { echo "Unknown issued serial" >&2; exit 1; }
    openssl ca -batch -config "$tmp/ca.cnf" -revoke "$ca/issued/$serial.pem"
fi
# The signed CRL is published as DER via HTTP; atomic rename avoids partial reads.
openssl ca -batch -config "$tmp/ca.cnf" -gencrl -out "$tmp/ca.crl.pem"
openssl crl -in "$tmp/ca.crl.pem" -CAfile "$ca/ca.crt" -verify -noout
openssl crl -in "$tmp/ca.crl.pem" -outform DER -out "$tmp/ca.crl"
if [[ $mode == issue ]]; then
    openssl verify -CAfile "$ca/ca.crt" -CRLfile "$tmp/ca.crl.pem" -crl_check -purpose sslserver -verify_ip "$ip" "$tmp/server.crt"
    install -o "$service_user" -m 0600 "$tmp/server.key" "$pub/server.key"
    install -o root -g root -m 0644 "$tmp/server.crt" "$pub/server.crt"
    install -o root -g root -m 0644 "$ca/ca.crt" "$pub/ca.crt"
    install -o root -g root -m 0644 "$tmp/ca.cer" "$pub/ca.cer"
fi
install -o root -g root -m 0644 "$tmp/ca.crl" "$pub/ca.crl"
mv -f "$pub/ca.crl" "$tls/ca.crl"
if [[ $mode == issue ]]; then
    for name in server.key server.crt ca.crt ca.cer; do
        mv -f "$pub/$name" "$tls/$name"
    done
    sha256sum "$tls/ca.cer"
    echo "HTTPS certificate installed. Import only the public CA certificate on trusted clients."
fi
openssl crl -in "$tls/ca.crl" -inform DER -noout -lastupdate -nextupdate
