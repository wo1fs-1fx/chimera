package main

// Blender's subjects for the visual memory (vmc.go): a .blend ("blend"), a Blender script ("script") and a 3D
// model ("glb"). Every round the same views rendered the same way, from a copy of the kept state, with the
// subject's own code and render settings kept out, and exact facts about every part (docs/vmc-plan.md,
// section 1; the passes as the contract has them: docs/vmc-build.md).
//
// The work is vmc_render.py's (embedded), in a Blender of its own, in the script sandbox (runner.go: no
// network, the home folder unreadable, writes only in its throwaway run folder) under the watchdog, within
// time limits (vmcBlenderLimits):
//
//	Setup   one run on the subject (a script run first, a model imported first) for the box of what
//	        renders, the file's cameras and its frame; the views are made here from those (vmcBlenderViews)
//	Keep    what decides the state, copied into the round's state/: a .blend with the .blend files it
//	        links from (and the pictures it uses when the rig has the look pass); a script and its folder's
//	        files; a model and what it loads
//	Render  a script run (seeded) or a model imported into state/state.blend when there's none yet; then
//	        the facts and the passes from that .blend, opened with --disable-autoexec so none of its own
//	        code runs, and the pictures read back here
//
// The passes are Cycles renders on the processor. The plan's Workbench (and EEVEE, for the look) need a GPU
// window, which Blender can't open inside the sandbox: on a Mac its window system asks LaunchServices, which
// the script profile denies, and Blender aborts (checked Dec 15 2026, Blender 5.2.2: with that one lookup
// allowed, Workbench rendered; the profile is left as it is). Cycles on the processor runs in the sandbox, is
// the same pixels every time (a file rendered twice comes out byte for byte the same), and is fast enough:
// the 4 views and 3 passes of a kit machine of 140 parts render in about 2 seconds on the Mac this was built
// on, and a snap of it (its script run again, then rendered) takes about 4.5. So nothing runs on the GPU, and
// there's no GPU run to fall back from. The clay pass has no cavity shading, and its outlines are drawn here
// from the ids pass (vmcOutline), as Workbench draws its own from its ids.
//
// A run that dies with no reason of its own (a crash) is tried once more, and the facts say so.

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"log"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed vmc_render.py
var vmcRenderScript string

const (
	vmcScriptFilesMax = 50 << 20  // a script's folder kept with it, in all
	vmcScriptFileMax  = 20 << 20  // one file of it
	vmcRefsMax        = 200 << 20 // the files a .blend uses kept with it for the look pass, in all
	vmcRefFileMax     = 100 << 20 // one of them
	vmcCamerasMax     = 16        // the file's cameras made views of, the active one first
	vmcBuiltMax       = 256 << 20 // a scene Setup built, kept (in memory) for the Render after it
	vmcOutFileMax     = 256 << 20 // a picture Blender wrote, read back
	vmcResultMax      = 64 << 20  // what vmc_render.py found, read back
	vmcRunMarker      = "chimera-vmc: "
	vmcOutlineGrey    = 26 // the outline's grey in the clay and parts passes
)

// vmcBlenderLimits are how long a run may take (tests make them shorter): the setup's, a script's build (or
// a model's import), a whole render, and the look for the files a .blend uses.
var vmcBlenderLimits = struct{ setup, build, render, refs time.Duration }{
	setup: 3 * time.Minute, build: 2 * time.Minute, render: 5 * time.Minute, refs: time.Minute,
}

// vmcIDsColours, when above 0, is how many colours the ids pass has (tests: the 29,791 there are run out
// only past that many parts).
var vmcIDsColours = 0

// vmcBlenderTimes, when set, hears how long each part of a run took, in seconds (timing runs and tests):
// "facts", "<pass> <view>" and "all" as vmc_render.py says them, "run" for the whole run, and "load" for
// what came before vmc_render.py's work (Blender starting, the file opening): the run less "all".
var vmcBlenderTimes func(stage string, times map[string]float64)

// vmcPartsPalette is the parts pass's colours (sRGB): 20 hues round the colour wheel at one lightness
// (OKLCH 0.72, chroma 0.115), each far from the one before, for the parts with the most pixels in a view,
// biggest first (vmcPartsColours). The rest are grey.
var vmcPartsPalette = [][3]int{
	{226, 133, 148}, {131, 181, 107}, {125, 164, 237}, {228, 136, 124}, {102, 186, 131}, {151, 156, 235}, {224, 141, 101},
	{71, 188, 156}, {173, 148, 227}, {215, 148, 82}, {45, 187, 180}, {193, 142, 213}, {200, 157, 72}, {43, 184, 202},
	{208, 137, 194}, {181, 166, 73}, {67, 179, 219}, {220, 134, 172}, {158, 174, 86}, {96, 172, 231},
}

// newVMCBlenderRenderer is the renderer for kind "blend", "script" or "glb".
func newVMCBlenderRenderer(kind string) vmcRenderer { return &vmcBlenderRenderer{kind: kind} }

type vmcBlenderRenderer struct {
	kind string
	// built is a scene Setup built (a script run, a model imported), by what it was built from
	// (vmcBuiltKey): init's Render takes it rather than build it again.
	built map[string][]byte
	// notes are what Setup has to say in round 0 (the parts the framing left out): init's Render says them.
	notes []string
}

func errVMCNoSandbox() error {
	return errors.New("this computer can't run Blender in a sandbox" + inBrackets(bwrapStuck()) + ", so it can't render a Blender subject")
}

// ---------- the three steps ----------

func (r *vmcBlenderRenderer) Setup(ctx context.Context, project string, rig *VMCRig) error {
	blender, _, err := vmcBlenderFor(*rig)
	if err != nil {
		return err
	}
	run, done, err := vmcRunFolder()
	if err != nil {
		return err
	}
	defer done()
	var blend string
	switch r.kind {
	case "blend":
		src, err := vmcSafeRel(project, rig.Subject)
		if err != nil {
			return err
		}
		blend = filepath.Join(run, "state", filepath.FromSlash(rig.Subject))
		if err := vmcRunCopy(src, blend); err != nil {
			return err
		}
	case "script", "glb":
		var rels []string
		var left []vmcLeftOut
		if r.kind == "script" {
			if rels, left, err = vmcScriptFiles(project, *rig); err != nil {
				return err
			}
		} else {
			rels = vmcModelFiles(project, rig.Subject)
		}
		sum, err := vmcSumFiles(project, rels)
		if err != nil {
			return err
		}
		blend = filepath.Join(run, "built.blend")
		if err := vmcBuildScene(ctx, blender, r.kind, project, rig.Subject, rels, left, rig.Seed, blend); err != nil {
			return err
		}
		if st, err := os.Stat(blend); err == nil && st.Size() <= vmcBuiltMax {
			if b, err := os.ReadFile(blend); err == nil {
				r.built = map[string][]byte{vmcBuiltKey(sum, *rig, blender): b}
			}
		}
	default:
		return fmt.Errorf("Blender can't render a %q subject", r.kind)
	}
	var info vmcBlenderInfo
	if _, err := vmcBlenderJob(ctx, blender, run, blend, map[string]any{"mode": "setup"}, vmcBlenderLimits.setup, &info); err != nil {
		return fmt.Errorf("couldn't look at %s in Blender: %w", path.Base(rig.Subject), err)
	}
	framed := len(rig.Views) == 0 || slices.ContainsFunc(rig.Views, func(v VMCView) bool { return v.Kind == "persp" || v.Kind == "ortho" })
	if err := vmcBlenderViews(info, rig, r.kind); err != nil {
		return err
	}
	// The cube grid's frame, from the parts as round 0's facts have them (the same file), by the comparison's
	// own rule for what's a backdrop (vmcSceneBox): fixed from now on.
	rig.Grid = nil
	if !rig.GridOff && info.GridParts != nil {
		g, err := vmcGridFrameFor(VMCFacts{Units: "m", Parts: info.GridParts}, rig.GridCube)
		if err != nil {
			return err
		}
		rig.Grid = g
	}
	if framed && len(info.LeftOut) > 0 {
		// Round 0 says so (a floor or a backdrop far bigger than the rest): a person sees why it's cut off.
		r.notes = append(r.notes, fmt.Sprintf("The views were framed without %s, much bigger than the rest (a floor or a backdrop, say), so the views show %s only in part.",
			vmcAndList(vmcShownList(info.LeftOut), 4), map[bool]string{true: "it", false: "them"}[len(info.LeftOut) == 1]))
	}
	return nil
}

// Plan is what a round keeps of the subject: a .blend with the .blend files it links from (and the pictures it
// uses when the rig has the look pass), a script and its folder's files (with a note of what was left out,
// not in the sum), a model and what it loads. A snap sums them where they are and copies them only when that
// isn't the last round's sum.
func (r *vmcBlenderRenderer) Plan(ctx context.Context, project string, rig VMCRig) (vmcKeepPlan, error) {
	switch r.kind {
	case "blend":
		rels := []string{rig.Subject}
		// The .blend files it links from are part of it (a part linked from props.blend is in the pictures and
		// the facts); the pictures, fonts and sounds it uses only show in the look pass. Blender is asked which
		// they are only when there's a library to find: another .blend in the project (one outside it can't be
		// kept with it), or the look pass.
		look := slices.Contains(rig.Passes, "look")
		if look || vmcOtherBlends(project, rig) {
			more, err := vmcBlendRefs(ctx, project, rig, look)
			if err != nil {
				return nil, err
			}
			rels = append(rels, more...)
		}
		return vmcPlanFiles(project, rels)
	case "script":
		rels, left, err := vmcScriptFiles(project, rig)
		if err != nil {
			return nil, err
		}
		plan, err := vmcPlanFiles(project, rels)
		if err != nil {
			return nil, err
		}
		if len(left) > 0 {
			note, err := vmcJSONBytes(left)
			if err != nil {
				return nil, err
			}
			// The sources alone count: the scene built from them is made in Render, and differs from build to
			// build, and what was left out is said, not kept.
			plan = append(plan, vmcKeepFile{Rel: vmcScriptKeptNote, Data: note})
		}
		return plan, nil
	case "glb":
		return vmcPlanFiles(project, vmcModelFiles(project, rig.Subject))
	}
	return nil, fmt.Errorf("Blender can't render a %q subject", r.kind)
}

func (r *vmcBlenderRenderer) Keep(ctx context.Context, project string, rig VMCRig, state string) (string, error) {
	return vmcKeepNow(ctx, r, project, rig, state)
}

func (r *vmcBlenderRenderer) Render(ctx context.Context, state string, rig VMCRig, views string) (VMCFacts, error) {
	blender, note, err := vmcBlenderFor(rig)
	if err != nil {
		return VMCFacts{}, err
	}
	jobViews := make([]vmcJobView, 0, len(rig.Views))
	for _, v := range rig.Views {
		jv, err := vmcJobViewOf(v)
		if err != nil {
			return VMCFacts{}, err
		}
		jobViews = append(jobViews, jv)
	}
	blend := filepath.Join(state, filepath.FromSlash(rig.Subject))
	if r.kind != "blend" {
		if blend, err = r.stateScene(ctx, blender, state, rig); err != nil {
			return VMCFacts{}, err
		}
	}
	whole := r.kind == "blend" // a .blend opens beside what was kept with it; a built scene holds all it needs
	var crash vmcBlenderCrash
	facts, err := vmcRenderOnce(ctx, blender, state, blend, whole, rig, jobViews, views, 1)
	if errors.As(err, &crash) && ctx.Err() == nil {
		log.Printf("vmc: Blender stopped while rendering %s (%v); trying once more:\n%s", rig.Subject, crash.err, tail(crash.out, 3000))
		if facts, err = vmcRenderOnce(ctx, blender, state, blend, whole, rig, jobViews, views, 2); err == nil {
			facts.Notes = append(facts.Notes, "Blender stopped once while rendering this round; it was rendered again.")
		}
	}
	if err != nil {
		return VMCFacts{}, err
	}
	if note != "" {
		facts.Notes = append(facts.Notes, note)
	}
	facts.Notes = append(facts.Notes, r.notes...) // Setup's, once: init's round 0
	r.notes = nil
	return facts, nil
}

// stateScene is a script's or a model's scene in the state, state/state.blend: there already when the round
// is rendered again, else Setup's build of the same sources, else built now.
func (r *vmcBlenderRenderer) stateScene(ctx context.Context, blender, state string, rig VMCRig) (string, error) {
	blend := filepath.Join(state, "state.blend")
	if st, err := os.Lstat(blend); err == nil && st.Mode().IsRegular() {
		return blend, nil
	}
	rels, err := vmcFilesUnder(state)
	if err != nil {
		return "", err
	}
	sum, err := vmcSumFiles(state, rels)
	if err != nil {
		return "", err
	}
	if b, ok := r.built[vmcBuiltKey(sum, rig, blender)]; ok {
		delete(r.built, vmcBuiltKey(sum, rig, blender))
		return blend, vmcAtomicWrite(blend, b)
	}
	run, done, err := vmcRunFolder()
	if err != nil {
		return "", err
	}
	defer done()
	var left []vmcLeftOut
	_ = vmcReadJSON(filepath.Join(state, vmcScriptKeptNote), &left)
	built := filepath.Join(run, "built.blend")
	if err := vmcBuildScene(ctx, blender, r.kind, state, rig.Subject, rels, left, rig.Seed, built); err != nil {
		return "", err
	}
	return blend, vmcCopyFile(built, blend)
}

func vmcBuiltKey(sum string, rig VMCRig, blender string) string {
	return fmt.Sprintf("%s|%d|%s", sum, rig.Seed, blender)
}

// ---------- the Blender ----------

// vmcBlenderFor is the Blender a ledger renders with: the one its rig records, else (when that one isn't
// there any more) the one Chimera finds, with a note saying so. A rig read from vmc.json names its Blender
// in a file anyone could have written (a visual memory shipped in someone's project), so that one is run,
// even just to ask its version, only when it's one Chimera finds on this computer by itself or was given in
// this run (vmcBlenderTrusted); else the one Chimera finds renders, with a note. Older than 3.6, or no
// sandbox here: no.
func vmcBlenderFor(rig VMCRig) (blender, note string, err error) {
	blender, version := rig.Blender, rig.BlenderVersion
	there := blender != "" && fileExists(blender)
	foreign := there && rig.loaded && !vmcBlenderTrusted(blender)
	if !there || foreign {
		found, v := vmcFindBlender()
		switch {
		case found == "" && foreign:
			return "", "", fmt.Errorf("the Blender this visual memory names, %s, isn't one Chimera finds on this computer by itself, so it isn't run, and there's no other: give the Blender to render with (chimera vmc snap --blender)", vmcShown(blender))
		case found == "":
			return "", "", errors.New("Blender isn't installed on this computer, so a Blender subject can't be rendered")
		case foreign:
			note = fmt.Sprintf("Rendered with Blender %s (%s): the Blender this visual memory names, %s, isn't one Chimera finds on this computer by itself, so it isn't run (chimera vmc snap --blender gives one to render with), and the pictures may differ a little from earlier rounds'.", vmcOr(v, "(version unknown)"), found, vmcShown(blender))
		case blender != "":
			note = fmt.Sprintf("Rendered with Blender %s: the one this visual memory was started with (%s) isn't there any more, so the pictures may differ a little from earlier rounds'.", vmcOr(v, "(version unknown)"), vmcShown(blender))
		}
		blender, version = found, v
	} else if now := blenderVersionOf(blender); now != "" {
		if version != "" && now != version {
			note = fmt.Sprintf("Rendered with Blender %s: the Blender this visual memory was started with has been updated since (it was %s), so the pictures may differ a little from earlier rounds'.", now, version)
		}
		version = now
	}
	if version == "" {
		version = blenderVersionOf(blender)
	}
	if version != "" && !blenderAtLeast(version, [2]int{3, 6}) {
		return "", "", fmt.Errorf("Blender %s is too old for a visual memory: it needs 3.6 or newer", version)
	}
	if fencesAgain(); !canSandbox() {
		return "", "", errVMCNoSandbox()
	}
	return blender, note, nil
}

func vmcOr(s, otherwise string) string {
	if s == "" {
		return otherwise
	}
	return s
}

// vmcGivenBlenders are the Blenders this run was given by whoever started it (init's --blender, the Blender
// a long task inits with, a snap's --blender), by their real paths: theirs to choose, so trusted when a
// vmc.json names one later in the same run (a long task's next round). Never one read from a file.
var vmcGivenBlenders sync.Map

// vmcGiveBlender trusts p for the rest of this run.
func vmcGiveBlender(p string) {
	if real := vmcRealFile(p); real != "" {
		vmcGivenBlenders.Store(real, true)
	}
}

// vmcBlenderTrusted says whether a Blender named in vmc.json may be run: it's one Chimera finds on this
// computer by itself (vmcBlenderPlaces, as findBlender looks), or one this run was given. Compared by real
// paths, so a link in someone's project to a Blender is that Blender, and a program in it is no Blender.
func vmcBlenderTrusted(p string) bool {
	real := vmcRealFile(p)
	if real == "" {
		return false
	}
	if _, ok := vmcGivenBlenders.Load(real); ok {
		return true
	}
	for _, c := range vmcBlenderPlaces() {
		if vmcRealFile(c) == real {
			return true
		}
	}
	return false
}

// vmcBlenderPlaces are the Blender programs Chimera finds on this computer by itself, the places findBlender
// (tools.go) looks in: a test's stand-in (CHIMERA_TEST_BLENDER, the person's own setting), the apps on a Mac,
// Program Files, the usual folders on Linux, what Chimera's own install put in place, and the PATH's (with
// the app a launcher starts), and findBlender's own pick.
func vmcBlenderPlaces() []string {
	var out []string
	if p := os.Getenv("CHIMERA_TEST_BLENDER"); p != "" {
		out = append(out, p)
	}
	home := homeDir()
	glob := func(parts ...string) {
		if parts[0] == "" {
			return // an unset folder (ProgramFiles) would glob where Chimera runs
		}
		m, _ := filepath.Glob(filepath.Join(parts...))
		out = append(out, m...)
	}
	switch runtime.GOOS {
	case "darwin":
		for _, root := range []string{systemApplications, filepath.Join(home, "Applications")} {
			m, _ := filepath.Glob(filepath.Join(root, "Blender*.app"))
			for _, app := range m {
				out = append(out, filepath.Join(app, "Contents", "MacOS", "Blender"))
			}
		}
	case "windows":
		glob(os.Getenv("ProgramFiles"), "Blender Foundation", "Blender*", "blender.exe")
		glob(home, "chimera-tools", "blender", "blender-*-windows-*", "blender.exe")
	default:
		out = append(out, "/snap/bin/blender", inSnap["blender"], "/usr/bin/blender", "/usr/local/bin/blender")
		glob("/opt", "blender*", "blender")
		glob(home, "Downloads", "blender-*-linux-*", "blender")
	}
	if runtime.GOOS != "windows" {
		glob(home, "chimera-tools", "blender", "blender-*", "blender")
	}
	if p, err := exec.LookPath("blender"); err == nil {
		out = append(out, p)
		if app := launcherTarget(p); app != "" {
			out = append(out, app)
		}
	}
	if p, _ := findBlender(); p != "" {
		out = append(out, p)
	}
	return out
}

// vmcRealFile is a file's real path (absolute, links resolved), "" when there's none.
func vmcRealFile(p string) string {
	if p == "" {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return ""
	}
	return filepath.Clean(real)
}

// ---------- runs ----------

// vmcRunFolder is a throwaway folder for one Blender run: in the system's temporary folder (outside /Users
// and /Volumes, which the sandbox hides), its links resolved (the sandbox goes by real paths). done removes it.
func vmcRunFolder() (string, func(), error) {
	run, err := vmcTempDir("run")
	if err != nil {
		return "", nil, err
	}
	if real, err := filepath.EvalSymlinks(run); err == nil {
		run = real
	}
	return run, func() { os.RemoveAll(run) }, nil
}

// vmcRunCopy copies a file into a run's folder (a plain copy: the folder is thrown away after the run).
func vmcRunCopy(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	return copyFile(src, dst)
}

// vmcBlenderCrash is a run that ended badly with no reason of its own: no "error" line, no Python error.
type vmcBlenderCrash struct {
	err error
	out string
}

func (e vmcBlenderCrash) Error() string { return fmt.Sprintf("Blender stopped (%v)", e.err) }

// vmcBlenderRun runs Blender with args in run, the folder of this run (the only one it may write, and its
// working folder), sandboxed, under the watchdog, within limit, with env added to the sandbox's bare one.
// It gives the end of what Blender printed, with run's path taken out. An error says why in words: the
// renderer's own reason ("chimera-vmc: error …"), the time limit, the sandbox, or a Python error (a
// *vmcPyError, for the caller to word); anything else is a vmcBlenderCrash.
func vmcBlenderRun(ctx context.Context, blender, run string, args []string, limit time.Duration, env ...string) (string, error) {
	argv, _, ok := sandboxedWith(blender, args, run)
	if !ok {
		return "", errVMCNoSandbox()
	}
	alive, keep, err := os.Pipe()
	if err != nil {
		return "", err
	}
	defer alive.Close()
	defer keep.Close()
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := watchedCommand(cctx, append([]string{"/bin/sh", "-c", watchdog, "chimera-vmc"}, argv...), run, alive, keep)
	cmd.Env = append(cmd.Env, env...)
	var mu sync.Mutex
	why := ""
	times := map[string]float64{}
	out := &tailBuffer{max: 16000}
	cmd.Stdout = io.MultiWriter(out, &lineWriter{fn: func(l string) {
		rest, ok := strings.CutPrefix(l, vmcRunMarker)
		if !ok {
			return
		}
		word, arg, _ := strings.Cut(rest, " ")
		mu.Lock()
		defer mu.Unlock()
		switch word {
		case "error":
			why = arg
		case "time":
			if i := strings.LastIndexByte(arg, ' '); i > 0 {
				if s, err := strconv.ParseFloat(arg[i+1:], 64); err == nil {
					times[arg[:i]] = s
				}
			}
		}
	}})
	cmd.Stderr = out
	start := time.Now()
	err = runWatched(cmd)
	killGroup(cmd)
	said := hidePaths(out.String(), run)
	mu.Lock()
	reason := why
	times["run"] = time.Since(start).Seconds()
	if all, ok := times["all"]; ok && times["run"] > all {
		times["load"] = times["run"] - all // Blender starting and opening the file, before vmc_render.py's work
	}
	mu.Unlock()
	if vmcBlenderTimes != nil {
		mode := "run"
		for i, a := range args {
			if a == "--" && i+1 < len(args) {
				mode = vmcJobMode(args[i+1])
			}
		}
		vmcBlenderTimes(mode, times)
	}
	switch {
	case ctx.Err() != nil:
		return said, ctx.Err()
	case cctx.Err() == context.DeadlineExceeded:
		return said, vmcTimeout{limit}
	case err == errTooBig:
		return said, err
	case reason != "":
		return said, errors.New(reason)
	case err != nil:
		if sandboxDidNotStart(said) {
			return said, errors.New("the sandbox couldn't start Blender")
		}
		if e, ok := lastPyError(said); ok {
			return said, &vmcPyError{e}
		}
		return said, vmcBlenderCrash{err: err, out: said}
	}
	return said, nil
}

func vmcJobMode(job string) string {
	var j struct {
		Mode string `json:"mode"`
	}
	if b, err := os.ReadFile(job); err == nil && json.Unmarshal(b, &j) == nil && j.Mode != "" {
		return j.Mode
	}
	return "run"
}

// vmcTimeout is a run that wasn't done within its limit.
type vmcTimeout struct{ limit time.Duration }

func (e vmcTimeout) Error() string { return "Blender wasn't done after " + vmcDuration(e.limit) }

func vmcDuration(d time.Duration) string {
	switch {
	case d >= time.Minute && d%time.Minute == 0:
		if d == time.Minute {
			return "a minute"
		}
		return fmt.Sprintf("%d minutes", int(d/time.Minute))
	case d == time.Second:
		return "a second"
	case d >= time.Second:
		return fmt.Sprintf("%.0f seconds", d.Seconds())
	}
	return d.String()
}

// vmcPyError is a Python error that ended a run.
type vmcPyError struct{ e pyError }

func (p *vmcPyError) Error() string { return "Blender stopped on " + errLine(p.e) }

// vmcBlenderJob runs vmc_render.py in Blender on blend (a .blend in run) with job (its "mode" and what that
// needs; the paths it reads and writes are filled in here) and reads what it found into result.
func vmcBlenderJob(ctx context.Context, blender, run, blend string, job map[string]any, limit time.Duration, result any) (string, error) {
	me := filepath.Join(run, ".chimera-vmc")
	if err := os.MkdirAll(me, 0o700); err != nil {
		return "", err
	}
	script := filepath.Join(me, "vmc_render.py")
	if err := os.WriteFile(script, []byte(vmcRenderScript), 0o600); err != nil {
		return "", err
	}
	job["result"] = filepath.Join(me, "result.json")
	if blend != "" {
		job["blend"] = blend
	}
	jb, err := json.Marshal(job)
	if err != nil {
		return "", err
	}
	jobPath := filepath.Join(me, "job.json")
	if err := os.WriteFile(jobPath, jb, 0o600); err != nil {
		return "", err
	}
	args := []string{"-b", "--factory-startup", "--disable-autoexec"}
	if blend != "" {
		args = append(args, blend)
	}
	args = append(args, "--python-exit-code", "1", "--python", script, "--", jobPath)
	said, err := vmcBlenderRun(ctx, blender, run, args, limit)
	if err != nil {
		var pe *vmcPyError
		var crash vmcBlenderCrash
		switch {
		case errors.As(err, &pe):
			return said, fmt.Errorf("Chimera's renderer stopped on %s", errLine(pe.e))
		case blend != "" && errors.As(err, &crash):
			// Blender couldn't read the file (it quits before any script runs): its own reason, and no
			// second try, which would only say the same.
			if why := vmcBlendReadFailure(said); why != "" {
				return said, fmt.Errorf("Blender couldn't open %s (%s): it may be damaged, or from a newer Blender", filepath.Base(blend), why)
			}
		}
		return said, err
	}
	if err := vmcReadResult(job["result"].(string), result); err != nil {
		return said, vmcBlenderCrash{err: err, out: said}
	}
	return said, nil
}

// vmcBlendReadRe is Blender's line when it can't read a .blend: "ERROR Failed to read blend file '…': Missing
// DNA block" (5.x), "Error: Failed to read blend file '…', not a blend file" (3.6), "File format is not
// supported in file "…"".
var vmcBlendReadRe = regexp.MustCompile(`(?m)(?:\bERROR|^Error:)\s+((?:Failed to read blend file|File format is not supported|Cannot read file|Unable to open)[^\n]*)`)

var vmcQuotedPathRe = regexp.MustCompile(`\s*(?:in file\s*)?["'][^"']*["']`)

// vmcBlendReadFailure is Blender's reason for not reading a .blend, from what it printed, with the file's
// path taken out ("Failed to read blend file: Missing DNA block"); empty when it didn't say one.
func vmcBlendReadFailure(said string) string {
	m := vmcBlendReadRe.FindStringSubmatch(said)
	if m == nil {
		return ""
	}
	why := vmcQuotedPathRe.ReplaceAllString(m[1], "")
	return strings.TrimSpace(strings.TrimSuffix(why, "."))
}

// vmcReadResult reads a run's result: a plain file (it was written in the sandbox), JSON, not too big.
func vmcReadResult(p string, v any) error {
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() > vmcResultMax {
		return errors.New("it wrote no result")
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("its result isn't JSON: %v", err)
	}
	return nil
}

// vmcBuildScene makes a scene from a script or a model kept in from (a project, or a round's state laid out
// as one): their files (rels) copied into a run of its own and Blender's run there (a script seeded and run
// in the scene Blender starts with, its folder the run's own; a model imported into an empty one), then the
// scene it leaves copied to dst.
func vmcBuildScene(ctx context.Context, blender, kind, from, subject string, rels []string, left []vmcLeftOut, seed int, dst string) error {
	run, done, err := vmcRunFolder()
	if err != nil {
		return err
	}
	defer done()
	me := filepath.Join(run, ".chimera-vmc")
	if err := os.MkdirAll(me, 0o700); err != nil {
		return err
	}
	save, result := filepath.Join(me, "state.blend"), filepath.Join(me, "result.json")
	job := map[string]any{"mode": "build", "seed": seed, "save": save, "result": result}
	var args []string
	var env []string
	if kind == "script" {
		// The script's folder is the run's: what it opens beside it, it finds there.
		dir := path.Dir(subject)
		for _, rel := range rels {
			in := rel
			if dir != "." {
				var ok bool
				if in, ok = strings.CutPrefix(rel, dir+"/"); !ok {
					continue
				}
			}
			if err := vmcRunCopy(filepath.Join(from, filepath.FromSlash(rel)), filepath.Join(run, filepath.FromSlash(in))); err != nil {
				return err
			}
		}
		script := filepath.Join(run, filepath.FromSlash(path.Base(subject)))
		// Blender's Python reads no environment unless told to, and PYTHONHASHSEED keeps a set's order (of
		// strings) the same from build to build; the environment is the sandbox's bare one.
		args = []string{"-b", "--factory-startup", "--python-use-system-env", "--python-exit-code", "1", "--python", filepath.Join(me, "vmc_render.py"),
			"--python", script, "--python-expr", "import sys; sys._chimera_vmc_save()", "--", filepath.Join(me, "job.json")}
		env = []string{"PYTHONHASHSEED=0"}
	} else {
		for _, rel := range rels {
			if err := vmcRunCopy(filepath.Join(from, filepath.FromSlash(rel)), filepath.Join(run, "in", filepath.FromSlash(rel))); err != nil {
				return err
			}
		}
		job["mode"] = "import"
		job["model"] = filepath.Join(run, "in", filepath.FromSlash(subject))
		args = []string{"-b", "--factory-startup", "--python-exit-code", "1", "--python", filepath.Join(me, "vmc_render.py"), "--", filepath.Join(me, "job.json")}
	}
	if err := os.WriteFile(filepath.Join(me, "vmc_render.py"), []byte(vmcRenderScript), 0o600); err != nil {
		return err
	}
	jb, _ := json.Marshal(job)
	if err := os.WriteFile(filepath.Join(me, "job.json"), jb, 0o600); err != nil {
		return err
	}
	if _, err = vmcBlenderRun(ctx, blender, run, args, vmcBlenderLimits.build, env...); err != nil {
		var pe *vmcPyError
		var to vmcTimeout
		var crash vmcBlenderCrash
		switch {
		case kind == "script" && errors.As(err, &pe):
			if why := vmcScriptMissing(pe.e, left, subject); why != "" {
				return fmt.Errorf("%w. %s", vmcScriptError(pe.e), why)
			}
			return vmcScriptError(pe.e)
		case kind == "script" && errors.As(err, &to):
			return fmt.Errorf("the script wasn't done after %s", vmcDuration(to.limit))
		case kind == "script" && errors.As(err, &crash):
			return fmt.Errorf("Blender stopped while running the script (%v), before its scene could be kept", crash.err)
		case errors.As(err, &pe):
			return fmt.Errorf("Chimera's importer stopped on %s", errLine(pe.e))
		}
		return err
	}
	var res struct {
		Saved bool `json:"saved"`
	}
	if vmcReadResult(result, &res) != nil || !res.Saved || !vmcPlainFile(save, 0) {
		if kind == "script" {
			return errors.New("the script stopped Blender before its scene could be kept (does it quit Blender or call sys.exit?)")
		}
		return errors.New("Blender didn't save the model's scene")
	}
	return vmcCopyFile(save, dst)
}

// vmcScriptError words a script's own Python error: where in the script (or the files beside it) it
// stopped, and why, as the result check reads errors (lastPyError).
func vmcScriptError(e pyError) error {
	for i := len(e.Frames) - 1; i >= 0; i-- {
		f := e.Frames[i]
		if f.Line > 0 && !filepath.IsAbs(f.File) && !strings.HasPrefix(f.File, ".chimera-vmc/") && !strings.HasPrefix(f.File, "<") {
			return fmt.Errorf("the script stopped at line %d of %s: %s", f.Line, f.File, errLine(e))
		}
	}
	if len(e.Frames) > 0 && strings.HasPrefix(e.Frames[len(e.Frames)-1].File, ".chimera-vmc/") {
		return fmt.Errorf("Chimera couldn't start the script: %s", errLine(e))
	}
	return fmt.Errorf("the script stopped: %s", errLine(e))
}

// vmcPlainFile says whether p is a plain file (not a link) of at most max bytes (0: any).
func vmcPlainFile(p string, max int64) bool {
	st, err := os.Lstat(p)
	return err == nil && st.Mode().IsRegular() && (max == 0 || st.Size() <= max)
}

// ---------- the render ----------

// vmcJobView is a view as vmc_render.py takes it.
type vmcJobView struct {
	Name       string     `json:"name"`
	Ortho      bool       `json:"ortho"`
	Matrix     []float64  `json:"matrix"`
	Lens       float64    `json:"lens,omitempty"`
	Sensor     float64    `json:"sensor,omitempty"`
	OrthoScale float64    `json:"ortho_scale,omitempty"`
	Clip       []float64  `json:"clip"`
	Shift      [2]float64 `json:"shift"`
	Width      int        `json:"width"`
	Height     int        `json:"height"`
}

// vmcJobViewOf checks a rig's view for rendering (its camera frozen at setup) and gives it as the job has it.
func vmcJobViewOf(v VMCView) (vmcJobView, error) {
	jv := vmcJobView{Name: v.Name, Matrix: v.Matrix, Lens: v.Lens, Sensor: v.Sensor, OrthoScale: v.Ortho, Clip: v.Clip,
		Shift: vmcViewShift(v), Width: v.Width, Height: v.Height}
	switch v.Kind {
	case "ortho":
		jv.Ortho = true
	case "camera":
		jv.Ortho = v.Ortho > 0
	case "persp":
	default:
		return vmcJobView{}, fmt.Errorf("view %s is a %s view, which a Blender subject doesn't have", v.Name, v.Kind)
	}
	ok := len(v.Matrix) == 16 && len(v.Clip) == 2 && v.Clip[0] >= 0 && v.Clip[1] > v.Clip[0] &&
		v.Width > 0 && v.Height > 0 && v.Width <= vmcSizeMax && v.Height <= vmcSizeMax
	for _, x := range append(append(slices.Clone(v.Matrix), v.Clip...), v.Lens, v.Sensor, v.Ortho, jv.Shift[0], jv.Shift[1]) {
		ok = ok && !math.IsNaN(x) && !math.IsInf(x, 0)
	}
	if jv.Ortho {
		ok = ok && v.Ortho > 0
	} else {
		ok = ok && v.Lens > 0 && v.Sensor > 0 && v.Clip[0] > 0
	}
	if !ok {
		return vmcJobView{}, fmt.Errorf("view %s has no camera frozen for it (start the visual memory again to set its views up)", v.Name)
	}
	return jv, nil
}

// vmcRenderOnce renders blend (a .blend kept in state) from a run of its own: the facts, then each view's
// passes, read back and written into views. whole copies the whole state into the run, laid out as in the
// project (a .blend and the files it uses); else the .blend alone.
func vmcRenderOnce(ctx context.Context, blender, state, blend string, whole bool, rig VMCRig, jv []vmcJobView, views string, try int) (VMCFacts, error) {
	run, done, err := vmcRunFolder()
	if err != nil {
		return VMCFacts{}, err
	}
	defer done()
	var inRun string
	if !whole {
		inRun = filepath.Join(run, "state.blend")
		if err := vmcRunCopy(blend, inRun); err != nil {
			return VMCFacts{}, err
		}
	} else {
		rels, err := vmcFilesUnder(state)
		if err != nil {
			return VMCFacts{}, err
		}
		for _, rel := range rels {
			if err := vmcRunCopy(filepath.Join(state, filepath.FromSlash(rel)), filepath.Join(run, "state", filepath.FromSlash(rel))); err != nil {
				return VMCFacts{}, err
			}
		}
		inRun = filepath.Join(run, "state", filepath.FromSlash(rig.Subject))
	}
	out := filepath.Join(run, ".chimera-vmc", "out")
	job := map[string]any{"mode": "render", "out": out, "views": jv, "passes": rig.Passes, "seed": rig.Seed,
		"kind": rig.Kind, "palette": vmcPartsPalette, "try": try}
	if rig.Grid != nil {
		job["grid"] = rig.Grid // measured in the same run as the facts
	}
	if vmcIDsColours > 0 {
		job["ids_colours"] = vmcIDsColours
	}
	var facts VMCFacts
	if _, err := vmcBlenderJob(ctx, blender, run, inRun, job, vmcBlenderLimits.render, &facts); err != nil {
		var to vmcTimeout
		if errors.As(err, &to) {
			return VMCFacts{}, fmt.Errorf("its render wasn't done after %s", vmcDuration(to.limit))
		}
		return VMCFacts{}, err
	}
	facts.Version, facts.Kind, facts.Units = vmcVersion, rig.Kind, "m"
	if facts.Views == nil {
		facts.Views = map[string]VMCViewFacts{}
	}
	for _, v := range jv {
		if _, ok := facts.Views[v.Name]; !ok {
			return VMCFacts{}, vmcBlenderCrash{err: fmt.Errorf("no facts for view %s", v.Name)}
		}
		if err := vmcTakePictures(out, v, rig.Passes, views); err != nil {
			return VMCFacts{}, err
		}
	}
	facts.Notes = append([]string{"Rendered with Cycles on the processor (Blender's Workbench can't run in the sandbox here): the clay has no cavity shading, and its outlines are drawn from the ids pass."}, facts.Notes...)
	return facts, nil
}

// vmcTakePictures reads a view's pictures as Blender wrote them in out (outside the sandbox now: plain files
// of the view's size, each a PNG) and writes them into views: ids as exact RGB, clay and parts with the
// parts' outlines drawn from ids (RGBA, see-through around the subject), look as RGB.
func vmcTakePictures(out string, v vmcJobView, passes []string, views string) error {
	read := func(pass string) (*image.NRGBA, error) {
		p := filepath.Join(out, v.Name+"."+pass+".png")
		if !vmcPlainFile(p, vmcOutFileMax) {
			return nil, fmt.Errorf("Blender didn't render the %s pass of view %s", pass, v.Name)
		}
		img, err := vmcReadPNG(p)
		if err != nil {
			return nil, err
		}
		if img.Rect.Dx() != v.Width || img.Rect.Dy() != v.Height {
			return nil, fmt.Errorf("the %s pass of view %s came out %d × %d, not %d × %d", pass, v.Name, img.Rect.Dx(), img.Rect.Dy(), v.Width, v.Height)
		}
		return img, nil
	}
	ids, err := read("ids")
	if err != nil {
		return err
	}
	for _, pass := range passes {
		dst := filepath.Join(views, v.Name+"."+pass+".png")
		var err error
		switch pass {
		case "ids":
			err = vmcWritePNG(dst, vmcOpaque(ids))
		case "clay", "parts":
			var img *image.NRGBA
			if img, err = read(pass); err == nil {
				vmcOutline(img, ids)
				err = vmcWritePNG(dst, img)
			}
		case "look":
			var img *image.NRGBA
			if img, err = read(pass); err == nil {
				err = vmcWritePNG(dst, vmcOpaque(img))
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// vmcOpaque is img as an opaque *image.RGBA, which vmcWritePNG writes as RGB.
func vmcOpaque(img *image.NRGBA) *image.RGBA {
	out := image.NewRGBA(img.Rect)
	for i := 0; i < len(img.Pix); i += 4 {
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = img.Pix[i], img.Pix[i+1], img.Pix[i+2], 255
	}
	return out
}

// vmcOutline draws the parts' outlines on img (a clay or parts picture) from the ids pass of the same view:
// a pixel of a part beside a pixel of another part, or of nothing, goes dark, as Workbench outlines its
// objects. The edges of the picture don't count as nothing.
func vmcOutline(img, ids *image.NRGBA) {
	if img.Rect != ids.Rect {
		return
	}
	w, h := ids.Rect.Dx(), ids.Rect.Dy()
	at := func(x, y int) uint32 {
		i := y*ids.Stride + x*4
		return uint32(ids.Pix[i])<<16 | uint32(ids.Pix[i+1])<<8 | uint32(ids.Pix[i+2])
	}
	for y := range h {
		for x := range w {
			k := at(x, y)
			if k == 0 {
				continue
			}
			if x > 0 && at(x-1, y) != k || x+1 < w && at(x+1, y) != k || y > 0 && at(x, y-1) != k || y+1 < h && at(x, y+1) != k {
				i := y*img.Stride + x*4
				img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = vmcOutlineGrey, vmcOutlineGrey, vmcOutlineGrey, 255
			}
		}
	}
}

// vmcPartsColours are the parts pass's colours in a view ("#rrggbb"), as vmc_render.py gave them: the
// palette's, in order, to the parts with the most pixels in the view's ids pass (equal counts by name); a
// part not among them is grey. For a legend beside the parts pass.
func vmcPartsColours(vf VMCViewFacts) map[string]string {
	names := make([]string, 0, len(vf.Pixels))
	for n, px := range vf.Pixels {
		if px > 0 {
			names = append(names, n)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := vf.Pixels[names[i]], vf.Pixels[names[j]]
		return a > b || a == b && names[i] < names[j]
	})
	out := map[string]string{}
	for i, n := range names {
		if i == len(vmcPartsPalette) {
			break
		}
		c := vmcPartsPalette[i]
		out[n] = fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2])
	}
	return out
}

// ---------- what's kept ----------

// vmcScriptSources are the files kept with a script: the script, then every file in its folder and below it
// (paths relative to the project, in order), up to vmcScriptFilesMax in all, leaving out hidden names, files
// over vmcScriptFileMax, a visual memory's own folder (this one, or another), Python's caches, Blender's
// .blend1 backups, links leading out of the project, and a state.blend beside the script (the name its built
// scene takes in the state).
func vmcScriptSources(project string, rig VMCRig) ([]string, error) {
	rels, _, err := vmcScriptFiles(project, rig)
	return rels, err
}

// vmcLeftOut is a file of a script's folder that wasn't kept with it, and why: a script that stops on it
// says so (vmcScriptMissing), since in the sandbox only what was kept is there.
type vmcLeftOut struct {
	Path string `json:"path"` // relative to the project, with slashes; a folder's ends in "/"
	Why  string `json:"why"`
}

// vmcScriptKeptNote is the file in a script's state/ that says what was left out of its folder (hidden, so
// it's neither a source nor copied into the script's run).
const vmcScriptKeptNote = ".vmc-script.json"

// vmcScriptLeftMost is how many files left out are noted.
const vmcScriptLeftMost = 200

// vmcScriptFiles is vmcScriptSources with what it left out that a script might look for (hidden files and
// folders, files too big or past the limit in all, links out of the project), at most vmcScriptLeftMost.
func vmcScriptFiles(project string, rig VMCRig) ([]string, []vmcLeftOut, error) {
	if real, err := filepath.EvalSymlinks(project); err == nil {
		project = real // as the ledger's folder is: a /var path is /private/var on a Mac
	}
	full, err := vmcSafeRel(project, rig.Subject)
	if err != nil {
		return nil, nil, err
	}
	st, err := os.Stat(full)
	if err != nil {
		return nil, nil, err
	}
	if st.Size() > vmcScriptFileMax {
		return nil, nil, fmt.Errorf("%s is over %d MB: too big for a script", rig.Subject, vmcScriptFileMax>>20)
	}
	rels, total := []string{rig.Subject}, st.Size()
	var left []vmcLeftOut
	leave := func(rel, why string) {
		if len(left) < vmcScriptLeftMost {
			left = append(left, vmcLeftOut{Path: rel, Why: why})
		}
	}
	dir := path.Dir(rig.Subject)
	root := project
	if dir != "." {
		root = filepath.Join(project, filepath.FromSlash(dir))
	}
	ledger := rig.Dir
	if real, err := filepath.EvalSymlinks(ledger); err == nil {
		ledger = real
	}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		name := d.Name()
		r, rerr := filepath.Rel(project, p)
		if rerr != nil {
			return nil
		}
		rel := filepath.ToSlash(r)
		if d.IsDir() {
			switch {
			case name == "__pycache__" || ledger != "" && vmcInside(ledger, p) || fileExists(filepath.Join(p, "vmc.json")) && fileExists(filepath.Join(p, "rounds")):
				return filepath.SkipDir
			case strings.HasPrefix(name, "."):
				if name != ".git" {
					leave(rel+"/", "its name is hidden")
				}
				return filepath.SkipDir
			}
			return nil
		}
		if rel == rig.Subject || dir == "." && rel == "state.blend" || vmcBackupRe(name) || strings.HasSuffix(name, ".pyc") || name == ".DS_Store" {
			return nil
		}
		if strings.HasPrefix(name, ".") {
			leave(rel, "its name is hidden")
			return nil
		}
		real, err := vmcSafeRel(project, rel)
		if err != nil {
			leave(rel, "it's a link to outside the project")
			return nil
		}
		fi, err := os.Stat(real)
		switch {
		case err != nil || !fi.Mode().IsRegular():
		case fi.Size() > vmcScriptFileMax:
			leave(rel, fmt.Sprintf("it's over %d MB", vmcScriptFileMax>>20))
		case total+fi.Size() > vmcScriptFilesMax:
			leave(rel, fmt.Sprintf("the script's folder is kept up to %d MB in all", vmcScriptFilesMax>>20))
		default:
			rels, total = append(rels, rel), total+fi.Size()
		}
		return nil
	})
	return rels, left, err
}

// vmcScriptMissing says why a script that stopped on a file it couldn't open didn't find it: the file was
// left out of what's kept with it (left), or it's outside the script's folder, which is all the sandbox the
// script runs in has. Empty when the error isn't about such a file.
func vmcScriptMissing(e pyError, left []vmcLeftOut, subject string) string {
	msg := e.Msg
	dir := path.Dir(subject)
	for _, l := range left {
		rel := l.Path
		if dir != "." {
			var ok bool
			if rel, ok = strings.CutPrefix(rel, dir+"/"); !ok {
				continue
			}
		}
		folder := strings.HasSuffix(rel, "/")
		if strings.Contains(msg, "'"+rel) && (folder || strings.Contains(msg, "'"+rel+"'")) || strings.Contains(msg, " "+rel+" ") {
			what := rel + " wasn't"
			if folder {
				what = "Nothing in " + rel + " was"
			}
			return fmt.Sprintf("%s kept with the script (%s), so it isn't there when Chimera runs it.", what, l.Why)
		}
	}
	fileish := strings.Contains(msg, "No such file") || strings.Contains(msg, "failed to open") || strings.Contains(msg, "Cannot read") ||
		strings.Contains(msg, "not permitted") || strings.Contains(msg, "Permission denied") || e.Type == "FileNotFoundError" || e.Type == "PermissionError"
	if !fileish {
		return ""
	}
	if m := vmcAbsPathRe.FindStringSubmatch(msg); m != nil {
		return fmt.Sprintf("Chimera runs the script with only the files of its folder (in a sandbox, none outside it), so it can't open %s: put a copy in the script's folder.", m[1])
	}
	return ""
}

// vmcAbsPathRe is a full path in an error's words (a run's own folder is taken out of them already).
var vmcAbsPathRe = regexp.MustCompile(`(?:^|[\s'"(])(/[^\s'":]+)`)

// vmcBackupRe says whether a file is one of Blender's backups (name.blend1, name.blend2…).
func vmcBackupRe(name string) bool {
	i := strings.LastIndex(name, ".blend")
	if i < 0 || i+6 == len(name) {
		return false
	}
	_, err := strconv.Atoi(name[i+6:])
	return err == nil
}

// vmcModelFiles are the files kept with a 3D model: the model and what it loads from beside it (an OBJ's
// materials and their pictures, a glTF's buffers and pictures, an FBX's pictures in its folder), as a
// turntable finds them.
func vmcModelFiles(project, subject string) []string {
	var also []string
	if strings.EqualFold(path.Ext(subject), ".fbx") {
		dir := path.Dir(subject)
		ents, _ := os.ReadDir(filepath.Join(project, filepath.FromSlash(dir)))
		for _, e := range ents {
			if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				also = append(also, path.Join(dir, e.Name()))
			}
		}
	}
	return append([]string{subject}, turnNeeds(project, subject, also)...)
}

// vmcOtherBlends says whether the project holds a .blend file besides the subject (and its backups): one it
// may link from. It looks through at most 20,000 entries, leaving out hidden folders and visual memories;
// past that it says yes.
func vmcOtherBlends(project string, rig VMCRig) bool {
	root, err := filepath.EvalSymlinks(project)
	if err != nil {
		return true
	}
	subject := filepath.Join(root, filepath.FromSlash(rig.Subject))
	seen, found := 0, false
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if seen++; seen > 20000 {
			found = true
			return filepath.SkipAll
		}
		if d.IsDir() {
			if p != root && (strings.HasPrefix(d.Name(), ".") || vmcPageIsLedger(p) || rig.Dir != "" && vmcInside(rig.Dir, p)) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(d.Name()), ".blend") && p != subject {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// vmcBlendRefs are the files a .blend uses that are inside the project, as paths relative to it: the .blend
// files it links from, and with look the pictures, fonts and sounds it uses too. Found by Blender itself
// (bpy.utils.blend_paths, bpy.data.libraries) on a copy laid out as in the project, so its relative paths
// ("//textures/a.png") land in that layout.
func vmcBlendRefs(ctx context.Context, project string, rig VMCRig, look bool) ([]string, error) {
	blender, _, err := vmcBlenderFor(rig)
	if err != nil {
		return nil, err
	}
	src, err := vmcSafeRel(project, rig.Subject)
	if err != nil {
		return nil, err
	}
	run, done, err := vmcRunFolder()
	if err != nil {
		return nil, err
	}
	defer done()
	top := filepath.Join(run, "state")
	blend := filepath.Join(top, filepath.FromSlash(rig.Subject))
	if err := vmcRunCopy(src, blend); err != nil {
		return nil, err
	}
	var res struct {
		Paths     []string `json:"paths"`
		Libraries []string `json:"libraries"`
	}
	if _, err := vmcBlenderJob(ctx, blender, run, blend, map[string]any{"mode": "refs"}, vmcBlenderLimits.refs, &res); err != nil {
		return nil, fmt.Errorf("couldn't find the files %s uses: %w", path.Base(rig.Subject), err)
	}
	var out []string
	var total int64
	for _, p := range res.Paths {
		if !look && !slices.Contains(res.Libraries, p) {
			continue // a picture, a font, a sound: only the look pass shows them
		}
		r, err := filepath.Rel(top, filepath.Clean(p))
		if err != nil || r == "." || strings.HasPrefix(r, "..") {
			continue // outside the project: it can't be kept with it
		}
		rel := filepath.ToSlash(r)
		if rel == rig.Subject || slices.Contains(out, rel) {
			continue
		}
		full, err := vmcSafeRel(project, rel)
		if err != nil {
			continue
		}
		fi, err := os.Stat(full)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > vmcRefFileMax || total+fi.Size() > vmcRefsMax {
			continue
		}
		out, total = append(out, rel), total+fi.Size()
	}
	sort.Strings(out)
	return out, nil
}

// vmcFilesUnder are the files under root (paths relative to it, with slashes, in order), all but state.blend at
// its top (a built scene, not a source) and the note of what was left out of a script's folder.
func vmcFilesUnder(root string) ([]string, error) {
	var rels []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		r, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if rel := filepath.ToSlash(r); rel != "state.blend" && rel != vmcScriptKeptNote {
			rels = append(rels, rel)
		}
		return nil
	})
	return rels, err
}

// ---------- the views ----------

// vmcBlenderInfo is what setup found in the subject: the box of what renders (Blender units, world; nil
// when nothing does), its cameras, the scene's active camera, and its frame (width and height, the pixel
// aspect applied).
type vmcBlenderInfo struct {
	Box        *[2][3]float64     `json:"box"`
	LeftOut    []string           `json:"left_out"` // parts the box leaves out: far bigger than the rest (a floor)
	Cameras    []vmcBlenderCamera `json:"cameras"`
	Active     string             `json:"active"`
	Resolution [2]float64         `json:"resolution"`
	Units      float64            `json:"units"`
	Parts      int                `json:"parts"`
	// GridParts are every part's name, whether it renders and its box in metres, as a round's facts have them:
	// what the cube grid's frame is made from.
	GridParts []VMCPart `json:"grid_parts"`
}

// vmcBlenderCamera is a camera in the file as Blender has it (its matrix camera to world, row-major,
// without scale; its sensor and shift by its own sensor fit).
type vmcBlenderCamera struct {
	Name         string    `json:"name"`
	Matrix       []float64 `json:"matrix"`
	Type         string    `json:"type"`
	Lens         float64   `json:"lens"`
	SensorWidth  float64   `json:"sensor_width"`
	SensorHeight float64   `json:"sensor_height"`
	SensorFit    string    `json:"sensor_fit"`
	OrthoScale   float64   `json:"ortho_scale"`
	ClipStart    float64   `json:"clip_start"`
	ClipEnd      float64   `json:"clip_end"`
	ShiftX       float64   `json:"shift_x"`
	ShiftY       float64   `json:"shift_y"`
	Factory      bool      `json:"factory"` // the camera of Blender's start-up scene, untouched
}

const (
	vmcLens           = 50.0 // the three-quarter view's lens (mm), on a 36 mm sensor along its longer side
	vmcSensor         = 36.0
	vmcThreeQuarterAz = 35.0 // degrees round from the front (-Y) toward the left (-X)
	vmcThreeQuarterEl = 20.0 // degrees above
	vmcMargin         = 0.8  // the box fills at most this much of a framed view, a margin of 10% each side
)

// vmcBlenderViews makes the rig's views from what setup found. With none given: three-quarter (looking at
// the box's middle from the front left and a little above, the front being Blender's, -Y looking toward
// +Y), blender-front (orthographic, looking along +Y), blender-right (along -X) and blender-top (down -Z),
// each framed on the box with a 10% margin, then a view of each camera in the file (the active one first,
// at most vmcCamerasMax; a script's untouched start-up camera isn't the work's), its place, lens and
// shift frozen. The views given are kept, and get what they lack. The main view is the active camera's,
// else three-quarter. Sizes: the longer side rig.Size, the shorter from the camera's frame (a camera's: the
// scene's frame; the others': the box's shape, on a 32 px grid).
func vmcBlenderViews(info vmcBlenderInfo, rig *VMCRig, kind string) error {
	size := vmcSide(*rig)
	box := [2][3]float64{{-1, -1, 0}, {1, 1, 2}} // nothing renders yet: a 2 m space at the origin
	if info.Box != nil && vmcFiniteBox(*info.Box) {
		box = *info.Box
		if vmcLen(vmcSub(box[1], box[0])) < 1e-3 { // a point (an empty mesh): a 2 m space round it
			m := vmcBoxMid(box)
			box = [2][3]float64{{m[0] - 1, m[1] - 1, m[2] - 1}, {m[0] + 1, m[1] + 1, m[2] + 1}}
		}
	}
	cams := slices.Clone(info.Cameras)
	sort.SliceStable(cams, func(i, j int) bool {
		if (cams[i].Name == info.Active) != (cams[j].Name == info.Active) {
			return cams[i].Name == info.Active
		}
		return cams[i].Name < cams[j].Name
	})
	activeView := ""
	if len(rig.Views) == 0 {
		views := []VMCView{
			vmcFrameThreeQuarter("three-quarter", box, size, 0, 0),
			vmcFrameOrtho("blender-front", box, size, 0, 0),
			vmcFrameOrtho("blender-right", box, size, 0, 0),
			vmcFrameOrtho("blender-top", box, size, 0, 0),
		}
		taken := map[string]bool{}
		for _, v := range views {
			taken[strings.ToLower(v.Name)] = true
		}
		n := 0
		for _, c := range cams {
			if c.Type == "PANO" || c.Factory && kind == "script" || n == vmcCamerasMax {
				continue
			}
			v, err := vmcFreezeCamera(c, info.Resolution, size, 0, 0)
			if err != nil {
				continue
			}
			v.Name = vmcFreeViewName(vmcPlainName(c.Name), taken)
			if c.Name == info.Active {
				activeView = v.Name
			}
			views = append(views, v)
			n++
		}
		rig.Views = views
	} else {
		for i, v := range rig.Views {
			if len(v.Matrix) == 16 && v.Width > 0 && v.Height > 0 {
				continue // frozen already
			}
			var err error
			switch v.Kind {
			case "persp":
				rig.Views[i] = vmcFrameThreeQuarter(v.Name, box, size, v.Width, v.Height)
			case "ortho":
				switch v.Name {
				case "blender-front", "blender-right", "blender-top":
					rig.Views[i] = vmcFrameOrtho(v.Name, box, size, v.Width, v.Height)
				default:
					return fmt.Errorf("there's no orthographic view called %s (blender-front, blender-right and blender-top are)", v.Name)
				}
			case "camera":
				c, ok := vmcFindCamera(info.Cameras, vmcOr(v.From, v.Name))
				if !ok {
					return fmt.Errorf("there's no camera called %s in %s (%s)", vmcOr(v.From, v.Name), path.Base(rig.Subject), vmcCameraNames(info.Cameras))
				}
				var fv VMCView
				if fv, err = vmcFreezeCamera(c, info.Resolution, size, v.Width, v.Height); err != nil {
					return err
				}
				fv.Name = v.Name
				rig.Views[i] = fv
				if c.Name == info.Active {
					activeView = v.Name
				}
			default:
				return fmt.Errorf("a Blender subject's views are three-quarter, blender-front, blender-right, blender-top or a camera in the file, not %s (a %s view)", v.Name, v.Kind)
			}
		}
	}
	if rig.Main == "" {
		switch {
		case activeView != "":
			rig.Main = activeView
		case slices.ContainsFunc(rig.Views, func(v VMCView) bool { return v.Name == "three-quarter" }):
			rig.Main = "three-quarter"
		}
	}
	return nil
}

func vmcFiniteBox(b [2][3]float64) bool {
	for i := range 2 {
		for j := range 3 {
			if math.IsNaN(b[i][j]) || math.IsInf(b[i][j], 0) || math.Abs(b[i][j]) > 1e9 || b[1][j] < b[0][j] {
				return false
			}
		}
	}
	return true
}

// vmcFreeViewName is name, or with "-2", "-3"… when a view has it already (names compared ignoring case:
// they're files).
func vmcFreeViewName(name string, taken map[string]bool) string {
	out := name
	for i := 2; taken[strings.ToLower(out)]; i++ {
		suffix := "-" + strconv.Itoa(i)
		out = strings.TrimRight(name[:min(len(name), 80-len(suffix))], ".-_") + suffix
	}
	taken[strings.ToLower(out)] = true
	return out
}

func vmcFindCamera(cams []vmcBlenderCamera, name string) (vmcBlenderCamera, bool) {
	for _, c := range cams {
		if c.Name == name {
			return c, true
		}
	}
	var found []vmcBlenderCamera
	for _, c := range cams {
		if strings.EqualFold(c.Name, name) || strings.EqualFold(vmcPlainName(c.Name), name) {
			found = append(found, c)
		}
	}
	if len(found) == 1 {
		return found[0], true
	}
	return vmcBlenderCamera{}, false
}

func vmcCameraNames(cams []vmcBlenderCamera) string {
	if len(cams) == 0 {
		return "it has none"
	}
	var names []string
	for _, c := range cams {
		names = append(names, c.Name)
	}
	return "it has " + strings.Join(names, ", ")
}

// vmcFreezeCamera is a view of a camera in the file: its place, lens (or orthographic scale), clipping and
// shift copied, so moving the file's camera later changes nothing. Blender measures the sensor, an
// orthographic scale and a shift along the side of the frame its sensor fit says; the view measures all
// three along its longer side (fit AUTO), so they're converted.
func vmcFreezeCamera(c vmcBlenderCamera, res [2]float64, size, w, h int) (VMCView, error) {
	if c.Type == "PANO" {
		return VMCView{}, fmt.Errorf("camera %s is panoramic, which a view can't be", c.Name)
	}
	if len(c.Matrix) != 16 {
		return VMCView{}, fmt.Errorf("camera %s has no place", c.Name)
	}
	if w <= 0 || h <= 0 {
		rw, rh := res[0], res[1]
		if !(rw > 0 && rh > 0) {
			rw, rh = 1920, 1080
		}
		if rw >= rh {
			w, h = size, max(16, int(math.Round(float64(size)*rh/rw)))
		} else {
			w, h = max(16, int(math.Round(float64(size)*rw/rh))), size
		}
	}
	sensor := c.SensorWidth
	if c.SensorFit == "VERTICAL" {
		sensor = c.SensorHeight
	}
	horizontal := c.SensorFit == "HORIZONTAL" || c.SensorFit != "VERTICAL" && w >= h
	along := h
	if horizontal {
		along = w
	}
	k := float64(max(w, h)) / float64(along)
	v := VMCView{Kind: "camera", From: c.Name, Matrix: slices.Clone(c.Matrix), Clip: []float64{c.ClipStart, c.ClipEnd}, Width: w, Height: h}
	if c.Type == "ORTHO" {
		v.Ortho = c.OrthoScale * k
	} else {
		v.Lens, v.Sensor = c.Lens, sensor*k
	}
	return vmcWithShift(v, [2]float64{c.ShiftX / k, c.ShiftY / k}), nil
}

// vmcFrameThreeQuarter is a perspective view of the box from the front left, a little above, looking at its
// middle, as close as it can be with the box's corners inside the margin.
func vmcFrameThreeQuarter(name string, box [2][3]float64, size, w, h int) VMCView {
	az, el := vmcThreeQuarterAz*math.Pi/180, vmcThreeQuarterEl*math.Pi/180
	back := [3]float64{-math.Sin(az) * math.Cos(el), -math.Cos(az) * math.Cos(el), math.Sin(el)} // from the box toward the camera
	fwd := vmcScale(back, -1)
	right := vmcNorm(vmcCross(fwd, [3]float64{0, 0, 1}))
	up := vmcCross(right, fwd)
	mid, corners := vmcBoxMid(box), vmcBoxCorners(box)
	if w <= 0 || h <= 0 {
		// The box's shape as the camera sees it, from far off.
		lo, hi := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
		for _, p := range corners {
			q := vmcSub(p, mid)
			x, y := vmcDot(q, right), vmcDot(q, up)
			lo, hi = [2]float64{min(lo[0], x), min(lo[1], y)}, [2]float64{max(hi[0], x), max(hi[1], y)}
		}
		w, h = vmcFrameSize(size, (hi[0]-lo[0])/(hi[1]-lo[1]), 0.75, 1.8)
	}
	hw, hh := vmcSensor/2/vmcLens, vmcSensor/2/vmcLens // the frame's half width and height, as tangents
	if w >= h {
		hh = hw * float64(h) / float64(w)
	} else {
		hw = hh * float64(w) / float64(h)
	}
	fits := func(d float64) bool {
		cam := vmcAdd(mid, vmcScale(back, d))
		for _, p := range corners {
			q := vmcSub(p, cam)
			z := vmcDot(q, fwd)
			if z <= 0 || math.Abs(vmcDot(q, right))/z > hw*vmcMargin || math.Abs(vmcDot(q, up))/z > hh*vmcMargin {
				return false
			}
		}
		return true
	}
	radius := max(vmcLen(vmcSub(box[1], box[0]))/2, 1e-3)
	lo, hi := 0.0, radius
	for i := 0; i < 60 && !fits(hi); i++ {
		hi *= 2
	}
	for range 60 {
		if m := (lo + hi) / 2; fits(m) {
			hi = m
		} else {
			lo = m
		}
	}
	cam := vmcAdd(mid, vmcScale(back, hi))
	return VMCView{Name: name, Kind: "persp", Matrix: vmcCameraMatrix(cam, right, up, back), Lens: vmcLens, Sensor: vmcSensor,
		Clip: []float64{max(1e-4, (hi-radius)/10, radius*1e-4), max((hi+radius)*100, 1000)}, Width: w, Height: h}
}

// vmcFrameOrtho is an orthographic view along one of Blender's axes, framing the box with the margin.
func vmcFrameOrtho(name string, box [2][3]float64, size, w, h int) VMCView {
	var right, up, fwd [3]float64
	switch name {
	case "blender-right": // from +X looking toward -X, +Y to the right
		right, up, fwd = [3]float64{0, 1, 0}, [3]float64{0, 0, 1}, [3]float64{-1, 0, 0}
	case "blender-top": // from above looking down, +Y up the picture
		right, up, fwd = [3]float64{1, 0, 0}, [3]float64{0, 1, 0}, [3]float64{0, 0, -1}
	default: // blender-front: from -Y looking toward +Y, +X to the right
		right, up, fwd = [3]float64{1, 0, 0}, [3]float64{0, 0, 1}, [3]float64{0, 1, 0}
	}
	ext := vmcSub(box[1], box[0])
	er, eu, ef := math.Abs(vmcDot(ext, right)), math.Abs(vmcDot(ext, up)), math.Abs(vmcDot(ext, fwd))
	if w <= 0 || h <= 0 {
		aspect := 1.0
		switch {
		case eu > 0:
			aspect = er / eu
		case er > 0:
			aspect = 100
		}
		w, h = vmcFrameSize(size, aspect, 0.4, 2.5)
	}
	fr, fu := max(er, 1e-3)/vmcMargin, max(eu, 1e-3)/vmcMargin
	a := float64(w) / float64(h)
	scale := max(fu, fr/a) // the longer side's span (fit AUTO)
	if w >= h {
		scale = max(fr, fu*a)
	}
	radius := max(vmcLen(ext)/2, 1e-3)
	dist := ef/2 + 2*radius + 1 // the camera stands well outside the box
	mid := vmcBoxMid(box)
	cam := vmcSub(mid, vmcScale(fwd, dist))
	return VMCView{Name: name, Kind: "ortho", Matrix: vmcCameraMatrix(cam, right, up, vmcScale(fwd, -1)), Ortho: scale,
		Clip: []float64{1e-3, max((dist+radius)*100, 1000)}, Width: w, Height: h}
}

// vmcFrameSize is a framed view's size: its longer side size, the shorter from aspect (width over height,
// kept within lo and hi) on a 32 px grid, so a model's 32 px picture tokens fall on whole pixels.
func vmcFrameSize(size int, aspect, lo, hi float64) (int, int) {
	if math.IsNaN(aspect) || aspect <= 0 {
		aspect = 1
	}
	aspect = min(max(aspect, lo), hi)
	short := func(x float64) int { return min(size, max(64, int(math.Round(x/32))*32)) }
	if aspect >= 1 {
		return size, short(float64(size) / aspect)
	}
	return short(float64(size) * aspect), size
}

// vmcCameraMatrix is a camera's matrix (camera to world, row-major) from where it is and its axes: right,
// up, and back (Blender's cameras look down their -Z).
func vmcCameraMatrix(at, right, up, back [3]float64) []float64 {
	return []float64{
		right[0], up[0], back[0], at[0],
		right[1], up[1], back[1], at[1],
		right[2], up[2], back[2], at[2],
		0, 0, 0, 1,
	}
}

func vmcBoxMid(b [2][3]float64) [3]float64 {
	return [3]float64{(b[0][0] + b[1][0]) / 2, (b[0][1] + b[1][1]) / 2, (b[0][2] + b[1][2]) / 2}
}

func vmcBoxCorners(b [2][3]float64) [][3]float64 {
	var out [][3]float64
	for _, x := range []float64{b[0][0], b[1][0]} {
		for _, y := range []float64{b[0][1], b[1][1]} {
			for _, z := range []float64{b[0][2], b[1][2]} {
				out = append(out, [3]float64{x, y, z})
			}
		}
	}
	return out
}

func vmcAdd(a, b [3]float64) [3]float64 { return [3]float64{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func vmcSub(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func vmcScale(a [3]float64, k float64) [3]float64 {
	return [3]float64{a[0] * k, a[1] * k, a[2] * k}
}
func vmcDot(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func vmcCross(a, b [3]float64) [3]float64 {
	return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func vmcLen(a [3]float64) float64 { return math.Sqrt(vmcDot(a, a)) }
func vmcNorm(a [3]float64) [3]float64 {
	if l := vmcLen(a); l > 0 {
		return vmcScale(a, 1/l)
	}
	return a
}

// ---------- a camera's shift ----------

// vmcViewShift is a camera view's lens shift (x, y, as Blender has them, measured along the frame's longer
// side): a camera matched to a photo has one when the photo's middle isn't the lens's. Kept in vmc.json as
// VMCView.Shift.
func vmcViewShift(v VMCView) [2]float64 {
	if len(v.Shift) != 2 {
		return [2]float64{}
	}
	return [2]float64{v.Shift[0], v.Shift[1]}
}

// vmcWithShift is v with a lens shift (see vmcViewShift): none leaves the view without one.
func vmcWithShift(v VMCView, shift [2]float64) VMCView {
	if shift == ([2]float64{}) {
		v.Shift = nil
		return v
	}
	v.Shift = []float64{shift[0], shift[1]}
	return v
}
