#!/bin/bash
# Makes the Ollama that Chimera's Mac app carries: one file, ollama-<version>-darwin-arm64.tar.xz.
# build.sh runs this and puts the file into the app; ollama_builtin.go unpacks it on the Mac.
#
# It's Ollama's own release from GitHub with the Intel half left out, and nothing else changed: each
# program keeps Ollama's signature (cutting one half out of a program for two kinds of Mac leaves the
# other half as it was, signature included). The server's program is called chimera-ollama in it, so
# that Ollama's own app, which stops other programs called ollama when it opens, leaves it alone.
#
#   packaging/ollama.sh          makes the file, or finds it made already, and prints where it is
#   packaging/ollama.sh --list   prints what's in it instead, for ../ollama_runtime.txt
#
#   FROM=<folder>                takes Ollama's files from there (the Contents/Resources of an
#                                Ollama.app of that version) instead of downloading them
#   CHIMERA_BUILD_CACHE=<folder> keeps the download and the file there instead of
#                                ~/Library/Caches/chimera-build
#
# What's in it is held to the list in ../ollama_runtime.txt: a file more, a file less or one byte
# different, and nothing is made. The download is 191 MB, once. Needs a Mac with Apple's command line
# tools (lipo, codesign).
set -euo pipefail
cd "$(dirname "$0")"
HERE=$PWD
PINS=$HERE/../ollama_runtime.txt
CACHE=${CHIMERA_BUILD_CACHE:-$HOME/Library/Caches/chimera-build}
say() { echo "$@" >&2; }
sum() { shasum -a 256 "$1" | cut -d' ' -f1; }

VERSION=$(awk '$1 == "version" { print $2 }' "$PINS")
read -r FILE BYTES SUM <<<"$(awk '$1 == "release" && $2 == "darwin-arm64" { print $3, $4, $5 }' "$PINS")"
OUT=$CACHE/ollama-$VERSION-darwin-arm64.tar.xz
LIST=
[ "${1:-}" = "--list" ] && LIST=1
mkdir -p "$CACHE"

# Made already, from this very list, and still whole.
PINSUM=$(sum "$PINS")
if [ -z "$LIST" ] && [ -f "$OUT" ] && [ -f "$OUT.made" ] && [ "$(cat "$OUT.made")" = "$(sum "$OUT") $PINSUM" ]; then
  echo "$OUT"
  exit 0
fi

if ! command -v lipo >/dev/null 2>&1 || ! command -v codesign >/dev/null 2>&1; then
  say "Making the Mac app's Ollama needs a Mac with Apple's command line tools (lipo, codesign)."
  exit 1
fi
WORK=$(mktemp -d "$CACHE/making.XXXXXX")
trap 'rm -rf "$WORK"' EXIT

FROM=${FROM:-}
if [ -z "$FROM" ]; then
  TGZ=$CACHE/${FILE%.*}-$VERSION.${FILE##*.}
  if [ ! -f "$TGZ" ] || [ "$(sum "$TGZ")" != "$SUM" ]; then
    say "Downloading Ollama $VERSION ($((BYTES / 1000000)) MB) from its release on GitHub, this once"
    curl -fL --retry 3 --connect-timeout 30 -C - -o "$TGZ.part" "https://github.com/ollama/ollama/releases/download/v$VERSION/$FILE" >&2
    if [ "$(sum "$TGZ.part")" != "$SUM" ]; then
      rm -f "$TGZ.part"
      say "What came isn't the file this build expects (its SHA-256 differs), so it was thrown away."
      exit 1
    fi
    mv "$TGZ.part" "$TGZ"
  fi
  mkdir "$WORK/from"
  /usr/bin/tar -xzf - -C "$WORK/from" < "$TGZ"
  FROM=$WORK/from
fi

# The programs and libraries for both kinds of Mac are cut down to Apple silicon's half. What's only
# for Intel Macs (the ggml, llama and mtmd libraries beside them) stays out: on Apple silicon those are
# inside the programs.
IN=$WORK/in
mkdir -p "$IN/licenses"
for f in ollama llama-server llama-quantize; do
  lipo -thin arm64 "$FROM/$f" -output "$IN/$f"
done
mv "$IN/ollama" "$IN/chimera-ollama"
for d in "$FROM"/mlx_metal_v*/; do
  v=$(basename "$d")
  mkdir "$IN/$v"
  for f in "$d"*; do
    [ -f "$f" ] && [ ! -L "$f" ] || continue
    if lipo -archs "$f" 2>/dev/null | grep -qw x86_64; then
      lipo -thin arm64 "$f" -output "$IN/$v/$(basename "$f")"
    else
      cp "$f" "$IN/$v/"
    fi
  done
done
for f in "$FROM"/*LICENSE* "$FROM"/*NOTICE* "$HERE"/ollama-licenses/*; do
  [ -f "$f" ] && cp "$f" "$IN/licenses/"
done
find "$IN" -type d -exec chmod 755 {} +
find "$IN" -type f -exec chmod 644 {} +
chmod 755 "$IN/chimera-ollama" "$IN/llama-server" "$IN/llama-quantize" "$IN"/mlx_metal_v*/*.dylib

# Ollama's signatures have to have come through, or macOS won't run it.
for f in "$IN/chimera-ollama" "$IN/llama-server" "$IN/llama-quantize" "$IN"/mlx_metal_v*/*.dylib; do
  codesign --verify --strict -R='anchor apple generic and certificate leaf[subject.OU] = "3MU9H2V9Y9"' "$f"
done

( cd "$IN" && find . -type f | sed 's|^\./||' | LC_ALL=C sort | while IFS= read -r f; do
    echo "mac $(sum "$f") $(stat -f '%z %Lp' "$f") $f"
  done ) > "$WORK/list"
if [ -n "$LIST" ]; then
  cat "$WORK/list"
  exit 0
fi
if ! awk '$1 == "mac"' "$PINS" | LC_ALL=C sort -k5 | diff - <(LC_ALL=C sort -k5 "$WORK/list") >&2; then
  say "Those files aren't the ones ollama_runtime.txt lists (above: < the list, > what's here), so nothing was made."
  exit 1
fi

# Packed small, with nothing in it about the computer that made it: no names, no dates of its own.
find "$IN" -exec touch -h -t 202601010000 {} +
say "Packing it (a minute or two)"
( cd "$IN" && awk '$1 == "mac" { print $5 }' "$PINS" | COPYFILE_DISABLE=1 /usr/bin/tar --format ustar --no-mac-metadata \
    --no-xattrs --no-acls --no-fflags --uid 0 --gid 0 --uname "" --gname "" --options "${XZ:-xz:compression-level=9}" -cJf "$WORK/out" -T - )
mv "$WORK/out" "$OUT"
echo "$(sum "$OUT") $PINSUM" > "$OUT.made"
echo "$OUT"
