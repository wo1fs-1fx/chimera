package main

// The Trash, on each system (organize_files, engine_tools_files.go): nothing a model puts away is deleted for
// good. On a Mac with macOS 15 or newer Apple's own trash program does it, and says where the thing went; on an
// older one the same call of macOS's, through osascript, which doesn't say. On Linux it's the desktops' shared
// rules for a trash folder, on Windows the Recycle Bin (files_trash_windows.go). Where there's no Trash, on a
// network's disk say, nothing is put away.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// putInTrash puts a file or a folder in the Trash, and says where it's there ("" where the system doesn't say).
// Tests have a Trash of their own.
var putInTrash = systemTrash

var macTrash = "/usr/bin/trash" // a test has one of its own

var errNoTrash = errors.New("that disk has no Trash, and Chimera deletes nothing for good")

func systemTrash(ctx context.Context, full string) (string, error) {
	if os.Getenv("CHIMERA_TEST_QUIET") != "" { // a test copy keeps out of the person's own Trash
		return trashByRules(full, homeDir(), "", time.Now())
	}
	switch runtime.GOOS {
	case "darwin":
		return trashOnMac(ctx, full)
	case "windows":
		return trashOnWindows(full)
	}
	return trashByRules(full, homeDir(), os.Getenv("XDG_DATA_HOME"), time.Now())
}

func trashOnMac(ctx context.Context, full string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	in, err := holdFolder(filepath.Dir(full)) // Apple's program goes by the path: it has to be right just before
	if err != nil {
		return "", err
	}
	defer in.close()
	var out []byte
	if fileExists(macTrash) {
		out, err = exec.CommandContext(ctx, macTrash, "-v", "-s", full).Output()
	} else {
		out, err = exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", `ObjC.import("Foundation");
function run(argv) { return String($.NSFileManager.defaultManager.trashItemAtURLResultingItemURLError($.NSURL.fileURLWithPath(argv[0]), Ref(), Ref())); }`, full).Output()
	}
	if !in.there(filepath.Base(full)) {
		return macTrashed(string(out), full), nil
	}
	to := macTrashed(string(out), full)
	switch {
	case to != "": // something went, and not this: its folder was a link at that moment
		return "", fmt.Errorf("%w, and what had its name there went into the Trash instead (`%s`): the person can put it back from there", errElsewhere, tellPath(to))
	case ctx.Err() != nil:
		return "", ctx.Err()
	case err != nil:
		var x *exec.ExitError
		if errors.As(err, &x) && (strings.Contains(string(x.Stderr), "Code=3328") || strings.Contains(string(x.Stderr), "featureUnsupported")) {
			return "", errNoTrash
		}
	}
	return "", errors.New("macOS wouldn't put it in the Trash (it may be locked, or in use)")
}

// macTrashed is where the trash program says a thing went: `# Moved "/a/b.txt" to "/Users/alex/.Trash/b.txt"`.
func macTrashed(said, full string) string {
	for _, l := range strings.Split(said, "\n") {
		l, ok := strings.CutPrefix(l, `# Moved "`)
		if !ok {
			continue
		}
		at := strings.Index(l, filepath.Base(full)+`" to "`)
		if at < 0 {
			continue
		}
		if to := strings.TrimSuffix(l[at+len(filepath.Base(full))+len(`" to "`):], `"`); filepath.IsAbs(to) {
			return to
		}
	}
	return ""
}

// trashByRules puts a thing in the trash folder every Linux desktop reads, by their shared rules (the
// freedesktop.org Trash specification): in files/ under a name of its own, and in info/ where it came from and
// when. A file on another disk goes to that disk's own.
func trashByRules(full, home, dataHome string, now time.Time) (string, error) {
	if dataHome == "" || !filepath.IsAbs(dataHome) {
		dataHome = filepath.Join(home, ".local", "share")
	}
	bin := filepath.Join(dataHome, "Trash")
	if home == "" {
		return "", errNoTrash
	}
	in, err := holdFolder(filepath.Dir(full))
	if err != nil {
		return "", err
	}
	defer in.close()
	came := full
	put := func(bin, came string) (string, error) {
		if err := errors.Join(os.MkdirAll(filepath.Join(bin, "files"), 0o700), os.MkdirAll(filepath.Join(bin, "info"), 0o700)); err != nil {
			return "", err
		}
		for n := 1; n < 10_000; n++ {
			name := filepath.Base(full)
			if n > 1 {
				ext := filepath.Ext(name)
				name = fmt.Sprintf("%s.%d%s", strings.TrimSuffix(name, ext), n, ext)
			}
			info := filepath.Join(bin, "info", name+".trashinfo")
			f, err := os.OpenFile(info, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if errors.Is(err, fs.ErrExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			_, err = fmt.Fprintf(f, "[Trash Info]\nPath=%s\nDeletionDate=%s\n", (&url.URL{Path: filepath.ToSlash(came)}).EscapedPath(), now.Format("2006-01-02T15:04:05"))
			if e := f.Close(); err == nil {
				err = e
			}
			to := filepath.Join(bin, "files", name)
			if err == nil {
				err = in.put(filepath.Base(full), byPath(filepath.Join(bin, "files")), name)
			}
			if errors.Is(err, fs.ErrExist) { // something there that no note tells of
				os.Remove(info)
				continue
			}
			if err != nil {
				os.Remove(info)
				return "", err
			}
			return to, nil
		}
		return "", errors.New("the Trash has too many by that name")
	}
	to, err := put(bin, came)
	if !otherDisk(err) {
		return to, err
	}
	top := diskOf(full)
	uid := os.Getuid()
	rel, err := filepath.Rel(top, full)
	if err != nil || top == "" {
		return "", errNoTrash
	}
	shared := filepath.Join(top, ".Trash") // one for everybody, when somebody made it as the rules say
	if st, err := os.Lstat(shared); err == nil && st.IsDir() && st.Mode()&fs.ModeSticky != 0 {
		if to, err := put(filepath.Join(shared, fmt.Sprint(uid)), rel); err == nil {
			return to, nil
		}
	}
	mine := filepath.Join(top, fmt.Sprintf(".Trash-%d", uid))
	if st, err := os.Lstat(mine); err == nil && !st.IsDir() {
		return "", errNoTrash
	}
	if to, err = put(mine, rel); err != nil {
		return "", errNoTrash
	}
	return to, nil
}

// diskOf is the top folder of the disk a file is on.
func diskOf(full string) string {
	dev := func(p string) (uint64, bool) {
		st, err := os.Lstat(p)
		if err != nil {
			return 0, false
		}
		return diskNumber(st)
	}
	own, ok := dev(filepath.Dir(full))
	if !ok {
		return ""
	}
	at := filepath.Dir(full)
	for up := filepath.Dir(at); up != at; up = filepath.Dir(at) {
		if d, ok := dev(up); !ok || d != own {
			break
		}
		at = up
	}
	return at
}

// fromTrash takes a thing out of the Trash again, to where it was.
func fromTrash(from, to string) error {
	if from == "" {
		return errors.New("macOS doesn't say where in the Trash it is: it can be put back from there")
	}
	if _, err := os.Lstat(from); err != nil {
		if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EPERM) {
			return errTrashShut
		}
		return errors.New("it isn't in the Trash any more")
	}
	out, err := holdFolder(filepath.Dir(to))
	if err != nil {
		return err
	}
	defer out.close()
	if err := byPath(filepath.Dir(from)).put(filepath.Base(from), out, filepath.Base(to)); err != nil {
		if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EPERM) {
			return errTrashShut
		}
		return err
	}
	switch runtime.GOOS {
	case "windows":
		forgetInBin(from)
	case "darwin":
	default: // its note
		os.Remove(filepath.Join(filepath.Dir(filepath.Dir(from)), "info", filepath.Base(from)+".trashinfo"))
	}
	return nil
}

var errTrashShut = errors.New("it's in the Trash, and this computer lets only the person take it out")

// binNote reads a $I file of Windows' Recycle Bin: where the thing came from, and when it was put there.
func binNote(b []byte) (from string, at time.Time) {
	if len(b) < 28 {
		return "", at
	}
	num := func(i, n int) (v uint64) {
		for k := n - 1; k >= 0; k-- {
			v = v<<8 | uint64(b[i+k])
		}
		return v
	}
	name := b[24:] // the first kind has the name at once, 260 letters of room
	if num(0, 8) == 2 {
		n := int(num(24, 4))
		if name = b[28:]; n*2 < len(name) && n >= 0 {
			name = name[:n*2]
		}
	}
	from, _, _ = strings.Cut(string(utf16Text(name, false)), "\x00")
	return from, time.Unix(0, (int64(num(16, 8))-116444736000000000)*100)
}
