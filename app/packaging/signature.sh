#!/bin/bash
# The signature Chimera's Mac app carries, the same one on every build. macOS knows an app by its signature: what a
# person allowed one build (reading Documents, say, or a drive) counts for the next. Signed ad hoc, as without this,
# each build is another app to macOS, which asks for everything again, and a Mac that's updated with nobody there
# waits for a click.
#
#   packaging/signature.sh make <file>              makes it, once: a key, and a certificate that says only "Chimera"
#   packaging/signature.sh with <file> <words...>   signs with it: codesign --force <words...>
#   packaging/signature.sh name <file>              prints what macOS knows it by, the certificate's fingerprint
#
# Nobody vouches for the certificate and no Mac has to trust it: what counts is that it stays the same. Whoever has the
# file can make an app that macOS takes for Chimera, with all its people allowed it. So keep it to yourself, out of any
# repository, and keep a copy somewhere safe: with another one in its place every Mac asks its person again.
set -euo pipefail
umask 077
SSL=/usr/bin/openssl # the Mac's own: its keychains can read what this one writes
usage() { sed -n '7,9s/^# *//p' "$0" >&2; exit 2; }
[ $# -ge 2 ] || usage
WHAT=$1 FILE=$2
shift 2
case $WHAT in with) [ $# -gt 0 ] || usage ;; make | name) [ $# = 0 ] || usage ;; *) usage ;; esac
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT

if [ "$WHAT" = make ]; then
  if [ -e "$FILE" ]; then
    echo "$FILE is there already. With another signature every Mac would ask its person again." >&2
    exit 1
  fi
  cat > "$T/what" <<'WORDS'
[req]
distinguished_name = dn
x509_extensions = v3
prompt = no
[dn]
CN = Chimera
[v3]
basicConstraints = critical,CA:false
keyUsage = critical,digitalSignature
extendedKeyUsage = critical,codeSigning
WORDS
  $SSL req -x509 -newkey rsa:3072 -sha256 -nodes -days 9000 -config "$T/what" -keyout "$T/key" -out "$T/certificate" 2>"$T/said" || { cat "$T/said" >&2; exit 1; }
  cat "$T/key" "$T/certificate" > "$T/both"
  mv -n "$T/both" "$FILE" # (readable by its owner alone: umask)
  echo "The signature is in $FILE. Keep it to yourself, and a copy somewhere safe."
  exit
fi

[ -r "$FILE" ] || { echo "There's no signature in $FILE. This makes one, once: packaging/signature.sh make $FILE" >&2; exit 1; }
NAME=$($SSL x509 -in "$FILE" -noout -fingerprint -sha1 | sed 's/.*=//; s/://g')
if [ "$WHAT" = name ]; then
  echo "$NAME"
  exit
fi

# codesign takes a key only from a keychain on its person's search list. That list stays as it is: codesign gets a home
# folder of its own for a moment, whose list has one keychain, made for this and gone after.
export HOME=$T PW
PW=$($SSL rand -hex 16)
KEYS=$T/signature.keychain-db
mkdir -p "$HOME/Library/Preferences"
trap 'security delete-keychain "$KEYS" 2>/dev/null || true; rm -rf "$T"' EXIT
$SSL pkcs12 -export -in "$FILE" -name Chimera -passout env:PW -out "$T/pair.p12"
security create-keychain -p "$PW" "$KEYS"
security set-keychain-settings "$KEYS" # (it doesn't lock itself meanwhile)
security unlock-keychain -p "$PW" "$KEYS"
security import "$T/pair.p12" -k "$KEYS" -P "$PW" -T /usr/bin/codesign >/dev/null
security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$PW" "$KEYS" >/dev/null # or macOS asks whether codesign may
security list-keychains -d user -s "$KEYS"
codesign --force --timestamp=none -s "$NAME" "$@"
