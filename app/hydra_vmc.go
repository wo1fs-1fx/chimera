package main

// A long task's rounds kept in a visual memory (docs/vmc-plan.md, section 7, "Hydra's loop", and section 8,
// the ratchet). Only for a long task started in looping mode from a chat whose visual memory is on
// (Session.VMC.On); any other long task does exactly what it did before, request for request.
//
// In looping mode each round's Blender script runs and its scene is measured (hydra_check.go), but between
// rounds Hydra kept only words, so a later round could quietly undo what an earlier one fixed. Here each
// round whose script ran to its end becomes a round of a visual memory (vmc.go): pictured the same way every
// round, compared with the round before, and settled by the rule in section 3, with what the round was asked
// as the request (the task for the first, the critique it worked from after). The next round's planner,
// workers and combine get its record (what's settled, what changed, what broke) as data, after the critique's
// own text, marked as Chimera's: no prompt changes, since Hydra 1.0 was trained on them. The reviewer doesn't:
// told the settled parts, its critique names them ("keep the Bucket as it is"), and the settle rule reads a
// part a request names as asked about again, which unsettles it. Rounds are chosen as before, by how far they
// got; between two that got as far, the one that broke nothing settled wins, then the one with the higher
// score; and with the chat's "keep only rounds that don't go backwards" on, a round that broke what was
// settled isn't kept at all (the person gets the round before, and the card and the note say why).
//
// The scene: the check's own run can't give it. Its folder goes when it ends (runSandboxed), it saves a
// scene only when there's a camera and the engine isn't Workbench (for the look at it), and it isn't seeded,
// so a script with random parts would show changes nobody made every round. So the visual memory runs the
// round's script once more (hydraVMCScene), in the same sandbox, with random seeded, stopping at its render
// as the check does, and keeps the scene as a .blend: seconds for most scripts, two minutes at most.
//
// Where: one visual memory per task, in the chat's folder under .vmc-tasks/<task>/ (hidden, so a model's
// tools can't read or change it, and apart from the chat's own .vmc, which vmc_chat.go keeps):
// scene.blend, the newest round's scene, and the ledger in .vmc beside it. A chat with no folder keeps it in
// Chimera's data folder (vmc-tasks/<task>). Never through the hub: it all runs on the computer that ran the
// check, and a round that couldn't be pictured changes nothing but the card's line.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	hydraVMCFolder     = ".vmc-tasks"              // in the chat's folder: a task's visual memory each
	hydraVMCSceneFile  = "chimera-vmc-scene.blend" // what the visual memory's run saves, in its run folder
	hydraVMCSeed       = 0                         // random's seed in that run (and the rig's)
	hydraVMCBuildTime  = 2 * time.Minute           // the run of the script, as the check's
	hydraVMCSceneMax   = 1 << 30                   // a scene bigger than this isn't kept
	hydraVMCWordsMax   = 6000                      // the record's words a round's critique takes, at most
	hydraVMCAskedMax   = 20000                     // a request's words kept (as vmcCleanAsked keeps them)
	hydraVMCPartsShown = 4                         // parts named in a line before "and N more"
	hydraVMCHead       = "Chimera's measured record of the scene, round by round (facts from its renders, not a model's opinion):\n"
)

// hydraVMCSubject is the file a round's scene is kept as in the task's folder, and its kind. Tests keep a
// picture instead, where Blender's renderer isn't the point.
var hydraVMCSubject = struct{ Name, Kind string }{"scene.blend", "blend"}

// hydraVMCTime is how long a round's picture can take in all: the scene's run, then the snap (tests make it
// shorter).
var hydraVMCTime = 10 * time.Minute

// hydraVMCBriefHook, when set (tests only), is told the record's words each time a round makes them.
var hydraVMCBriefHook func(round int, words string)

// TaskVMC is a long task's round as its visual memory pictured it, for the task's card (TaskRecord.VMC: one
// for each round with a Blender script, in order).
type TaskVMC struct {
	Round    int      `json:"round"`              // the task's round
	Ledger   int      `json:"ledger"`             // that round in the visual memory (-1: not pictured)
	Line     string   `json:"line"`               // the card's line: "Round 3 · 2 settled · 1 broken"
	Settled  int      `json:"settled,omitempty"`  // settlements after it, holding or broken
	Broken   []string `json:"broken,omitempty"`   // the settled parts it changed
	Changes  int      `json:"changes,omitempty"`  // the changes measured since the round it was compared with
	Refused  bool     `json:"refused,omitempty"`  // not kept: it broke what was settled, and the chat keeps only rounds that don't go backwards
	Snapping bool     `json:"snapping,omitempty"` // being pictured now
	Error    string   `json:"error,omitempty"`    // what went wrong, when something did
}

// hydraVMCRound is what a round's picture says, for choosing between rounds (roundResult.vmc).
type hydraVMCRound struct {
	Ledger  int      // the round in the visual memory
	Broken  []string // the settled parts it changed
	Score   float64  // the mean over the views with a target
	Scored  bool
	Refused bool // the chat's ratchet: it broke what was settled, so it isn't kept
}

func (r *hydraVMCRound) broke() bool { return r != nil && len(r.Broken) > 0 }

func (r *hydraVMCRound) score() (float64, bool) {
	if r == nil || !r.Scored {
		return 0, false
	}
	return r.Score, true
}

// hydraVMC is a long task's visual memory. Only the task's own goroutine uses it, the card through run.mu.
type hydraVMC struct {
	app     *App
	session string // the chat it was started from
	project string // the task's folder: scene.blend, and the visual memory in .vmc beside it

	mu      sync.Mutex
	words   string           // the record's words after the newest round, for the next round's critique
	last    int              // the visual memory's newest round (-1: none yet)
	refused map[int][]string // the task's rounds the ratchet didn't keep, and the settled parts each changed
}

// newHydraVMC is a task's visual memory, or nil (as for every task before it) unless it's started in looping
// mode from a chat whose visual memory is on: only a looping task's scripts are run, so only they have
// scenes.
func newHydraVMC(a *App, sess *Session, id string, req taskReq) *hydraVMC {
	if a == nil || sess == nil || sess.VMC == nil || !sess.VMC.On || !req.Loop {
		return nil
	}
	base := filepath.Join(a.dataDir, "vmc-tasks")
	if st, err := os.Stat(sess.Folder); sess.Folder != "" && err == nil && st.IsDir() {
		base = filepath.Join(sess.Folder, hydraVMCFolder)
	}
	return &hydraVMC{app: a, session: sess.ID, project: filepath.Join(base, id), last: -1, refused: map[int][]string{}}
}

// switches are the chat's visual memory switch and its ratchet as they are now: either can be changed while
// the task runs.
func (v *hydraVMC) switches() (on, ratchet bool) {
	s, err := v.app.sessions.Get(v.session)
	if err != nil || s.VMC == nil {
		return false, false
	}
	return s.VMC.On, s.VMC.Ratchet
}

// ---------- each round ----------

// snap pictures a round's result into the task's visual memory: its scene built, then the round snapped (or
// the visual memory started, for the first), the card's line and the words for the next round. base is the
// round it was built from (onePass's), which says what it was asked. nil when there's nothing to say: the
// visual memory is off, the result has no Blender script, or this round couldn't be pictured (the card says
// why). Nothing here changes the round's own result or check.
func (v *hydraVMC) snap(ctx context.Context, t *TaskManager, run *taskRun, req taskReq, round int, base roundResult, pass passResult, chk resultCheck) (out *hydraVMCRound) {
	if v == nil || ctx.Err() != nil || pass.Unchanged {
		return nil // an unchanged round is the round it came from, and isn't kept anyway
	}
	kind, script, _ := pickScript(run.allKinds(), pass.Text)
	if kind != "run_blender" {
		return nil // nothing to picture: and nothing to say on a task that isn't a Blender scene
	}
	on, ratchet := v.switches()
	if !on {
		v.setWords(round, "")
		return nil
	}
	card := TaskVMC{Round: round, Ledger: -1}
	if why := hydraVMCUnpictured(chk); why != "" {
		card.Line = fmt.Sprintf("Round %d · not pictured: %s", round, why)
		t.vmcCard(run, card)
		return nil
	}
	card.Snapping, card.Line = true, fmt.Sprintf("Round %d · picturing the scene…", round)
	t.vmcCard(run, card)
	card.Snapping = false
	defer func() {
		// Every part of a visual memory runs under this: a panic in any of them mustn't end the task.
		if p := recover(); p != nil {
			log.Printf("hydra: round %d: the visual memory failed: %v", round, p)
			card.Error = fmt.Sprint(p)
			card.Line = fmt.Sprintf("Round %d · not pictured: the visual memory failed", round)
			t.vmcCard(run, card)
			out = nil
		}
	}()
	task := ctx // stopped by the person, as against out of time
	ctx, cancel := context.WithTimeout(ctx, hydraVMCTime)
	defer cancel()
	fail := func(what string, err error) *hydraVMCRound {
		switch {
		case task.Err() != nil:
			card.Line = fmt.Sprintf("Round %d · not pictured: stopped", round)
		case ctx.Err() != nil:
			card.Line = fmt.Sprintf("Round %d · not pictured: it took longer than %s", round, hydraVMCDuration(hydraVMCTime))
		default:
			log.Printf("hydra: round %d: %s: %v", round, what, err)
			card.Line = fmt.Sprintf("Round %d · not pictured: %s", round, what)
			card.Error = sentence(upperFirst(err.Error()))
		}
		t.vmcCard(run, card)
		return nil
	}
	if err := os.MkdirAll(v.project, 0o755); err != nil {
		return fail("its folder couldn't be made", err)
	}
	if err := t.app.hydraVMCScene(ctx, script, filepath.Join(v.project, hydraVMCSubject.Name)); err != nil {
		return fail("Blender couldn't build the scene again to picture it", err)
	}
	var l *VMCLedger
	var r VMCRound
	var err error
	if vmcHasLedger(v.project, "") {
		if l, err = OpenVMC(v.project, ""); err != nil {
			return fail("its visual memory couldn't be opened", err)
		}
		words, by := hydraVMCAsked(req, base)
		if r, err = l.Snap(ctx, VMCSnapOpts{Asked: VMCAsked{Words: words, By: by}, Ratchet: ratchet}); err != nil {
			return fail("the snap didn't finish", err)
		}
	} else {
		rig := VMCRig{Kind: hydraVMCSubject.Kind, Subject: hydraVMCSubject.Name, Seed: hydraVMCSeed,
			Blender: t.app.tools.Path("blender"), Budget: &VMCBudget{Formula: "words"}} // its readers don't see
		if l, err = InitVMC(ctx, v.project, "", rig); err != nil {
			return fail("its visual memory couldn't be started", err)
		}
		run.mu.Lock()
		run.rec.VMCDir = l.Dir
		run.mu.Unlock()
		if r, err = hydraVMCFirstAsked(ctx, l, req.Goal); err != nil {
			return fail("its visual memory couldn't be read", err)
		}
		r.Fresh = true
	}

	brief, err := l.RebuildBrief(ctx, nil)
	if err != nil {
		log.Printf("hydra: round %d: the visual memory's brief: %v", round, err)
		brief.Text = "" // no record is better than a stale one
	}
	v.setWords(round, truncate(strings.TrimSpace(brief.Text), hydraVMCWordsMax))
	v.mu.Lock()
	v.last = r.N
	v.mu.Unlock()

	out = &hydraVMCRound{Ledger: r.N}
	for _, b := range r.Broken {
		out.Broken = vmcAddName(out.Broken, b.Part)
	}
	if len(r.Score) > 0 {
		sum := 0.0
		for _, s := range r.Score {
			sum += s
		}
		out.Score, out.Scored = sum/float64(len(r.Score)), true
	}
	// The ratchet's rule (section 8), as the visual memory's own ratchet keeps it: a round that broke what was
	// settled, or that the visual memory didn't keep, isn't kept here either.
	out.Refused = ratchet && (out.broke() || r.Rejected)
	if out.Refused {
		v.mu.Lock()
		v.refused[round] = out.Broken
		v.mu.Unlock()
	}
	card.Ledger, card.Settled, card.Broken, card.Changes, card.Refused = r.N, len(l.Settled.Settled), out.Broken, len(r.Changes), out.Refused
	card.Line = hydraVMCLine(card, !r.Fresh)
	t.vmcCard(run, card)
	return out
}

// setWords keeps the record's words for the next round's critique.
func (v *hydraVMC) setWords(round int, words string) {
	v.mu.Lock()
	v.words = words
	v.mu.Unlock()
	if hydraVMCBriefHook != nil {
		hydraVMCBriefHook(round, words)
	}
}

// hydraVMCUnpictured says why a round's scene can't be pictured, in words for its card ("" when it can): its
// script has to have run to its end in the check.
func hydraVMCUnpictured(c resultCheck) string {
	switch c.Outcome {
	case "passed", "wrong_scene":
		return ""
	case "unsure":
		if !c.Partway {
			return "" // it ran to its end; something after it couldn't be judged
		}
		return "the script stopped before its end"
	case "failed":
		return "the script crashed before it finished the scene"
	case "skipped":
		if why, ok := strings.CutPrefix(c.Summary, "Didn't run the script: "); ok {
			return "the script didn't run here (" + strings.TrimSuffix(why, ".") + ")"
		}
		return "the script didn't run here"
	case "cut_off":
		return "the result was cut off"
	}
	return "the script wasn't checked"
}

// hydraVMCAsked is what a round was asked, as its visual memory keeps it, from the round it was built from:
// the task for the first; after that the critique the round worked from. A critique of the check's own is its
// fault alone: the scene's measurements after it name every object there, and a part a request names counts
// as asked about.
func hydraVMCAsked(req taskReq, base roundResult) (words, by string) {
	switch {
	case base.Round == 0:
		return req.Goal, "words"
	case base.Critique != "" && base.Critique == base.Check.Critique:
		c := base.Check
		switch {
		case c.Look:
			// What the look couldn't make out, not the things it could.
			s, _, _ := strings.Cut(c.Error, " It can make out ")
			return s, "model"
		case c.Outcome == "wrong_scene" && c.Error != "":
			return c.Error, "model"
		case c.Summary != "":
			return c.Summary, "model"
		}
	}
	return base.Critique, "model"
}

// hydraVMCFirstAsked records the task as what the visual memory's first round was asked (InitVMC's round 0
// has no request), and gives that round.
func hydraVMCFirstAsked(ctx context.Context, l *VMCLedger, goal string) (VMCRound, error) {
	unlock, err := l.Lock(ctx)
	if err != nil {
		return VMCRound{}, err
	}
	r, err := l.Round(0)
	if err == nil && r.Asked.Words == "" {
		words := strings.TrimSpace(goal)
		if rs := []rune(words); len(rs) > hydraVMCAskedMax {
			words = string(rs[:hydraVMCAskedMax]) + "…"
		}
		r.Asked = VMCAsked{Words: words, By: "words"}
		err = l.SaveRound(r)
	}
	unlock()
	return r, err
}

// hydraVMCLine is a round's line on the card. same: the snap found nothing new, so it gave the visual
// memory's last round back.
func hydraVMCLine(c TaskVMC, same bool) string {
	parts := []string{fmt.Sprintf("Round %d", c.Round)}
	switch {
	case c.Ledger == 0:
		parts = append(parts, "first picture")
	case same:
		parts = append(parts, "the same as the last picture")
	}
	if c.Settled > 0 {
		parts = append(parts, fmt.Sprintf("%d settled", c.Settled))
	} else if c.Ledger > 0 {
		parts = append(parts, "nothing settled yet")
	}
	if len(c.Broken) > 0 {
		parts = append(parts, fmt.Sprintf("%d broken", len(c.Broken)))
	}
	if c.Refused {
		parts = append(parts, "not kept")
	}
	return strings.Join(parts, " · ")
}

// hydraVMCDuration is a time limit in words: "10 minutes", "1 second".
func hydraVMCDuration(d time.Duration) string {
	n, unit := int(d.Seconds()), "second"
	if d >= time.Minute {
		n, unit = int(d.Minutes()), "minute"
	}
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s", n, unit)
}

// hydraVMCParts names parts for a sentence: "Bucket", "Bucket and Boom", "Bucket, Boom, Cab, Arm and 2 more".
func hydraVMCParts(parts []string) string {
	shown := parts
	more := 0
	if len(shown) > hydraVMCPartsShown {
		shown, more = parts[:hydraVMCPartsShown], len(parts)-hydraVMCPartsShown
	}
	switch {
	case more > 0:
		return strings.Join(shown, ", ") + " and " + strconv.Itoa(more) + " more"
	case len(shown) > 1:
		return strings.Join(shown[:len(shown)-1], ", ") + " and " + shown[len(shown)-1]
	case len(shown) == 1:
		return shown[0]
	}
	return "a part"
}

// interruptTaskVMC marks a round that was still being pictured when Chimera closed (interruptChecks).
func interruptTaskVMC(rec *TaskRecord) {
	for i := range rec.VMC {
		if c := &rec.VMC[i]; c.Snapping {
			c.Snapping = false
			c.Line = fmt.Sprintf("Round %d · not pictured: Chimera was closed", c.Round)
		}
	}
}

// vmcCard puts a round's line on the task's card (replacing that round's line, if it has one).
func (t *TaskManager) vmcCard(run *taskRun, c TaskVMC) {
	run.mu.Lock()
	i := slices.IndexFunc(run.rec.VMC, func(x TaskVMC) bool { return x.Round == c.Round })
	if i >= 0 {
		run.rec.VMC[i] = c
	} else {
		run.rec.VMC = append(run.rec.VMC, c)
	}
	run.mu.Unlock()
	run.push(true)
	t.save(run, false)
}

// ---------- what the next round is told ----------

// withBrief is base with the visual memory's record after its critique, for the next round's planner,
// workers and combine (onePass): data, in the place the critique already goes, marked as Chimera's own. Not
// for the first round, which improves nothing, nor one that starts again from an empty result. When the
// result this round improves isn't the record's newest round (that one wasn't kept), it says so first.
func (v *hydraVMC) withBrief(base roundResult) roundResult {
	if v == nil || base.Round == 0 || strings.TrimSpace(base.Text) == "" {
		return base
	}
	v.mu.Lock()
	words, last := v.words, v.last
	v.mu.Unlock()
	if words == "" {
		return base
	}
	if on, _ := v.switches(); !on { // switched off since the last round: nothing more goes out
		v.setWords(base.Round, "")
		return base
	}
	where := ""
	switch {
	case base.vmc == nil:
		where = "The result this round improves wasn't pictured, so it isn't in this record.\n"
	case base.vmc.Ledger == last-1:
		where = fmt.Sprintf("This round improves the result pictured as round %d in this record. Round %d after it wasn't kept.\n", base.vmc.Ledger, last)
	case base.vmc.Ledger < last:
		where = fmt.Sprintf("This round improves the result pictured as round %d in this record. Rounds %d to %d after it weren't kept.\n", base.vmc.Ledger, base.vmc.Ledger+1, last)
	}
	record := hydraVMCHead + where + words
	if c := strings.TrimRight(base.Critique, "\n"); c != "" {
		record = c + "\n\n" + record
	}
	base.Critique = record
	return base
}

// keptOver says whether r is kept over best, the round the next one works from: whichever got further, a tie
// going to the later round, which saw the critique. With a visual memory a tie goes first to the round that
// broke nothing settled, then to the higher score; and with the chat's ratchet on, a round that broke what was
// settled isn't kept at all. Without one it's how far they got alone, as before.
func (r roundResult) keptOver(best roundResult) bool {
	if r.vmc != nil && r.vmc.Refused {
		return false
	}
	g, b := r.grade(), best.grade()
	if g != b {
		return g > b
	}
	if rb, bb := r.vmc.broke(), best.vmc.broke(); rb != bb {
		return !rb
	}
	if rs, ok := r.vmc.score(); ok {
		if bs, ok := best.vmc.score(); ok && rs != bs {
			return rs > bs
		}
	}
	return true
}

// done says in the task's note what its visual memory found about the result the person gets: rounds after it
// the ratchet didn't keep, and settled parts the result itself changed.
func (v *hydraVMC) done(run *taskRun, best roundResult) {
	if v == nil || best.Round == 0 {
		return
	}
	var notes []string
	v.mu.Lock()
	var refused []int
	for n := range v.refused {
		if n > best.Round {
			refused = append(refused, n)
		}
	}
	slices.Sort(refused)
	for _, n := range refused {
		notes = append(notes, fmt.Sprintf("Round %d wasn't kept: it changed %s, which its visual memory had settled.", n, hydraVMCParts(v.refused[n])))
	}
	v.mu.Unlock()
	if best.vmc.broke() {
		notes = append(notes, fmt.Sprintf("This result changes %s, which its visual memory had settled in an earlier round.", hydraVMCParts(best.vmc.Broken)))
	}
	if len(notes) == 0 {
		return
	}
	run.mu.Lock()
	run.rec.Note = strings.TrimSpace(run.rec.Note + " " + strings.Join(notes, " "))
	run.mu.Unlock()
}

// ---------- the scene ----------

// hydraVMCBefore runs before the round's script in the visual memory's own run: random seeded (a scene with
// random parts comes out the same each time, so only what the script changed shows as changed), and the scene
// saved when the script starts its render, which stops it there, as the check does. The save is a copy: the
// script's own file, if it has one, is left alone.
const hydraVMCBefore = `import bpy, os, random, sys
random.seed({seed})
try:
    import numpy
    numpy.random.seed({seed})
except Exception:
    pass
_chimera_vmc_dir = os.getcwd()
def _chimera_vmc_save():
    for i in bpy.data.images:
        if i.is_dirty and i.source == "GENERATED":
            try:
                i.pack()  # pixels set in code aren't saved otherwise
            except Exception:
                pass
    bpy.ops.wm.save_as_mainfile(filepath=os.path.join(_chimera_vmc_dir, "` + hydraVMCSceneFile + `"), copy=True, check_existing=False)
sys._chimera_vmc_save = _chimera_vmc_save
@bpy.app.handlers.persistent
def _chimera_vmc_at_render(*args):
    try:
        sys._chimera_vmc_save()
    except BaseException as e:
        print("chimera-vmc: the scene couldn't be saved:", e, file=sys.__stderr__, flush=True)
    sys.stdout.flush()
    sys.stderr.flush()
    os._exit(0)
bpy.app.handlers.render_init.append(_chimera_vmc_at_render)
`

// hydraVMCAfter saves the scene of a script that didn't render.
const hydraVMCAfter = `import sys
sys._chimera_vmc_save()
`

// hydraVMCScene runs a round's Blender script as the check does (sandboxed, under the watchdog, a fresh
// factory scene, two minutes at most), seeded, and copies the scene it built to out as a .blend.
func (a *App) hydraVMCScene(ctx context.Context, script, out string) error {
	blender := a.tools.Path("blender")
	if blender == "" {
		return errors.New("Blender isn't installed on this computer")
	}
	dir, err := os.MkdirTemp("", "chimera-vmc-scene-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "script.py")
	if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
		return err
	}
	before := strings.ReplaceAll(hydraVMCBefore, "{seed}", strconv.Itoa(hydraVMCSeed))
	// Blender's Python ignores the environment unless told: the script's is scriptEnv's, with no PYTHONPATH and
	// no user site, so what this lets in is the hash seed below.
	argv, _, ok := sandboxed(blender, []string{"-b", "--factory-startup", "--python-use-system-env", "--python-exit-code", "1",
		"--python-expr", before, "--python", path, "--python-expr", hydraVMCAfter, "--"}, dir)
	if !ok {
		return errors.New("this computer can't make a sandbox for it")
	}
	// The watchdog stops the run if Chimera goes away, as the check's.
	alive, keep, err := os.Pipe()
	if err != nil {
		return err
	}
	defer alive.Close()
	defer keep.Close()
	cctx, cancel := context.WithTimeout(ctx, hydraVMCBuildTime)
	defer cancel()
	cmd := watchedCommand(cctx, append([]string{"/bin/sh", "-c", watchdog, "chimera-vmc"}, argv...), dir, alive, keep)
	cmd.Env = append(cmd.Env, "PYTHONHASHSEED=0") // a set's order, and so the order things are made in
	// Blender 5 prints a script's error on stderr, 3.6 on stdout ("Error: Python: Traceback…"): both are kept.
	both, errs := &tailBuffer{max: 8000}, &tailBuffer{max: 8000}
	cmd.Stdout, cmd.Stderr = both, io.MultiWriter(both, errs)
	runErr := runWatched(cmd)
	killGroup(cmd)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	saved := filepath.Join(dir, hydraVMCSceneFile)
	// This runs outside the sandbox, so it won't follow a link the script left in the scene's place.
	fi, err := os.Lstat(saved)
	switch {
	case err == nil && fi.Mode().IsRegular() && fi.Size() > hydraVMCSceneMax:
		return fmt.Errorf("its scene is %.1f GB, more than a visual memory keeps", float64(fi.Size())/(1<<30))
	case err == nil && fi.Mode().IsRegular():
		return vmcCopyFile(saved, out)
	case cctx.Err() == context.DeadlineExceeded:
		return fmt.Errorf("it was still running after %s", hydraVMCBuildTime)
	case runErr == errTooBig:
		return runErr
	}
	e, ok := lastPyError(hidePaths(errs.String(), dir))
	if !ok {
		e, ok = lastPyError(hidePaths(both.String(), dir))
	}
	if ok {
		if f, inScript := e.scriptFrame(); inScript {
			return fmt.Errorf("it stopped at line %d: %s", f.Line, errLine(e))
		}
		return errors.New(errLine(e))
	}
	if runErr != nil {
		return fmt.Errorf("it stopped without saving its scene (%v)", runErr)
	}
	return errors.New("it didn't save its scene")
}
