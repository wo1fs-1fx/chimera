#!/bin/bash
# Makes the InferSSD that Chimera's Mac app carries: one file, inferssd-<version>-darwin-arm64.tar.xz.
# build.sh runs this and puts the file into the app; inferssd_runtime.go unpacks it on the Mac when the
# first big model needs it.
#
# It's InferSSD's own release from GitHub with nothing in its files changed. Left out: its installer, and
# the Python packages that only its downloader uses (Chimera downloads models itself). Each library is in it
# once, under the name the programs ask for, and Chimera's own starter lies beside its program.
#
#   packaging/inferssd.sh          makes the file, or finds it made already, and prints where it is
#   packaging/inferssd.sh --list   prints the "files" line for ../inferssd_runtime.txt instead
#
#   FROM=<folder>                  takes InferSSD from there (a package unpacked by hand, or a build of
#                                  your own) instead of downloading it
#   CHIMERA_BUILD_CACHE=<folder>   keeps the download and the file there instead of
#                                  ~/Library/Caches/chimera-build
#
# What's in it is held to the "files" line of ../inferssd_runtime.txt: a file more, a file less or one byte
# different, and nothing is made. The download is 28 MB, once. Needs a Mac with Apple silicon.
set -euo pipefail
cd "$(dirname "$0")"
HERE=$PWD
PINS=$HERE/../inferssd_runtime.txt
CACHE=${CHIMERA_BUILD_CACHE:-$HOME/Library/Caches/chimera-build}
say() { echo "$@" >&2; }
sum() { shasum -a 256 "$1" | cut -d' ' -f1; }
# is <file> <sum>: it's there, and it's that one
is() { [ -f "$1" ] && [ "$(sum "$1")" = "$2" ]; }

VERSION=$(awk '$1 == "version" { print $2 }' "$PINS")
read -r FILE BYTES SUM <<<"$(awk '$1 == "release" && $2 == "darwin-arm64" { print $3, $4, $5 }' "$PINS")"
OUT=$CACHE/inferssd-$VERSION-darwin-arm64.tar.xz
LIST=
[ "${1:-}" = "--list" ] && LIST=1
mkdir -p "$CACHE"

# Made already, from this very list, starter and licences, and still whole.
MADEOF=$(cat "$PINS" "$HERE/inferssd/inferssd-chimera" "$HERE"/inferssd-licenses/*.txt | shasum -a 256 | cut -d' ' -f1)
if [ -z "$LIST" ] && [ -f "$OUT" ] && [ -f "$OUT.made" ] && [ "$(cat "$OUT.made")" = "$(sum "$OUT") $MADEOF" ]; then
  echo "$OUT"
  exit 0
fi

if [ "$(uname -sm)" != "Darwin arm64" ]; then # (it's asked its version below, so it has to run here)
  say "Making the Mac app's InferSSD needs a Mac with Apple silicon."
  exit 1
fi
WORK=$(mktemp -d "$CACHE/making.XXXXXX")
trap 'rm -rf "$WORK"' EXIT

FROM=${FROM:-}
if [ -z "$FROM" ]; then
  TGZ=$CACHE/$FILE
  if ! is "$TGZ" "$SUM"; then
    if ! is "$TGZ.part" "$SUM"; then
      say "Downloading InferSSD $VERSION ($((BYTES / 1000000)) MB) from its release on GitHub, this once"
      curl -fL --retry 3 --connect-timeout 30 -C - -o "$TGZ.part" "https://github.com/wici-ai/inferssd/releases/download/$VERSION/$FILE" >&2
      if ! is "$TGZ.part" "$SUM"; then
        rm -f "$TGZ.part"
        say "What came isn't the file this build expects (its SHA-256 differs), so it was thrown away."
        exit 1
      fi
    fi
    mv "$TGZ.part" "$TGZ"
  fi
  mkdir "$WORK/from"
  /usr/bin/tar -xzf - -C "$WORK/from" --strip-components 1 < "$TGZ"
  FROM=$WORK/from
fi

# The files keep their dates all the way: Python's compiled files go by them, and with others it compiles
# itself anew at the first start.
IN=$WORK/in
/usr/bin/ditto --norsrc --noextattr --noqtn "$FROM" "$IN"
rm -f "$IN/activate"
find "$IN" -name .DS_Store -delete
SITE=$(echo "$IN"/python/lib/python3.*/site-packages)
for x in "$SITE"/* "$SITE"/.[!.]*; do
  case "$(basename "$x")" in
    inferssd | inferssd-*) ;;
    *) rm -rf "$x" ;;
  esac
done
# One file a library. The programs ask for lib<name>.0.dylib: that and the short name are links to one with
# a long name.
for l in "$IN"/bin/lib*.0.dylib; do
  [ -L "$l" ] || continue
  to=$(readlink "$l")
  rm "$l"
  mv "$IN/bin/$to" "$l"
done
find "$IN/bin" -type l -delete
PY=$IN/python/bin/python3
if [ -L "$PY" ]; then
  to=$(readlink "$PY")
  find "$IN/python/bin" -type l -delete
  mv "$IN/python/bin/$to" "$PY"
fi
if [ -n "$(find "$IN" -type l)" ]; then
  say "There are links left in it, which Chimera doesn't unpack:"
  find "$IN" -type l >&2
  exit 1
fi
cp "$HERE/inferssd/inferssd-chimera" "$IN/bin/inferssd-chimera"
cp "$IN"/python/lib/python3.*/LICENSE.txt "$IN/licenses/PYTHON-LICENSE.txt"
cp "$HERE"/inferssd-licenses/*.txt "$IN/licenses/"
touch -r "$IN/engine-resources.json" "$IN/bin/inferssd-chimera" "$IN"/licenses/*
find "$IN" -type d -exec chmod 755 {} +
find "$IN" -type f -exec chmod 644 {} +
PROGRAMS=("$IN/bin/inferssd-server" "$IN"/bin/inferssd-*probe "$IN"/bin/*.dylib "$PY")
chmod 755 "$IN/bin/inferssd" "$IN/bin/inferssd-chimera" "${PROGRAMS[@]}"

# Its programs' signatures have to have come through, or macOS won't run them; and it has to answer from
# here, with a home of its own, as the version that's asked for.
codesign --verify "${PROGRAMS[@]}"
mkdir "$WORK/home"
SAYS=$(env -i HOME="$WORK/home" INFERSSD_HOME="$WORK/home" PATH=/usr/bin:/bin:/usr/sbin:/sbin "$IN/bin/inferssd-chimera" --version)
case "$SAYS" in
  "inferssd $VERSION "*) ;;
  *) say "It says it's \"$SAYS\", not $VERSION."; [ -n "$LIST" ] || exit 1 ;;
esac

( cd "$IN" && find . -type f | sed 's|^\./||' | LC_ALL=C sort > "$WORK/names"
  paste -d' ' <(xargs shasum -a 256 < "$WORK/names" | cut -d' ' -f1) <(xargs stat -f '%z %Lp %N' < "$WORK/names") ) > "$WORK/FILES"
LINE="files $(wc -l < "$WORK/FILES" | tr -d ' ') $(awk '{ s += $2 } END { printf "%d", s }' "$WORK/FILES") $(sum "$WORK/FILES")"
if [ -n "$LIST" ]; then
  echo "$LINE"
  exit 0
fi
if [ "$(grep '^files ' "$PINS")" != "$LINE" ]; then
  say "What's here isn't what inferssd_runtime.txt lists, so nothing was made. Its line would be:"
  say "  $LINE"
  exit 1
fi
cp "$WORK/FILES" "$IN/FILES"
touch -r "$IN/engine-resources.json" "$IN/FILES"

# Packed small, with nothing in it about the computer that made it.
say "Packing it (half a minute)"
( cd "$IN" && { echo FILES; cut -d' ' -f4- FILES; } | COPYFILE_DISABLE=1 /usr/bin/tar --format ustar --no-mac-metadata \
    --no-xattrs --no-acls --no-fflags --uid 0 --gid 0 --uname "" --gname "" --options xz:compression-level=9 -cJf "$WORK/out" -T - )
mv "$WORK/out" "$OUT"
echo "$(sum "$OUT") $MADEOF" > "$OUT.made"
echo "$OUT"
