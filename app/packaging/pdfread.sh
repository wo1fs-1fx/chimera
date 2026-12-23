#!/bin/bash
# Compiles Chimera's PDF reader (../pdf_read.swift) into the Mac app: a Mac without Apple's command line
# tools can't compile it itself (pdf_read.go), and nobody should have to get those to read a PDF.
#
#   packaging/pdfread.sh <Chimera.app>   makes Contents/Helpers/pdfread-<its source's hash> in it, and
#                                        prints where it is
#
# It's in Helpers and not beside the program: started from Contents/MacOS it would count as the app
# itself, and macOS's PDF code then registers it as an app, which the sandbox it runs in doesn't let it
# (it aborts, macOS 26.2).
#
# For Apple silicon and macOS 13 or newer, as the app is. macOS 26's document reader, whose tables come
# back as rows, is only asked for where it is. Needs Apple's command line tools (swiftc).
set -euo pipefail
APP=$(cd "$1" && pwd)
cd "$(dirname "$0")/.."
mkdir -p "$APP/Contents/Helpers"
OUT=$APP/Contents/Helpers/pdfread-$(shasum -a 256 pdf_read.swift | cut -c1-12)
DOCUMENTS="-D CHIMERA_DOCUMENTS"
SDK=$(xcrun --sdk macosx --show-sdk-version)
if [ "${SDK%%.*}" -lt 26 ]; then
  DOCUMENTS=
  echo "This Mac's SDK is macOS $SDK's: the PDF reader is made without macOS 26's document reader, so a table in a scanned page comes back as lines, not rows." >&2
fi
# shellcheck disable=SC2086 # (two words, or none)
xcrun swiftc -swift-version 5 -O $DOCUMENTS -target arm64-apple-macos13.0 -o "$OUT" pdf_read.swift >&2
xcrun strip -x "$OUT" >&2
echo "$OUT"
