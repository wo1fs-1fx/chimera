#!/bin/bash
# Builds Chimera for macOS (Apple Silicon), Windows and Linux into ../dist.
# Needs Go 1.24+, and on a Mac Apple's command line tools (swiftc) for the app's window. Run from
# anywhere: ./build.sh
#
#   OUT=<folder>    builds there instead of ../dist
#   ONLY=mac        builds one system's (mac, windows or linux) and makes no zips
#   SIGN=<identity> signs the Mac app with a certificate from the keychain instead of ad hoc
#   OLLAMA=no       leaves Chimera's own Ollama out of the Mac app (packaging/ollama.sh makes it: a
#                   191 MB download the first time)
set -euo pipefail
cd "$(dirname "$0")"
VERSION=$(grep -E '^const Version' main.go | sed -E 's/.*"(.*)".*/\1/')
OUT=${OUT:-../dist}
ONLY=${ONLY:-}
SIGN=${SIGN:--}
mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
# Each build says when it was made, beside the logo (build_stamp.go).
STAMP=${STAMP:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}
FLAGS=(-trimpath -ldflags "-s -w -X main.buildStamp=$STAMP")
wants() { [ -z "$ONLY" ] || [ "$ONLY" = "$1" ]; }

echo "Building Chimera $VERSION ($STAMP)"

if wants mac; then
  rm -rf "${OUT:?}/Chimera.app"
  APPDIR="$OUT/Chimera.app/Contents"
  mkdir -p "$APPDIR/MacOS" "$APPDIR/Resources"
  CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build "${FLAGS[@]}" -o "$APPDIR/MacOS/chimera" .
  # The window (window/mac): the program that opens, which starts the one above. Built off a Mac there's
  # none, and Chimera opens in Chrome, Edge or the browser as it did before 1.3.0.
  PROGRAM=chimera NODOCK=true
  if command -v xcrun >/dev/null 2>&1 && xcrun --find swiftc >/dev/null 2>&1; then
    PROGRAM=ChimeraApp NODOCK=false
    xcrun swiftc -swift-version 5 -O -whole-module-optimization ${SWIFT_FLAGS:-} -target arm64-apple-macos13.0 \
      -framework AppKit -framework WebKit -o "$APPDIR/MacOS/$PROGRAM" window/mac/Sources/*.swift
    xcrun strip -x "$APPDIR/MacOS/$PROGRAM"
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
  chmod +x "$APPDIR/MacOS/"*
  # Sign the programs, then the whole bundle (ad hoc unless SIGN names a certificate). Without this,
  # Macs that receive the app over AirDrop, Messages or a download say it's "damaged".
  if command -v codesign >/dev/null 2>&1; then
    [ "$PROGRAM" = chimera ] || codesign --force -s "$SIGN" -i local.chimera.program "$APPDIR/MacOS/chimera"
    codesign --force -s "$SIGN" "$OUT/Chimera.app"
  else
    python3 packaging/sign_macos.py "$OUT/Chimera.app"
  fi
fi

if wants windows; then
  # No console window; the icon comes from rsrc_windows_amd64.syso.
  rm -rf "${OUT:?}/windows"
  mkdir -p "$OUT/windows"
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui -X main.buildStamp=$STAMP" -o "$OUT/windows/Chimera.exe" .
fi

if wants linux; then
  rm -rf "${OUT:?}/linux"
  mkdir -p "$OUT/linux"
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build "${FLAGS[@]}" -o "$OUT/linux/chimera" .
fi

# Zips to send to friends
if [ -z "$ONLY" ]; then
  ( cd "$OUT" && rm -f Chimera-mac.zip Chimera-windows.zip Chimera-linux.tar.gz \
    && zip -qry Chimera-mac.zip Chimera.app \
    && ( cd windows && zip -q ../Chimera-windows.zip Chimera.exe ) \
    && tar --numeric-owner -czf Chimera-linux.tar.gz -C linux chimera )
  # (--numeric-owner: the archive keeps no user or group names from the computer that built it)
fi
echo "Done:"
ls -la "$OUT"
if [ -n "${NO_OLLAMA:-}" ]; then
  echo
  echo "The Mac app is without Ollama of its own, $NO_OLLAMA. It works, with an Ollama installed on the Mac."
fi
