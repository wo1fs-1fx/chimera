package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What starts a snap can't in the sandbox Chimera's programs run in on Linux: another one is used, or it's said what to
// install.
func TestAProgramFromASnapIsPassedOver(t *testing.T) {
	bin, other := t.TempDir(), t.TempDir()
	put := func(dir, name, words string) string {
		p := filepath.Join(dir, name)
		if err := errors.Join(os.MkdirAll(dir, 0o755), os.WriteFile(p, []byte(words), 0o755)); err != nil {
			t.Fatal(err)
		}
		return p
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	put(bin, "ffmpeg", "#!/bin/sh\nexec /snap/bin/ffmpeg \"$@\"\n")
	apts := put(other, "ffmpeg", "#!/bin/sh\nexit 0\n")
	if got := findBinary([]string{"ffmpeg"}, []string{filepath.Join(other, "none"), apts}); got != apts {
		t.Errorf("with one from apt further on: %q", got)
	}
	if got := findBinary([]string{"ffmpeg"}, nil); got != "" {
		t.Errorf("only a snap: %q", got)
	}
	if got := needsFFmpeg(""); got != "ffmpeg, and Chimera can't use one from the snap store: sudo apt install ffmpeg" {
		t.Errorf("the person reads: %s", got)
	}
	put(bin, "ffmpeg", "#!/bin/sh\nexit 0\n")
	if got := findBinary([]string{"none", "ffmpeg"}, []string{apts}); got != filepath.Join(bin, "ffmpeg") {
		t.Errorf("the one on the PATH: %q", got)
	}
	if got := needsFFmpeg(" here"); got != "ffmpeg, which isn't installed here" {
		t.Errorf("no snap: %s", got)
	}

	// Blender's snap has the whole Blender in it, which starts by itself.
	home := t.TempDir()
	t.Setenv("HOME", home)
	system, was := deskOS, inSnap
	t.Cleanup(func() { deskOS, inSnap = system, was })
	deskOS, inSnap = "linux", map[string]string{"blender": put(filepath.Join(other, "snap"), "blender", "#!/bin/sh\necho 'Blender 5.4.0'\n"), "node": filepath.Join(other, "node")}
	put(bin, "blender", "#!/bin/sh\n# /snap/bin/blender\necho 'Blender 5.9.0'\n")
	if p, v := findBlender(); p != inSnap["blender"] || v != "Blender 5.4.0" {
		t.Errorf("Blender's: %s (%s)", p, v)
	}
	if !slices.Contains(vmcBlenderPlaces(), inSnap["blender"]) {
		t.Error("the visual memory doesn't know that Blender")
	}
	os.Remove(inSnap["blender"])
	if p, _ := findBlender(); p == filepath.Join(bin, "blender") {
		t.Errorf("without its own file the snap is used: %s", p)
	}
	if at := nodePlaces(); !slices.Contains(at, inSnap["node"]) || slices.Contains(at, "/snap/bin/node") {
		t.Errorf("Node.js is looked for in %q", at)
	}
}

// A program that never ran says nothing of the person's file, and neither does Chimera.
func TestAFileIsntBlamedForAProgramThatDidntStart(t *testing.T) {
	failed := exec.Command("/bin/sh", "-c", "exit 1").Run()
	c := &converting{ctx: context.Background(), ext: ".mp3", src: []srcFile{{name: "song.wav", ext: ".wav"}}}
	for _, one := range []struct {
		err  programErr
		mine bool
	}{
		{programErr{name: "ffmpeg", fenced: true, said: "bwrap: setting up uid map: Permission denied", err: failed}, true},
		{programErr{name: "ffmpeg", fenced: true, said: "a line\nbwrap: execvp /usr/bin/ffmpeg: No such file or directory", err: failed}, true},
		{programErr{name: "ffmpeg", fenced: true, said: "/usr/lib/snapd/snap-confine: error while loading shared libraries", err: failed}, true},
		{programErr{name: "ffmpeg", err: &exec.Error{Name: "ffmpeg", Err: exec.ErrNotFound}}, true},
		{programErr{name: "ffmpeg", err: &fs.PathError{Op: "fork/exec", Path: "/usr/bin/ffmpeg", Err: fs.ErrPermission}}, true},
		{programErr{name: "ffmpeg", fenced: true, said: "song.wav: Invalid data found when processing input", err: failed}, false},
		{programErr{name: "ffmpeg", said: "bwrap: a title in the file", err: failed}, false},
	} {
		got := c.plain(&one.err).Error()
		want := "`song.wav` couldn't be read: it may be damaged, locked, or of a kind this computer doesn't know"
		if one.mine {
			want = "ffmpeg couldn't be started on this computer, so nothing was made. The file itself may be fine"
		}
		if got != want {
			t.Errorf("%s: %s", one.err.said, got)
		}
	}
	if got := c.plain(&programErr{name: "soffice", err: &exec.Error{Name: "soffice", Err: exec.ErrNotFound}}).Error(); !strings.HasPrefix(got, "LibreOffice couldn't be started") {
		t.Errorf("LibreOffice's: %s", got)
	}
}
