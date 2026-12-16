#!/bin/sh
# vmc-after-compact.sh: after Claude Code compacts a conversation, point the model back to the visual memory
# Chimera keeps on disk (ChimeraVMC, `chimera vmc`), so it reads the settled fixes again whatever the summary
# kept. It's a SessionStart hook with the matcher "compact": what it prints goes into the model's context.
# It prints nothing when it finds no visual memory, and it always exits 0 (a hook must never stop a session).
#
# Where it looks, without walking whole folders: each folder given as an argument, the working folder and
# the folder the session started in ($CLAUDE_PROJECT_DIR); in each, renders/vmc and .vmc (the skill's place
# and a Chimera chat's), then the same in the folders above it up to the home folder, and only if nothing
# was found that way, in the folders one level below, then two (never below the home folder or / itself,
# never through a link, not into apps, libraries or node_modules, and the second level only in small folders:
# see below()). The newest visual memory wins, by its brief.
#
# POSIX sh and the usual tools (find, date); nothing to install.

# Names sorted byte by byte: quicker than the person's language's order, and the same everywhere.
LC_ALL=C
export LC_ALL

# The newest visual memory found so far, and the file its age is judged by.
found=
found_mark=

# consider DIR: DIR is a visual memory if it holds vmc.json (Chimera writes it first and keeps it).
consider() {
	[ -f "$1/vmc.json" ] || return 0
	[ "$1" = "$found" ] && return 0
	mark=$1/brief.md
	[ -f "$mark" ] || mark=$1/vmc.json
	if [ -z "$found" ] || [ -n "$(find "$mark" -prune -newer "$found_mark" 2>/dev/null)" ]; then
		found=$1
		found_mark=$mark
	fi
}

# look_in DIR: DIR itself and the two places a project keeps one (renders/vmc, .vmc).
look_in() {
	consider "$1"
	consider "$1/renders/vmc"
	consider "$1/.vmc"
}

# look_below_in DIR: as look_in, but not through a link (a renders folder kept on an external drive,
# say): folders below aren't the session's own, and macOS may ask before anything reads another drive.
# The loops below call it only for a folder that passes a quicker test first, written out in each loop:
# most folders hold neither renders nor .vmc, and a shell function call (in bash, macOS's sh) costs more
# than the tests themselves.
look_below_in() {
	consider "$1"
	[ -L "$1/renders" ] || [ -L "$1/renders/vmc" ] || consider "$1/renders/vmc"
	[ -L "$1/.vmc" ] || consider "$1/.vmc"
}

# skip DIR: folders never listed (their contents are an app's or a library's, or huge).
skip() {
	case ${1##*/} in
	node_modules | Library | Applications | *.app | *.bundle | *.framework | *.photoslibrary | *.musiclibrary | \
		*.tvlibrary | *.fcpbundle | *.logicx | *.xcodeproj | *.xcworkspace | *.sparsebundle)
		return 0 ;;
	esac
	return 1
}

# above DIR: the folders above DIR, up to (not including) the home folder or /.
above() {
	up=$1
	i=0
	while [ "$i" -lt 8 ]; do
		up=${up%/*}
		case $up in "" | "$HOME" | /) return 0 ;; esac
		look_in "$up"
		i=$((i + 1))
	done
}

# below DIR: the folders one level below DIR (a folder of projects: each project's own renders/vmc and .vmc),
# then two levels below (a folder of folders of projects). Listing is what costs (about a millisecond for a
# thousand names), so nothing below a folder of over 5,000 names is looked at, and the second level only in a
# folder of at most 500 names, in at most 40 of its folders, each of at most 200 names: a folder bigger than
# that holds data (frames, renders, photos), not projects. A bare * lists names without following them, and
# each name is checked for a link before anything looks inside it.
below() {
	case $1 in "" | / | "$HOME") return 0 ;; esac
	set -- "$1"/*
	[ "$#" -gt 5000 ] && return 0
	for d1 in "$@"; do
		[ -L "$d1" ] && continue
		[ -d "$d1" ] || continue
		[ -f "$d1/vmc.json" ] || [ -L "$d1/renders" ] || [ -d "$d1/renders" ] || [ -L "$d1/.vmc" ] ||
			[ -d "$d1/.vmc" ] || continue
		look_below_in "$d1"
	done
	[ "$#" -gt 500 ] && return 0
	listed=0
	for d1 in "$@"; do
		[ -L "$d1" ] && continue
		[ -d "$d1" ] || continue
		skip "$d1" && continue
		listed=$((listed + 1))
		[ "$listed" -gt 40 ] && return 0
		below2 "$d1"
	done
}

# below2 DIR: DIR's folders, when it holds at most 200 names (positional parameters are the function's own).
below2() {
	set -- "$1"/*
	[ "$#" -gt 200 ] && return 0
	for d2 in "$@"; do
		[ -L "$d2" ] && continue
		[ -d "$d2" ] || continue
		[ -f "$d2/vmc.json" ] || [ -L "$d2/renders" ] || [ -d "$d2/renders" ] || [ -L "$d2/.vmc" ] ||
			[ -d "$d2/.vmc" ] || continue
		look_below_in "$d2"
	done
}

here=$(pwd -P 2>/dev/null) || here=$PWD
start=${CLAUDE_PROJECT_DIR:-}
[ "$start" = "$here" ] && start=

for d in "$@"; do look_in "${d%/}"; done
for d in "$here" "$start"; do [ -n "$d" ] && look_in "$d"; done
if [ -z "$found" ]; then
	for d in "$here" "$start"; do [ -n "$d" ] && above "$d"; done
fi
if [ -z "$found" ]; then
	for d in "$here" "$start"; do [ -n "$d" ] && below "$d"; done
fi
[ -n "$found" ] || exit 0

brief=$found/brief.md
if [ ! -f "$brief" ]; then
	case $found in
	*/renders/vmc) proj=${found%/renders/vmc} dir=renders/vmc ;;
	*/.vmc) proj=${found%/.vmc} dir=.vmc ;;
	*) proj=${found%/*} dir=${found##*/} ;;
	esac
	printf '%s\n' "Visual memory: Chimera keeps one for this work in $found, but it has no brief yet. Make it with chimera vmc brief \"$proj\" --dir $dir, then read $brief before you change anything."
	exit 0
fi

# The brief's first line names the round and the subject: "[Chimera VMC: round 12 of excavator.blend. ...]".
# Its first lines also hold what broke ("BROKEN: ..." and the lines indented under it), a round the
# ratchet didn't keep ("Round 12 wasn't kept: ...") and a part of the model that has gone back and forth
# between rounds ("BACK AND FORTH: ...", from the cube grid): those are copied out word for word, a dozen
# lines at most.
first=
broken=
nb=0
n=0
take=0
kind=
hasbroken=0
hasback=0
while IFS= read -r line || [ -n "$line" ]; do
	n=$((n + 1))
	if [ "$n" -eq 1 ]; then
		first=$line
		continue
	fi
	[ "$n" -gt 80 ] && break
	case $line in
	BROKEN* | "Round "*" wasn't kept"*) take=1 kind=broken ;;
	"BACK AND FORTH"*) take=1 kind=back ;;
	" "* | "	"*) kind= ;;
	*) take=0 kind= ;;
	esac
	if [ "$take" -eq 1 ] && [ "$nb" -lt 12 ]; then
		broken="$broken
$line"
		nb=$((nb + 1))
		case $kind in
		broken) hasbroken=1 ;;
		back) hasback=1 ;;
		esac
	fi
done <"$brief"

what=
case $first in
"[Chimera VMC: round "*)
	rest=${first#"[Chimera VMC: round "}
	round=${rest%%" of "*}
	subject=${rest#*" of "}
	subject=${subject%%". Visual memory"*}
	case $round in "" | *[!0-9]*) ;; *) what="round $round of $subject" ;; esac
	;;
esac

# How old the brief is, when this computer's date can tell (date -r FILE works on macOS, Linux and BusyBox).
age=
now=$(date +%s 2>/dev/null)
made=$(date -r "$brief" +%s 2>/dev/null)
case $now in "" | *[!0-9]*) made= ;; esac
case $made in
"" | *[!0-9]*) ;;
*)
	m=$(((now - made) / 60))
	if [ "$m" -lt 1 ]; then age="just now"
	elif [ "$m" -eq 1 ]; then age="a minute ago"
	elif [ "$m" -lt 120 ]; then age="$m minutes ago"
	elif [ "$m" -lt 2880 ]; then age="$((m / 60)) hours ago"
	else age="$((m / 1440)) days ago"
	fi
	;;
esac

pics=
for p in "$found"/brief-[0-9].png "$found"/brief-[0-9][0-9].png; do
	[ -f "$p" ] && pics="$pics${pics:+, }${p##*/}"
done

about=$what
[ -n "$age" ] && about="$about${about:+, }written $age"
[ -n "$about" ] && about=" ($about)"
printf '%s\n' "Visual memory: $brief$about. Chimera wrote it from fixed renders of the work, not from this conversation, so it still has what the summary may have lost: the fixes the person accepted (settled parts), what each round changed, and what's still open."
if [ -n "$pics" ]; then
	printf '%s\n' "Read it, and its pictures in the same folder ($pics), before you change anything, and don't change a settled part unless the person asks. The chimera-vmc skill has the round loop."
else
	printf '%s\n' "Read it before you change anything, and don't change a settled part unless the person asks. The chimera-vmc skill has the round loop."
fi
if [ -n "$broken" ]; then
	if [ "$hasbroken" -eq 1 ] && [ "$hasback" -eq 1 ]; then
		printf '%s\n' "It says a settled part broke, and that part of the work has gone back and forth between rounds. Put back what broke, or ask the person, before anything goes out, and decide which version the person wants of what went back and forth before changing it again:$broken"
	elif [ "$hasback" -eq 1 ]; then
		printf '%s\n' "It says part of the work has gone back and forth between rounds. Decide which version the person wants before changing it again, and say which in your note:$broken"
	else
		printf '%s\n' "It says a settled part broke. Put it back, or ask the person, before anything goes out:$broken"
	fi
fi
exit 0
