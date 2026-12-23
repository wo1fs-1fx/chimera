package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// followed goes from a program's name to its file with only what bubblewrap's arguments put in there.
func followed(argv []string, name string) (string, error) {
	var empty, bound []string
	links := map[string]string{}
	in := func(p string, dirs []string) bool {
		return slices.ContainsFunc(dirs, func(d string) bool { return p == d || insideDir(d, p) })
	}
	for i, a := range argv {
		if a == "--" {
			break
		}
		switch a {
		case "--tmpfs": // what was put there before is hidden
			empty = append(empty, argv[i+1])
			bound = slices.DeleteFunc(bound, func(d string) bool { return insideDir(argv[i+1], d) })
			maps.DeleteFunc(links, func(at, _ string) bool { return insideDir(argv[i+1], at) })
		case "--ro-bind", "--bind":
			if argv[i+2] != "/" {
				bound = append(bound, argv[i+2])
			}
		case "--symlink":
			if in(argv[i+2], bound) || !in(argv[i+2], empty) {
				return "", fmt.Errorf("%s is there already, and can't be made", argv[i+2])
			}
			links[argv[i+2]] = argv[i+1]
		}
	}
	at, rest := "/", strings.Split(strings.Trim(name, "/"), "/")
	for n := 0; len(rest) > 0; n++ {
		next := filepath.Join(at, rest[0])
		rest = rest[1:]
		to, ok := links[next]
		if there := in(next, bound) || !in(next, empty); !ok && there {
			to, _ = os.Readlink(next)
		} else if !ok && !slices.ContainsFunc(bound, func(d string) bool { return insideDir(next, d) }) && len(rest) == 0 {
			return "", fmt.Errorf("%s isn't there", next)
		}
		if to == "" {
			at = next
			continue
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(at, to)
		}
		if at, rest = "/", append(strings.Split(strings.Trim(to, "/"), "/"), rest...); n > 200 {
			return "", errors.New("it goes round in a circle")
		}
	}
	if fi, err := os.Stat(at); err != nil || fi.IsDir() || in(at, empty) && !in(at, bound) {
		return "", fmt.Errorf("%s isn't there", at)
	}
	return at, nil
}

// A program is started by its name, and every link from there to its file is in the sandbox too: a venv's python leads
// to one of uv's in ~/.local/bin, that one through uv's link for a version, and so on.
func TestTheLinksToAProgramAreMadeAgain(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	uv := filepath.Join(home, ".local", "share", "uv", "python")
	real := filepath.Join(uv, "cpython-3.12.11-linux-x86_64-gnu")
	app := filepath.Join(home, "chimera-tools", "Chimera3D")
	data, elsewhere := filepath.Join(home, ".config", "Chimera"), filepath.Join(home, "elsewhere")
	run := filepath.Join(data, "plugin-runs", "x-1")
	for _, d := range []string{filepath.Join(real, "bin"), filepath.Join(app, ".venv", "bin"), filepath.Join(app, "uv-venv", "bin"), filepath.Join(data, "tools"), run, filepath.Join(home, ".local", "bin"), elsewhere} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	program := filepath.Join(real, "bin", "python3.12")
	library := filepath.Join(uv, "cpython-3.12-linux-x86_64-gnu", "os.py")
	if err := os.WriteFile(program, []byte("#!/bin/sh\n[ -e '"+library+"' ] && echo \"started as $0\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(real, "os.py"), "")
	for link, to := range map[string]string{
		filepath.Join(uv, "cpython-3.12-linux-x86_64-gnu"): real, // absolute, as uv makes it
		filepath.Join(home, ".local", "bin", "python3.12"): filepath.Join(uv, "cpython-3.12-linux-x86_64-gnu", "bin", "python3.12"),
		filepath.Join(app, ".venv", "bin", "python3"):      filepath.Join(home, ".local", "bin", "python3.12"),
		filepath.Join(app, ".venv", "bin", "python"):       "python3",
		filepath.Join(app, "uv-venv", "bin", "python"):     filepath.Join(uv, "cpython-3.12-linux-x86_64-gnu", "bin", "python3.12"),
		filepath.Join(elsewhere, "python"):                 "../.local/bin/python3.12",
		filepath.Join(data, "tools", "python"):             filepath.Join(home, ".local", "bin", "python3.12"),
		filepath.Join(home, "moved"):                       app,
	} {
		if err := os.Symlink(to, link); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{program, filepath.Join(app, ".venv", "bin", "python"), filepath.Join(app, "uv-venv", "bin", "python"), filepath.Join(home, "moved", ".venv", "bin", "python3"),
		filepath.Join(elsewhere, "python"), filepath.Join(data, "tools", "python"), "/bin/sh"} {
		file, err := filepath.EvalSymlinks(name)
		if err != nil {
			t.Fatal(err)
		}
		reads := existingPaths([]string{filepath.Join(home, "moved"), app, toolHome(name)})
		for what, argv := range map[string][]string{
			"a Head or an app": bwrapArgs("bwrap", name, nil, reads, []string{run}, []string{data}, false, false),
			"a script":         bwrapScriptArgs("bwrap", name, nil, run),
		} {
			if got, err := followed(argv, name); err != nil || got != file {
				t.Errorf("%s run with %s: %s, %v\n%s", what, name, got, err, strings.Join(argv, " "))
			}
		}
	}
	outside, err := os.MkdirTemp("/var/tmp", "chimera-links-") // (not one of those that start empty for a Head)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(outside)
	outside, _ = filepath.EvalSymlinks(outside)
	if err := os.Symlink(program, filepath.Join(outside, "python")); err != nil {
		t.Fatal(err)
	}
	if got, err := followed(bwrapArgs("bwrap", filepath.Join(outside, "python"), nil, []string{app, real}, []string{run}, []string{data}, false, false), filepath.Join(outside, "python")); err != nil || got != program {
		t.Errorf("a link that's there as it is: %s, %v", got, err)
	}

	// The same without bubblewrap: the script that hides the folders runs here, with a mount that moves and copies.
	bin := t.TempDir()
	putFile(t, filepath.Join(bin, "mount"), `#!/bin/sh
case "$1 $3 $4" in *`+home+`*) ;; *) exit 0 ;; esac
case "$1" in
  -t) mv "$4" "`+bin+`/hidden-$$" && mkdir "$4" ;;
  --bind) if [ -d "$2" ]; then cp -R "$2/." "$3"; else cp "$2" "$3"; fi ;;
esac
`)
	if err := os.Chmod(filepath.Join(bin, "mount"), 0o755); err != nil {
		t.Fatal(err)
	}
	linuxFences(t, "unshare")
	name := filepath.Join(home, "moved", ".venv", "bin", "python")
	argv, _, ok := linuxPluginSandbox(name, nil, []string{filepath.Join(home, "moved"), filepath.Join(filepath.Dir(library), "bin")}, []string{run}, []string{data}, home+"-stage", false, false)
	if !ok {
		t.Fatal("no sandbox with unshare")
	}
	defer os.RemoveAll(home + "-stage")
	i := slices.Index(argv, "--")
	cmd := exec.Command(argv[i+1], argv[i+2:]...)
	cmd.Env = append(os.Environ(), "PATH="+bin+":/usr/bin:/bin")
	if out, err := cmd.CombinedOutput(); err != nil || !strings.HasPrefix(string(out), "started as ") {
		t.Errorf("with unshare: %v: %s\n%s", err, out, strings.Join(argv, " "))
	}
	if _, err := os.Stat(filepath.Join(home, "elsewhere")); err == nil {
		t.Error("the stand-in hid nothing")
	}
}
