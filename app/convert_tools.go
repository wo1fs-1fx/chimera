package main

// The programs convert_file works with (engine_tools_convert.go): the Mac's own, ffmpeg and LibreOffice where
// they're installed. Each gets copies of the files under plain names in a folder of its own, so no file's name is
// ever read as an option, and runs fenced in where the system has a fence Chimera trusts: no network, nothing of
// the person's to read but those copies, nowhere to write but that folder. A picture or a film may come from
// anywhere, and what reads it is a parser like any other.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const (
	convertTime = 10 * time.Minute // one picture or document, at most
	mediaTime   = time.Hour        // sound and video
)

// convertProgram is where a program is that convert_file can use ("" when it isn't there). Tests set their own.
var convertProgram = func(name string) string {
	switch name {
	case "sips", "afconvert", "afinfo", "avconvert", "textutil", "osascript", "qlmanage":
		if p := "/usr/bin/" + name; runtime.GOOS == "darwin" && fileExists(p) {
			return p
		}
		return ""
	case "ffmpeg":
		return findBinary([]string{"ffmpeg"}, []string{"/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg", "/usr/bin/ffmpeg"})
	case "soffice":
		if runtime.GOOS == "darwin" { // the app's own, not a script that starts it
			for _, d := range []string{systemApplications, filepath.Join(homeDir(), "Applications")} {
				if p := filepath.Join(d, "LibreOffice.app", "Contents", "MacOS", "soffice"); fileExists(p) {
					return p
				}
			}
		}
		at := []string{"/usr/bin/soffice", "/usr/lib/libreoffice/program/soffice", "/opt/libreoffice/program/soffice"}
		for _, v := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
			if d := os.Getenv(v); d != "" {
				at = append(at, filepath.Join(d, "LibreOffice", "program", "soffice.com"))
			}
		}
		return findBinary([]string{"soffice", "libreoffice"}, at)
	}
	return findBinary([]string{name}, []string{"/opt/homebrew/bin/" + name, "/usr/local/bin/" + name, "/usr/bin/" + name})
}

func canUse(names ...string) bool {
	for _, n := range names {
		if convertProgram(n) == "" {
			return false
		}
	}
	return true
}

// needsFFmpeg goes after "needs": what's missing where there's no ffmpeg Chimera can use.
func needsFFmpeg(here string) string {
	if p, err := exec.LookPath("ffmpeg"); err == nil && isSnap(p) {
		return "ffmpeg, and Chimera can't use one from the snap store: sudo apt install ffmpeg"
	}
	return "ffmpeg, which isn't installed" + here
}

// errTooLong is a program stopped for taking too long.
type errTooLong struct{ after time.Duration }

func (e errTooLong) Error() string {
	return "it took over " + durWords(e.after) + ", so it was stopped"
}

// program runs one of them in the folder everything is made in, and gives what it wrote on its output. each gets
// its lines as they come, from its error output too (nil: nobody).
func (c *converting) program(most time.Duration, each func(string), name string, args ...string) ([]byte, error) {
	tool := convertProgram(name)
	if tool == "" {
		return nil, errors.New("there's no " + name + " here")
	}
	ctx, cancel := context.WithTimeout(c.ctx, most)
	defer cancel()
	argv, fenced := []string{tool}, false
	switch {
	case runtime.GOOS == "darwin" && name != "qlmanage": // Quick Look's own fences itself in, and can't start in another
		if p, err := exec.LookPath("sandbox-exec"); err == nil {
			argv, fenced = []string{p, "-p", macConvertProfile(tool, c.dir), tool}, true
		}
	case runtime.GOOS == "linux":
		if a, _, ok := linuxSandbox(tool, args, c.dir); ok {
			argv, fenced = a, true
			args = nil
		}
	}
	cmd := exec.CommandContext(ctx, argv[0], append(argv[1:], args...)...)
	cmd.Dir = c.dir
	if runtime.GOOS != "windows" {
		cmd.Env = []string{"HOME=" + c.dir, "TMPDIR=" + c.dir, "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=en_US.UTF-8", "LC_ALL=en_US.UTF-8"}
	}
	newProcessGroup(cmd)
	cmd.Cancel = func() error { return terminateGroup(cmd) }
	cmd.WaitDelay = 5 * time.Second
	defer killGroup(cmd)
	var out, said bytes.Buffer
	heard := func() {} // waits for the last of its lines
	if each == nil {
		cmd.Stdout = &capWriter{w: &out, left: 256 << 20}
		cmd.Stderr = &capWriter{w: &said, left: 64 << 10}
	} else {
		r, w := io.Pipe()
		done := make(chan struct{})
		go func() {
			defer close(done)
			sc := bufio.NewScanner(r)
			sc.Buffer(nil, 1<<20)
			sc.Split(splitLines)
			for sc.Scan() {
				l := sc.Text()
				if said.Len() < 64<<10 {
					said.WriteString(l + "\n")
				}
				each(l)
			}
			_, _ = io.Copy(io.Discard, r)
		}()
		cmd.Stdout, cmd.Stderr = w, w
		heard = func() { w.Close(); <-done }
	}
	err := cmd.Run()
	heard()
	switch {
	case c.ctx.Err() != nil:
		return nil, c.ctx.Err()
	case ctx.Err() != nil:
		return nil, errTooLong{most}
	case err != nil:
		return out.Bytes(), &programErr{name: name, fenced: fenced, said: strings.TrimSpace(said.String()), err: err}
	}
	return out.Bytes(), nil
}

// programErr is a program that didn't do its work, with what it said for the log.
type programErr struct {
	name   string
	fenced bool
	said   string
	err    error
}

func (e *programErr) Error() string {
	return fmt.Sprintf("%s: %v (fenced in: %v): %s", e.name, e.err, e.fenced, shortLine(lastLines(e.said, 3), 400))
}

var saidByFence = regexp.MustCompile(`(?m)^(?:bwrap|unshare|sandbox-exec): |snap-confine`)

// notStarted says whether the program never ran: then nothing is known of the person's file.
func (e *programErr) notStarted() bool {
	var none *exec.Error
	var why *os.PathError
	return errors.As(e.err, &none) || errors.As(e.err, &why) || e.fenced && saidByFence.MatchString(e.said)
}

// splitLines is bufio.ScanLines for programs that write their progress over and over in one line.
func splitLines(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// capWriter keeps what a program writes up to a size, and lets the rest go.
type capWriter struct {
	w    io.Writer
	left int
}

func (c *capWriter) Write(b []byte) (int, error) {
	if n := min(len(b), c.left); n > 0 {
		c.left -= n
		if _, err := c.w.Write(b[:n]); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}

// macConvertProfile is the fence a Mac's converters run in: a script's (macScriptProfile), and the temporary files
// sips makes of its own, which it names ".109AECA6-083E-4AA2-AD48-5BFCEC725307-g9Oo".
func macConvertProfile(tool, dir string) string {
	return macScriptProfile(tool, dir) + `
(allow file-read* file-write* (regex #"^/private/var/folders/[^/]+/[^/]+/T/[.]?[0-9A-F]+-[0-9A-F]+-[0-9A-F]+-[0-9A-F]+-[0-9A-F]+(-[A-Za-z0-9]+)?$"))`
}

// in is the i-th file it's made from, as the programs get it: a copy in their folder, which takes no room or time
// on a Mac's own disk.
func (c *converting) in(i int) (string, error) {
	s := &c.src[i]
	if s.copy != "" {
		return s.copy, nil
	}
	to := filepath.Join(c.dir, fmt.Sprintf("in%d%s", i, s.ext))
	if runtime.GOOS == "darwin" && exec.CommandContext(c.ctx, "/bin/cp", "-c", s.full, to).Run() == nil {
		s.copy = to
		return to, nil
	}
	os.Remove(to)
	st, err := os.Stat(s.full)
	if err != nil {
		return "", err
	}
	if free := diskFreeBytes(c.dir); free > 0 && st.Size() > free-diskKeep {
		return "", fmt.Errorf("there isn't room on this computer's disk to work on it (%s free)", humanBytes(free))
	}
	if err := copyWhole(c.ctx, s.full, to, st); err != nil {
		return "", err
	}
	_ = os.Chmod(to, 0o600)
	s.copy = to
	return to, nil
}

// made is a new file's place in the folder: "made3.png".
func (c *converting) made(ext string) string {
	c.n++
	return filepath.Join(c.dir, fmt.Sprintf("made%d%s", c.n, ext))
}
