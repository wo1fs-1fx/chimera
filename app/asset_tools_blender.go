package main

// asset_tools_blender.go: Blender, from the Models page's Picture and 3D tools (the person's ask,
// Dec 3: "a simple blender install button"). The rig Head puts characters' skeletons on with it,
// and Chimera makes turntables and web GLBs of 3D models attached for an engine and checks long
// tasks' Blender scripts with it. Chimera uses a Blender that's there already (tools.go finds the
// newest); this installs Blender 5.2.5 as blender.org builds it, checked by its SHA-256, where
// Chimera looks, with no password:
//
//   - a Mac with Apple silicon: ~/Applications/Blender.app, copied out of the .dmg (hdiutil, ditto)
//   - a Linux PC: ~/chimera-tools/blender/blender-5.2.5-linux-x64, unpacked from the .tar.xz (tar)
//   - a Windows PC: ~/chimera-tools/blender/blender-5.2.5-windows-x64, unpacked from the .zip
//
// A Blender older than 5.0 doesn't count: the rig template holds Blender 5's animations. The
// install puts 5.2.5 beside it, and Chimera then uses the newer one.

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const blenderPinned = "5.2.5"

// blenderOldest is the oldest Blender the installs count as ready (major, minor).
var blenderOldest = [2]int{5, 0}

// Where Blender downloads from (tests stand in their own).
var blenderBase = "https://download.blender.org/release/Blender5.2"

// blenderBuild is one of blender.org's builds, as its release's SHA-256 list gives it.
type blenderBuild struct {
	Name     string
	Size     int64
	SHA256   string
	Unpacked int64  // about the room it takes installed
	Top      string // the folder it unpacks into (Linux and Windows)
}

var blenderBuilds = map[string]blenderBuild{
	"darwin/arm64":  {Name: "blender-5.2.5-macos-arm64.dmg", Size: 346321744, SHA256: "3703b832f5cb04c404a96bcb3da192b20e26a78d619abc46a6ac4578e76fbdf4", Unpacked: 950_000_000},
	"linux/amd64":   {Name: "blender-5.2.5-linux-x64.tar.xz", Size: 384243164, SHA256: "6a93f1316ea794dec3027129fbc05f48b368184be25a8f993dd0301a6020a204", Unpacked: 1_300_000_000, Top: "blender-5.2.5-linux-x64"},
	"windows/amd64": {Name: "blender-5.2.5-windows-x64.zip", Size: 405726688, SHA256: "1fad54a676c3bb08fdcb5a2ae1eaaf02f8c492af02bd5ca292bcdbb28b6bb29a", Unpacked: 1_300_000_000, Top: "blender-5.2.5-windows-x64"},
}

var blenderSpec = assetToolSpec{ID: "blender", Name: "Blender", SizeGB: 1.3, Anywhere: true, From: "blender.org",
	What:    "The rig Head puts characters' skeletons and animations on with it, and Chimera makes turntables and web GLBs of 3D models attached for an engine with it. Install gets Blender " + blenderPinned + " from blender.org; a Blender you have already is used when it's 5.0 or newer.",
	License: "Blender is free software, under the GNU GPL.", WhyNot: blenderUnsupported}

// blenderUnsupported says why Chimera can't install Blender on this computer ("" when it can).
func blenderUnsupported() string {
	if _, ok := blenderBuilds[assetPlatform]; ok {
		return ""
	}
	return "Chimera installs Blender on Macs with Apple silicon and on Windows and Linux PCs with Intel or AMD processors. Here, get it from blender.org: Chimera finds it on its own."
}

// blenderNow is the Blender Chimera uses now ("" when there's none), its version ("5.2.2", ""
// when it didn't say), and whether the installs count it as ready.
func (a *App) blenderNow() (path, version string, ok bool) {
	if a.tools == nil {
		return "", "", false
	}
	info := a.tools.Info("blender")
	if !info.Have || info.Path == "" {
		return "", "", false
	}
	if m := blenderVersion.FindStringSubmatch(info.Version); m != nil {
		version = m[1]
	}
	return info.Path, version, version != "" && blenderAtLeast(version, blenderOldest)
}

func blenderAtLeast(version string, oldest [2]int) bool {
	parts := strings.Split(version, ".")
	if len(parts) < 2 {
		return false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	return err1 == nil && err2 == nil && (major > oldest[0] || major == oldest[0] && minor >= oldest[1])
}

// blenderNote says what Chimera found of Blender: the one it uses, or why the installs don't
// count it.
func (a *App) blenderNote() string {
	p, v, ok := a.blenderNow()
	switch {
	case p == "":
		return ""
	case ok:
		where := p
		if i := strings.Index(p, ".app/"); i >= 0 {
			where = p[:i+4]
		}
		return fmt.Sprintf("Chimera uses Blender %s: %s.", v, where)
	case v == "":
		return fmt.Sprintf("Chimera found a Blender at %s, but it didn't say its version when asked (it may not start here). Install puts Blender %s beside it.", p, blenderPinned)
	}
	return fmt.Sprintf("Chimera found Blender %s at %s, older than the rig needs (%d.%d or newer). Install puts Blender %s beside it, and Chimera uses the newer one.",
		v, p, blenderOldest[0], blenderOldest[1], blenderPinned)
}

// blenderArchive is where an install keeps blender.org's download until it's unpacked.
func (p assetToolPaths) blenderArchive(b blenderBuild) string {
	return filepath.Join(p.blenderDir, b.Name)
}

// blenderNeed is what Blender's install would add.
func (a *App) blenderNeed(p assetToolPaths) toolNeed {
	var n toolNeed
	b, ok := blenderBuilds[assetPlatform]
	if _, _, ready := a.blenderNow(); ready || !ok {
		return n
	}
	left := b.Size - partSize(p.blenderArchive(b)+".incomplete", b.Size)
	if sizeIs(p.blenderArchive(b), b.Size) {
		left = 0
	}
	n.parts = []string{"Blender " + blenderPinned + " (" + gbWords(b.Size) + " download)"}
	n.bytes, n.room = left, b.Unpacked
	return n
}

// installBlender downloads blender.org's build for this computer, checks it, puts it where
// Chimera looks and checks that it starts.
func (t *AssetTools) installBlender(ctx context.Context, p assetToolPaths, r *assetJobRun) error {
	if _, _, ok := t.app.blenderNow(); ok {
		return nil
	}
	b, ok := blenderBuilds[assetPlatform]
	if !ok {
		return errors.New(blenderUnsupported())
	}
	if err := os.MkdirAll(p.blenderDir, 0o755); err != nil {
		return err
	}
	archive := p.blenderArchive(b)
	// An earlier try that put Blender in place and stopped at its check (a library this PC
	// lacked) is checked again first, with nothing downloaded or unpacked again.
	if exe := placedBlender(b, p); exe != "" {
		t.setPhase(r, "Checking that Blender starts")
		err := blenderStarts(ctx, exe)
		var lacks blenderLacks
		switch {
		case err == nil:
			_ = os.Remove(archive)
			t.useInstalledBlender(exe)
			return nil
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.As(err, &lacks):
			return err
		}
		// anything else: put it in place again
	}
	if !sizeIs(archive, b.Size) || checkSum(archive, b.Size, b.SHA256, false) != nil {
		t.setPhase(r, "Downloading Blender "+blenderPinned+" from blender.org ("+gbWords(b.Size)+")")
		r.prog.reset(b.Size)
		if err := fetchChecked(ctx, blenderBase+"/"+b.Name, archive, b.Size, b.SHA256, false, &r.prog); err != nil {
			return fmt.Errorf("Blender couldn't be downloaded: %w", err)
		}
	}
	t.setPhase(r, "Putting Blender "+blenderPinned+" in place")
	exe, err := placeBlender(ctx, archive, b, p)
	if err != nil {
		return err // the download stays, checked, for Try again
	}
	t.setPhase(r, "Checking that Blender starts")
	if err := blenderStarts(ctx, exe); err != nil {
		return err // the download stays too, in case what's in place doesn't
	}
	_ = os.Remove(archive)
	t.useInstalledBlender(exe)
	return nil
}

// useInstalledBlender makes Chimera use the Blender an install has just checked, unless it finds
// a newer one, and asks the Heads that waited for it again.
func (t *AssetTools) useInstalledBlender(exe string) {
	if t.app.tools != nil {
		t.app.tools.refreshBlender()
		if _, _, ok := t.app.blenderNow(); !ok {
			t.app.tools.useBlender(exe, "Blender "+blenderPinned) // the one just checked
		}
		t.app.tools.reprobeNotReady() // the rig Head, which waited for it
	}
}

// placedBlender is the program an earlier try put in place from a .tar.xz or .zip ("" when there's
// none; a Mac's disk image is copied whole each time).
func placedBlender(b blenderBuild, p assetToolPaths) string {
	exe := "blender"
	switch {
	case strings.HasSuffix(b.Name, ".zip"):
		exe = "blender.exe"
	case !strings.HasSuffix(b.Name, ".tar.xz"):
		return ""
	}
	if f := filepath.Join(p.blenderDir, b.Top, exe); fileExists(f) {
		return f
	}
	return ""
}

// placeBlender puts the checked download where Chimera looks for Blender and returns the
// program's path.
func placeBlender(ctx context.Context, archive string, b blenderBuild, p assetToolPaths) (string, error) {
	switch {
	case strings.HasSuffix(b.Name, ".dmg"):
		return placeBlenderApp(ctx, archive, p)
	case strings.HasSuffix(b.Name, ".tar.xz"), strings.HasSuffix(b.Name, ".zip"):
		tmp := filepath.Join(p.blenderDir, ".unpacking")
		_ = os.RemoveAll(tmp)
		if err := os.MkdirAll(tmp, 0o755); err != nil {
			return "", err
		}
		defer os.RemoveAll(tmp)
		if strings.HasSuffix(b.Name, ".zip") {
			if err := unzipAll(ctx, archive, tmp, 4<<30); err != nil {
				return "", fmt.Errorf("Blender couldn't be unpacked: %w", err)
			}
		} else {
			cmd := exec.CommandContext(ctx, "tar", "-xJf", archive, "-C", tmp)
			if out, err := cmd.CombinedOutput(); err != nil {
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				return "", fmt.Errorf("Blender couldn't be unpacked (tar needs xz: sudo apt install xz-utils on Ubuntu): %v: %s", err, lastLines(string(out), 3))
			}
		}
		top := filepath.Join(tmp, b.Top)
		exe := "blender"
		if strings.HasSuffix(b.Name, ".zip") {
			exe = "blender.exe"
		}
		if !fileExists(filepath.Join(top, exe)) {
			return "", fmt.Errorf("Blender unpacked, but %s isn't in it", path.Join(b.Top, exe))
		}
		dst := filepath.Join(p.blenderDir, b.Top)
		if err := os.RemoveAll(dst); err != nil { // a half one from an earlier try
			return "", err
		}
		if err := stubborn(func() error { return os.Rename(top, dst) }); err != nil {
			return "", err
		}
		return filepath.Join(dst, exe), nil
	}
	return "", fmt.Errorf("Chimera doesn't know how to unpack %s", b.Name)
}

// placeBlenderApp copies Blender.app out of blender.org's disk image into ~/Applications (as
// "Blender 5.2.5.app" when a Blender.app is there already: Chimera looks at both).
func placeBlenderApp(ctx context.Context, dmg string, p assetToolPaths) (string, error) {
	apps := filepath.Join(p.home, "Applications")
	if err := os.MkdirAll(apps, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(apps, "Blender.app")
	if fileExists(dst) {
		dst = filepath.Join(apps, "Blender "+blenderPinned+".app")
	}
	mnt, err := os.MkdirTemp("", "chimera-blender-")
	if err != nil {
		return "", err
	}
	defer os.Remove(mnt)
	letGoOfImage(ctx, dmg)
	defer func() { // however the rest goes
		detach := exec.Command("hdiutil", "detach", mnt, "-force")
		_ = detach.Run()
	}()
	attach := exec.CommandContext(ctx, "hdiutil", "attach", "-nobrowse", "-readonly", "-noautoopen", "-noverify", "-mountpoint", mnt, dmg)
	attach.Stdin = strings.NewReader("Y\n") // a licence to agree to, should a build ever carry one
	if out, err := attach.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("Blender's disk image didn't open: %v: %s", err, lastLines(string(out), 3))
	}
	src := filepath.Join(mnt, "Blender.app")
	if !fileExists(filepath.Join(src, "Contents", "MacOS", "Blender")) {
		return "", errors.New("Blender's disk image holds no Blender.app")
	}
	tmp := dst + ".partial"
	_ = os.RemoveAll(tmp)
	cp := exec.CommandContext(ctx, "ditto", src, tmp)
	if out, err := cp.CombinedOutput(); err != nil {
		_ = os.RemoveAll(tmp)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("Blender couldn't be copied into %s: %v: %s", apps, err, lastLines(string(out), 3))
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.RemoveAll(tmp)
		return "", err
	}
	return filepath.Join(dst, "Contents", "MacOS", "Blender"), nil
}

// letGoOfImage ejects a disk image that a Chimera which ended while it copied out of it left attached. macOS attaches
// none twice, so without this Blender couldn't be installed again before the Mac's next start.
func letGoOfImage(ctx context.Context, dmg string) {
	b, err := driveJSON(ctx, "hdiutil", "info", "-plist")
	var info struct {
		Images []struct {
			Path     string `json:"image-path"`
			Entities []struct {
				Dev   string `json:"dev-entry"`
				Mount string `json:"mount-point"`
			} `json:"system-entities"`
		} `json:"images"`
	}
	if err != nil || json.Unmarshal(b, &info) != nil {
		return
	}
	for _, im := range info.Images {
		if len(im.Entities) == 0 || resolved(im.Path) != resolved(dmg) {
			continue
		}
		_ = exec.CommandContext(ctx, "hdiutil", "detach", im.Entities[0].Dev, "-force").Run() // the whole image comes first
		for _, e := range im.Entities {
			if strings.HasPrefix(filepath.Base(e.Mount), "chimera-blender-") {
				_ = os.Remove(e.Mount) // the empty folder it was at
			}
		}
	}
}

// blenderLacks is a Blender in place that can't start for a library this PC lacks.
type blenderLacks struct{ lib, pkg string }

func (e blenderLacks) Error() string {
	return fmt.Sprintf("Blender is in place but can't start: it needs %s, which this PC lacks. Install it%s, then press Try again", e.lib, e.pkg)
}

var missingLibRe = regexp.MustCompile(`(lib[A-Za-z0-9_+.-]+?\.so(?:\.\d+)*): cannot open shared object file`)

// ubuntuLibs is the Ubuntu package with each library Blender asks for that a desktop install
// may lack.
var ubuntuLibs = map[string]string{
	"libX11.so.6": "libx11-6", "libXext.so.6": "libxext6", "libXi.so.6": "libxi6", "libXxf86vm.so.1": "libxxf86vm1",
	"libXfixes.so.3": "libxfixes3", "libXrender.so.1": "libxrender1", "libGL.so.1": "libgl1", "libEGL.so.1": "libegl1",
	"libxkbcommon.so.0": "libxkbcommon0", "libSM.so.6": "libsm6", "libICE.so.6": "libice6",
	"libwayland-client.so.0": "libwayland-client0", "libdecor-0.so.0": "libdecor-0-0",
}

// blenderStarts runs Blender once to ask its version, and says what it lacks when it can't start.
func blenderStarts(ctx context.Context, exe string) error {
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, exe, "--version")
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if m := blenderVersion.FindStringSubmatch(string(out)); m != nil && m[1] == blenderPinned {
		return nil
	}
	if m := missingLibRe.FindStringSubmatch(string(out)); m != nil {
		pkg := ""
		if name := ubuntuLibs[m[1]]; name != "" {
			pkg = " (on Ubuntu: sudo apt install " + name + ")"
		}
		return blenderLacks{lib: m[1], pkg: pkg}
	}
	return fmt.Errorf("Blender is in place at %s but didn't start (%v): %s", exe, err, lastLines(string(out), 4))
}

// unzipAll unpacks a .zip into dir with its folders: only plain files and folders, nothing
// outside dir, at most max bytes.
func unzipAll(ctx context.Context, archive, dir string, max int64) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	var total int64
	for _, f := range z.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := strings.ReplaceAll(f.Name, `\`, "/")
		clean := path.Clean("/" + name)[1:]
		if clean == "" || clean != strings.TrimSuffix(name, "/") || strings.HasPrefix(clean, "../") || strings.Contains(clean, ":") {
			return fmt.Errorf("the archive names %q, outside its own folder", f.Name)
		}
		to := filepath.Join(dir, filepath.FromSlash(clean))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(to, 0o755); err != nil {
				return err
			}
			continue
		}
		if !f.Mode().IsRegular() {
			continue // a link: Blender's Windows build has none
		}
		if total += int64(f.UncompressedSize64); total > max {
			return errors.New("the archive is bigger than it should be")
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if f.Mode()&0o111 != 0 {
			mode = 0o755
		}
		w, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err == nil {
			_, err = io.Copy(w, io.LimitReader(rc, int64(f.UncompressedSize64)))
			if cerr := w.Close(); err == nil {
				err = cerr
			}
		}
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
