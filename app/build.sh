#!/bin/bash
# Builds Chimera for macOS (Apple Silicon), Windows and Linux into ../dist.
# Needs Go 1.24+, and on a Mac Apple's command line tools (swiftc) for the app's window. Run from
# anywhere: ./build.sh
#
#   OUT=<folder>    builds there instead of ../dist
#   ONLY=mac        builds one system's (mac, windows or linux) and makes no zips
#   SIGN_KEY=<file> signs the Mac app with the signature in this file, the same on every build: macOS then takes them
#                   for one app and doesn't ask its person again after an update. (packaging/signature.sh make <file>
#                   makes it, once.)
#   SIGN=<identity> signs it with a certificate from the keychain. (With neither it's signed ad hoc.)
#   OLLAMA=no       leaves Chimera's own Ollama out of the Mac app (packaging/ollama.sh makes it: a
#                   191 MB download the first time)
#   INFERSSD=no     leaves out InferSSD, which runs models bigger than the memory (packaging/inferssd.sh
#                   makes it: a 28 MB download the first time)
#   UPDATE_KEY=<file> makes an update of the builds too, signed with this key: update/, and the same as one
#                   file, Chimera-update.zip. chimera --add-update <either> puts it on a computer, and its
#                   network gets it from there. (chimera --update-key make <file> makes the key, once.)
set -euo pipefail
UPDATE_KEY=${UPDATE_KEY:-}
[ -z "$UPDATE_KEY" ] || UPDATE_KEY=$(cd "$(dirname "$UPDATE_KEY")" && pwd)/$(basename "$UPDATE_KEY")
SIGN_KEY=${SIGN_KEY:-}
[ -z "$SIGN_KEY" ] || SIGN_KEY=$(cd "$(dirname "$SIGN_KEY")" && pwd)/$(basename "$SIGN_KEY")
cd "$(dirname "$0")"
VERSION=$(grep -E '^const Version' main.go | sed -E 's/.*"(.*)".*/\1/')
OUT=${OUT:-../dist}
ONLY=${ONLY:-}
SIGN=${SIGN:--}
mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
# Each build says when it was made, beside the logo (build_stamp.go).
STAMP=${STAMP:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}
LD="-s -w -X main.buildStamp=$STAMP"
rm -rf "${OUT:?}/update" "$OUT/Chimera-update.zip" # (an earlier build's)
UPDATE_OF=()
if [ -n "$UPDATE_KEY" ]; then
  # A build takes updates signed with the keys it knows (update_keys.go): these know this one.
  TOOL=$(mktemp -d)
  trap 'rm -rf "$TOOL"' EXIT
  go build -o "$TOOL/chimera" .
  LD="$LD -X main.updateKeyExtra=$("$TOOL/chimera" --update-key public "$UPDATE_KEY")"
fi
FLAGS=(-trimpath -ldflags "$LD")
wants() { [ -z "$ONLY" ] || [ "$ONLY" = "$1" ]; }

echo "Building Chimera $VERSION ($STAMP)"

if wants mac; then
  rm -rf "${OUT:?}/Chimera.app"
  APPDIR="$OUT/Chimera.app/Contents"
  mkdir -p "$APPDIR/MacOS" "$APPDIR/Resources"
  CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build "${FLAGS[@]}" -o "$APPDIR/MacOS/chimera" .
  # The window (window/mac): the program that opens, which starts the one above. Built off a Mac there's
  # none, and Chimera opens in Chrome, Edge or the browser as it did before 1.3.0.
  PROGRAM=chimera NODOCK=true READER=
  if command -v xcrun >/dev/null 2>&1 && xcrun --find swiftc >/dev/null 2>&1; then
    PROGRAM=ChimeraApp NODOCK=false
    xcrun swiftc -swift-version 5 -O -whole-module-optimization ${SWIFT_FLAGS:-} -target arm64-apple-macos13.0 \
      -framework AppKit -framework WebKit -framework UserNotifications -framework Vision -o "$APPDIR/MacOS/$PROGRAM" window/mac/Sources/*.swift
    xcrun strip -x "$APPDIR/MacOS/$PROGRAM"
    # Its PDF reader, compiled here: a Mac without Apple's command line tools couldn't (pdf_read.go).
    READER=$(packaging/pdfread.sh "$OUT/Chimera.app")
  else
    echo "No swiftc here: this Mac app opens in a browser window, not in one of its own."
  fi
  sed -e "s/__VERSION__/$VERSION/g" -e "s/__BUILT__/$STAMP/" -e "s/__PROGRAM__/$PROGRAM/" -e "s/__NODOCK__/$NODOCK/" packaging/Info.plist > "$APPDIR/Info.plist"
  cp packaging/chimera.icns "$APPDIR/Resources/chimera.icns"
  # Ollama, so nobody has to get it themselves (ollama_builtin.go unpacks it): one file, and its
  # licences as plain files beside it. Without it Chimera uses an Ollama that's installed.
  if [ "${OLLAMA:-}" = no ]; then
    NO_OLLAMA="as asked (OLLAMA=no)"
  elif PACK=$(packaging/ollama.sh); then
    cp "$PACK" "$APPDIR/Resources/"
    mkdir "$APPDIR/Resources/ollama-licenses"
    /usr/bin/tar -xJf - -C "$APPDIR/Resources/ollama-licenses" --strip-components 1 licenses < "$PACK"
  else
    NO_OLLAMA="since packaging/ollama.sh couldn't make it (above)"
  fi
  # InferSSD, for the models bigger than a computer's memory (inferssd_runtime.go unpacks it), in the same way.
  if [ "${INFERSSD:-}" = no ]; then
    NO_INFERSSD="as asked (INFERSSD=no)"
  elif PACK=$(packaging/inferssd.sh); then
    cp "$PACK" "$APPDIR/Resources/"
    mkdir "$APPDIR/Resources/inferssd-licenses"
    /usr/bin/tar -xJf - -C "$APPDIR/Resources/inferssd-licenses" --strip-components 1 licenses < "$PACK"
  else
    NO_INFERSSD="since packaging/inferssd.sh couldn't make it (above)"
  fi
  chmod +x "$APPDIR/MacOS/"*
  # Sign the programs, then the whole bundle. Without this, Macs that receive the app over AirDrop,
  # Messages or a download say it's "damaged".
  if command -v codesign >/dev/null 2>&1; then
    sign() { if [ -n "$SIGN_KEY" ]; then packaging/signature.sh with "$SIGN_KEY" "$@"; else codesign --force -s "$SIGN" "$@"; fi; }
    [ "$PROGRAM" = chimera ] || sign -i local.chimera.program "$APPDIR/MacOS/chimera"
    [ -z "$READER" ] || sign -i local.chimera.pdfread "$READER"
    sign "$OUT/Chimera.app"
    [ -n "$SIGN_KEY" ] || [ "$SIGN" != - ] || [ -z "$UPDATE_KEY" ] || AD_HOC=1
  else
    python3 packaging/sign_macos.py "$OUT/Chimera.app"
  fi
  UPDATE_OF+=("darwin/arm64=$OUT/Chimera.app")
fi

if wants windows; then
  # No console window; the icon comes from rsrc_windows_amd64.syso.
  rm -rf "${OUT:?}/windows"
  mkdir -p "$OUT/windows"
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LD -H windowsgui" -o "$OUT/windows/Chimera.exe" .
  UPDATE_OF+=("windows/amd64=$OUT/windows/Chimera.exe")
fi

if wants linux; then
  rm -rf "${OUT:?}/linux"
  mkdir -p "$OUT/linux"
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build "${FLAGS[@]}" -o "$OUT/linux/chimera" .
  UPDATE_OF+=("linux/amd64=$OUT/linux/chimera")
fi

if [ -n "$UPDATE_KEY" ]; then
  "$TOOL/chimera" --make-update "$UPDATE_KEY" "$STAMP" "$OUT/update" "$OUT/Chimera-update.zip" "${UPDATE_OF[@]}"
fi

# Zips to send to friends
if [ -z "$ONLY" ]; then
  ( cd "$OUT" && rm -f Chimera-mac.zip Chimera-windows.zip Chimera-linux.tar.gz \
    && zip -qry Chimera-mac.zip Chimera.app \
    && ( cd windows && zip -q ../Chimera-windows.zip Chimera.exe ) \
    && COPYFILE_DISABLE=1 tar --numeric-owner -czf Chimera-linux.tar.gz -C linux chimera )
  # (--numeric-owner: the archive keeps no user or group names from the computer that built it; COPYFILE_DISABLE: nor a
  # second file "._chimera" with what macOS notes about the program)
fi
echo "Done:"
ls -la "$OUT"
if [ -n "${NO_OLLAMA:-}" ]; then
  echo
  echo "The Mac app is without Ollama of its own, $NO_OLLAMA. It works, with an Ollama installed on the Mac."
fi
if [ -n "${NO_INFERSSD:-}" ]; then
  echo
  echo "The Mac app is without InferSSD, $NO_INFERSSD. It works, but not with models bigger than the memory."
fi
if [ -n "${AD_HOC:-}" ]; then
  echo
  echo "The Mac app is signed ad hoc: after this update macOS asks again on every Mac what Chimera may read. SIGN_KEY=<file> keeps what was allowed."
fi
