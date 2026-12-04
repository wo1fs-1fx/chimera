package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A Python that uv linked by its minor version is whole inside bubblewrap (FX4, Dec 3: the 3D
// Head's venv names ~/.local/share/uv/python/cpython-3.11-linux-x86_64-gnu, a link to
// cpython-3.11.17-…; bound as a path through the link, the link became a folder holding only bin/,
// so Python found no standard library). The link is made again pointing where it points, and the
// folders read through it are bound by their real paths. A link inside a folder bound whole, or
// one outside the emptied home, is there as it is.
func TestALinkOnTheWayToAHeadsFolderIsMadeAgain(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	uv := filepath.Join(home, ".local", "share", "uv", "python")
	real := filepath.Join(uv, "cpython-3.11.17-linux-x86_64-gnu")
	link := filepath.Join(uv, "cpython-3.11-linux-x86_64-gnu")
	venv := filepath.Join(home, "chimera-tools", "hunyuan3d-win", "venv", "bin")
	data := filepath.Join(home, ".config", "Chimera")
	head := filepath.Join(data, "plugins", "hunyuan3d-win")
	run := filepath.Join(data, "plugin-runs", "x-1")
	for _, d := range []string{filepath.Join(real, "bin"), filepath.Join(real, "lib", "python3.11"), venv, head, run} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(real, "bin", "python3.11"), nil, 0o755)
	if err := os.Symlink(real, link); err != nil { // absolute, as uv makes it
		t.Fatal(err)
	}
	os.Symlink(filepath.Join(link, "bin", "python3.11"), filepath.Join(venv, "python"))
	// what the Head's probe lists (link_dirs): the venv's bin, the link's bin, the real install
	reads := existingPaths([]string{venv, filepath.Join(link, "bin"), real, head})
	argv := strings.Join(bwrapArgs("bwrap", "python3", []string{"run.py"}, reads, []string{run}, []string{data}, false, false), " ")
	made := "--symlink cpython-3.11.17-linux-x86_64-gnu " + link
	order := []string{"--tmpfs " + home, "--ro-bind " + venv + " " + venv, "--ro-bind " + real + " " + real, made,
		"--tmpfs " + data, "--ro-bind " + head + " " + head, "--bind " + run + " " + run}
	at := -1
	for _, o := range order {
		i := strings.Index(argv, o)
		if i <= at {
			t.Fatalf("%q missing or out of order:\n%s", o, argv)
		}
		at = i
	}
	if strings.Contains(argv, "--ro-bind "+link) || strings.Count(argv, "--symlink") != 1 {
		t.Errorf("a folder bound through the link, or the link made twice:\n%s", argv)
	}
	if !strings.Contains(argv, "--ro-bind "+filepath.Join(real, "bin")+" ") {
		t.Errorf("the link's bin/ isn't bound by its real path:\n%s", argv)
	}

	// the link inside a folder bound whole is there already: nothing made, the folder read through
	// it bound by its real path (bubblewrap won't make a folder through a link it can't follow yet)
	whole := strings.Join(bwrapArgs("bwrap", "python3", nil, existingPaths([]string{uv, filepath.Join(link, "bin")}), []string{run}, []string{data}, false, false), " ")
	if strings.Contains(whole, "--symlink") || strings.Contains(whole, "--ro-bind "+link) || !strings.Contains(whole, "--ro-bind "+uv+" "+uv) {
		t.Errorf("a link inside a folder bound whole:\n%s", whole)
	}
	// a folder the Head names that is itself a link is made again too
	named := strings.Join(bwrapArgs("bwrap", "python3", nil, []string{link}, []string{run}, []string{data}, false, false), " ")
	if !strings.Contains(named, made) || strings.Contains(named, "--ro-bind "+link) || !strings.Contains(named, "--ro-bind "+real+" "+real) {
		t.Errorf("a folder named by its link:\n%s", named)
	}
	// a folder inside Chimera's data folder is bound after the data folder is emptied, as it was
	os.MkdirAll(filepath.Join(head, "real-models"), 0o755)
	os.Symlink(filepath.Join(head, "real-models"), filepath.Join(head, "models"))
	in := strings.Join(bwrapArgs("bwrap", "python3", nil, []string{filepath.Join(head, "models")}, []string{run}, []string{data}, false, false), " ")
	if strings.Contains(in, "--symlink") {
		t.Errorf("a link inside the data folder:\n%s", in)
	}
	// a link outside the emptied folders is there as it is (the root is bound whole); not in the
	// temporary folder, which on Linux is in /tmp, one of them (FX4, Dec 3)
	scratch, err := os.MkdirTemp("/var/tmp", "chimera-links-")
	if err != nil {
		t.Skipf("no folder outside the emptied ones to try a link in: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(scratch) })
	outside, err := filepath.EvalSymlinks(scratch)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(outside, "opt-real", "bin"), 0o755)
	os.Symlink(filepath.Join(outside, "opt-real"), filepath.Join(outside, "opt"))
	far := filepath.Join(outside, "opt", "bin")
	out := strings.Join(bwrapArgs("bwrap", "python3", nil, []string{far}, []string{run}, []string{data}, false, false), " ")
	if strings.Contains(out, "--symlink") || !strings.Contains(out, "--ro-bind "+far+" "+far) {
		t.Errorf("a link outside the emptied folders:\n%s", out)
	}
}
