package main

// ChimeraVMC: a visual memory for long visual work (Dec 14 2026; what and why: docs/vmc-plan.md, the build's
// contract: docs/vmc-build.md). Over long runs of visual work (a machine in Blender, a web page) models redo
// mistakes they had already fixed. The visual memory is kept by Chimera on disk, never by the model: every
// round the same views rendered the same way from a copy of the subject, what changed (measured), and what
// the person settled.
//
// This file is the foundation the other parts build on: the shapes they share (the JSON on disk), the
// ledger's folder and its rounds, one writer at a time, the kept states and their sums, a snap in order,
// and the picture subject. The other parts are their own files: Blender's renderers (vmc_blender.go), the
// page's (vmc_page.go), the comparison (vmc_diff.go, vmc_asked.go), settling (vmc_settle.go), the brief's
// pictures and words (vmc_sheet.go, vmc_font.go, vmc_brief.go) and the commands (vmc_cli.go).
//
// The ledger's folder (<project>/.vmc unless told otherwise: hidden, so a chat's model can neither read it
// nor change it):
//
//	vmc.json              the rig (VMCRig)
//	settled.json          what's settled (VMCSettledFile)
//	targets/              pinned pictures and outlines
//	rounds/0000/          round 0, made by InitVMC; each snap makes the next
//	  state/              the subject as it was, laid out as in the project: state/<the subject's path> and
//	                      what goes with it, so the round can be rendered again
//	  views/<view>.<pass>.png
//	  facts.json          VMCFacts
//	  changes/<view>.png  what changed, outlined
//	  markup/<view>.png   the person's markup over that view of the round before
//	  settled.json        settled.json as this round left it
//	  entry.json          VMCRound, written last: a round folder without it was never finished, and the
//	                      next snap removes it
//	brief.md, brief-N.png, ledger.md
//	lock                  one writer at a time
//
// Paths kept in the records are relative to the folder they're in: a target's "targets/photo-014.jpg" to
// the ledger's folder, a markup's "markup/three-quarter.png" to its round's folder.
//
// One writer at a time: every change to a ledger (a snap, init, settling or pinning a target by hand,
// rebuilding the brief) holds its lock, the kernel's lock on the file "lock" (flock on macOS and Linux,
// LockFileEx on Windows: vmc_lock_unix.go, vmc_lock_windows.go). A writer that crashed or was killed holds
// nothing: its lock went with its process, and the round it left half made is removed by the next snap. A
// second writer waits for the first, as long as its context allows and at most vmcLockWait, rather than
// being refused: two snaps at once make their rounds in turn, and a snap that then finds nothing changed
// and nothing new asked gives back the round the other one made, as any snap does. Reading takes no lock:
// every file is written whole (a temporary file renamed over it), so a reader sees a file as it was or as
// it is, never half written.
//
// For the other parts, besides the ledger's methods:
//
//	vmcAtomicWrite, vmcAtomicWriteWith   a file written whole, its folders made
//	vmcWriteJSON, vmcReadJSON            JSON the same way (indented, no HTML escaping)
//	vmcReadPNG, vmcWritePNG              a PNG as *image.NRGBA; an *image.NRGBA is written with its alpha (RGBA)
//	                                     even when opaque, any other image as Go picks (an opaque *image.RGBA
//	                                     as RGB, as the ids pass wants)
//	vmcDecodeAny                         any picture this computer can read (sips on a Mac for WebP, HEIC, TIFF)
//	vmcNRGBA                             any image as *image.NRGBA from (0, 0)
//	vmcSafeRel                           a path inside the project, checked
//	vmcCopyFile, vmcKeepFiles            files copied whole (into a round's state/)
//	vmcStateSum, vmcSumFiles             the state sums
//	vmcPlainName                         a name safe as a file's
//	vmcFindBlender                       the Blender a new ledger records
//	describe.go's shrink and resample    a picture made smaller (never for an ids pass: they average colours)

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"io/fs"
	"maps"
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
	"syscall"
	"time"
	"unicode/utf8"
)

// ---------- the shapes (docs/vmc-build.md: fields may be added, never renamed or dropped) ----------

// VMCRig is vmc.json: what's rendered and how, frozen at init so every round's pictures compare.
type VMCRig struct {
	Version        int         `json:"version"` // 1
	Kind           string      `json:"kind"`    // "blend", "script", "glb", "page", "picture"
	Subject        string      `json:"subject"` // relative to the project folder
	Views          []VMCView   `json:"views"`
	Main           string      `json:"main"`   // the view the brief leads with
	Passes         []string    `json:"passes"` // of "clay", "ids", "parts", "look"
	Size           int         `json:"size"`   // longest side of a view in pixels, default 1024
	Seed           int         `json:"seed"`
	Blender        string      `json:"blender,omitempty"`
	BlenderVersion string      `json:"blender_version,omitempty"`
	Targets        []VMCTarget `json:"targets,omitempty"`
	Made           time.Time   `json:"made"`

	// Budget is whom brief.md is made for (chimera vmc brief --formula, --tokens); nil: vmcDefaultBudget.
	Budget *VMCBudget `json:"budget,omitempty"`
	// Grid is the cube grid's frame (vmc_grid.go), fixed at round 0 for a Blender subject: nil for a page, a
	// picture, a ledger started with the grid off, or one older than the grid.
	Grid *VMCGridFrame `json:"grid,omitempty"`
	// GridOff and GridCube are what init was told of the grid (chimera vmc init --grid off, --cube): none, or
	// a cube's side in metres in place of a sixteenth of round 0's longest side. Never saved.
	GridOff  bool    `json:"-"`
	GridCube float64 `json:"-"`
	// Dir is the ledger's folder, absolute: set when the ledger is opened (renderers get it with the rig),
	// never saved.
	Dir string `json:"-"`
	// loaded says the rig was read from vmc.json, which anyone could have written (a visual memory shipped
	// in someone's project): its Blender is then the file's word, not the caller's, and is run only when it's
	// one Chimera finds by itself (vmcBlenderFor). A rig made in memory (init, a test) is the caller's own.
	loaded bool
}

type VMCView struct {
	Name   string    `json:"name"`             // "three-quarter", "blender-front", "blender-right", "blender-top", a camera's name, "desktop", "phone", "full", "section-<n>", "picture"
	Kind   string    `json:"kind"`             // "camera", "persp", "ortho", "viewport", "full", "section", "picture"
	From   string    `json:"from,omitempty"`   // the camera object copied, or a CSS selector
	Matrix []float64 `json:"matrix,omitempty"` // 16 numbers, camera to world, row-major, frozen at setup
	Lens   float64   `json:"lens,omitempty"`
	Sensor float64   `json:"sensor,omitempty"`
	Ortho  float64   `json:"ortho,omitempty"`
	Clip   []float64 `json:"clip,omitempty"`
	// Shift is a frozen camera's lens shift (x, y, as Blender has it once the sensor fit is AUTO): a camera
	// matched to a photo has one when the photo's middle isn't the lens's. Empty for every other view.
	Shift  []float64 `json:"shift,omitempty"`
	Width  int       `json:"width"`
	Height int       `json:"height"`
}

type VMCTarget struct {
	View    string `json:"view"`
	Image   string `json:"image"`             // under targets/
	Outline string `json:"outline,omitempty"` // a mask under targets/, white is the thing
	Note    string `json:"note,omitempty"`
}

type VMCFacts struct {
	Version int                     `json:"version"`
	Kind    string                  `json:"kind"`
	Units   string                  `json:"units"` // "m" or "px"
	Parts   []VMCPart               `json:"parts"`
	Views   map[string]VMCViewFacts `json:"views"`
	Notes   []string                `json:"notes,omitempty"` // what the renderer couldn't do, in words
	// Grid is the round's measure of the cube grid (Blender subjects with a grid: vmc_grid.go).
	Grid *VMCGridFacts `json:"grid,omitempty"`
	// held are the parts round 0 left out (a floor, a sky round all the rest), which a round's scene leaves out
	// too while they're still bigger than the rest (vmcSubjectParts): the ledger's (VMCLedger.held), set where
	// it reads or makes a round's facts. Never saved.
	held []string
}

// holding is f holding out held, the parts round 0 left out (vmcSubjectParts).
func (f VMCFacts) holding(held []string) VMCFacts {
	f.held = held
	return f
}

type VMCPart struct {
	Name       string        `json:"name"`
	Type       string        `json:"type"` // Blender object type, or the element's tag
	Parent     string        `json:"parent,omitempty"`
	Collection string        `json:"collection,omitempty"`
	Loc        [3]float64    `json:"loc"`
	Rot        [4]float64    `json:"rot"` // world orientation, quaternion w x y z
	Scale      [3]float64    `json:"scale"`
	Box        [2][3]float64 `json:"box"` // world (or page) min and max, evaluated
	Dims       [3]float64    `json:"dims"`
	Verts      int           `json:"verts,omitempty"`
	Faces      int           `json:"faces,omitempty"`
	Geo        string        `json:"geo,omitempty"` // hash of the evaluated shape in its own space, to 0.1 mm
	Mats       []string      `json:"mats,omitempty"`
	MatHash    string        `json:"mat_hash,omitempty"`
	ModHash    string        `json:"mod_hash,omitempty"`
	Render     bool          `json:"render"`
	Text       string        `json:"text,omitempty"` // pages: the first 60 characters
	TextHash   string        `json:"text_hash,omitempty"`
	Font       string        `json:"font,omitempty"`
	Color      string        `json:"color,omitempty"`
	Bg         string        `json:"bg,omitempty"`
	// Pages: Color and Bg are what shows (Bg the backgrounds behind the landmark laid over each other, Color its
	// text's over that); OwnColor and OwnBg are its own as its style gives them ("#rrggbb", "#rrggbbaa" partly
	// see-through, "none" wholly), so a background that changed behind it isn't taken for its own. A round
	// measured before these were kept has neither.
	OwnColor string `json:"own_color,omitempty"`
	OwnBg    string `json:"own_bg,omitempty"`
}

type VMCViewFacts struct {
	IDs    map[string]string `json:"ids,omitempty"`    // part name to its ids-pass colour, "#rrggbb"
	Pixels map[string]int    `json:"pixels,omitempty"` // part name to its pixels in that view
	Out    []string          `json:"out,omitempty"`    // parts outside the frame
	// Boxes: for pages, each landmark's box in this view's pixels (x, y, w, h), so a change in the
	// phone view can be named too (the landmarks' Box is measured at desktop width).
	Boxes map[string][4]int `json:"boxes,omitempty"`
}

type VMCAsked struct {
	Words  string   `json:"words,omitempty"`
	Parts  []string `json:"parts,omitempty"`
	Markup []string `json:"markup,omitempty"` // files under the round folder
	By     string   `json:"by,omitempty"`     // "words", "markup", "model", "hand"
	// Kept are the parts the words speak of only to keep them or to praise them ("don't touch the boom", "the
	// boom looks perfect now", "make the arm as long as the boom"): not asked about, so a settled one stays
	// guarded, and a fix of one waiting is accepted (vmc_settle.go). Never in Parts.
	Kept []string `json:"kept,omitempty"`
}

type VMCChange struct {
	Part     string  `json:"part"`
	Kind     string  `json:"kind"`  // added removed renamed moved turned resized reshaped repainted modifiers hidden shown restyled retexted
	Words    string  `json:"words"` // "turned 180° about Z", "length 2.90 to 2.60 m"
	Amount   float64 `json:"amount,omitempty"`
	Asked    bool    `json:"asked,omitempty"`
	Followed string  `json:"followed,omitempty"` // the part it moved with
	Settled  int     `json:"settled,omitempty"`  // the round it was settled in, if it was

	// With is the part the request asked about that this change went with: a part that touches it, or hangs
	// from it, changed in the same round ("the stick raised so the asked bucket stops sinking").
	With string `json:"with,omitempty"`
}

type VMCRegion struct {
	Box    [4]int   `json:"box"`   // x, y, w, h in the view's pixels
	Parts  []string `json:"parts"` // biggest first
	Pixels int      `json:"pixels"`
}

type VMCBroken struct {
	Part    string `json:"part"`
	Since   int    `json:"since"`
	Request string `json:"request"`
	Change  string `json:"change"`
	Back    bool   `json:"back,omitempty"` // closer to the state the person rejected
	// Key and By are the settlement that broke: a value's key ("dims.x"; "" for the part as a whole) and how it
	// was settled ("accepted" or "hand"), so its words never borrow another settlement's of the same part.
	Key string `json:"key,omitempty"`
	By  string `json:"by,omitempty"`
	// Near is a part the round's request asked about that this one touches or is near: the asked change may
	// have needed it, so the break is said as a question ("if the asked change didn't need it, put it back").
	Near string `json:"near,omitempty"`
	// Empty is the name of the space kept empty that this break is of (its Part is "empty:" and the name), and
	// Filled says this round filled it (it was clear in the round compared with): vmc_grid.go.
	Empty  string `json:"empty,omitempty"`
	Filled bool   `json:"filled,omitempty"`
}

type VMCClaim struct {
	Said string `json:"said"`
	Part string `json:"part,omitempty"`
	Done bool   `json:"done"`
}

type VMCRound struct {
	N         int                    `json:"round"`
	At        time.Time              `json:"at"`
	StateSum  string                 `json:"state_sum"`
	Asked     VMCAsked               `json:"asked"`
	Changes   []VMCChange            `json:"changes,omitempty"`
	Regions   map[string][]VMCRegion `json:"regions,omitempty"`
	Note      string                 `json:"note,omitempty"`
	Claims    []VMCClaim             `json:"claims,omitempty"`
	Score     map[string]float64     `json:"score,omitempty"`     // per view, 0 to 1
	Settled   []string               `json:"settled,omitempty"`   // parts that settled at this round
	Unsettled []string               `json:"unsettled,omitempty"` // parts this round's request unsettled
	Broken    []VMCBroken            `json:"broken,omitempty"`
	Open      []string               `json:"open,omitempty"`
	Rejected  bool                   `json:"rejected,omitempty"` // the ratchet didn't keep it
	Best      bool                   `json:"best,omitempty"`
	Notes     []string               `json:"notes,omitempty"`

	// Base is the round this one was compared with: the newest round before it that the ratchet kept
	// (-1 for round 0, which is compared with nothing).
	Base int `json:"base"`
	// Fresh says this Snap made the round; false when nothing changed and nothing new was asked, so it's
	// the last round given back. Never saved.
	Fresh bool `json:"-"`

	// ScoredWith is what each score was measured against: the target's sum (its picture and outline), so the
	// ratchet compares two rounds only on the views both were scored on against the same target.
	ScoredWith map[string]string `json:"scored_with,omitempty"`

	// The cube grid (vmc_grid.go). CubesCompared says this round's grid was compared with the base round's;
	// Cubes are the places that changed, biggest first; BackAndForth the places it put back as an earlier kept
	// round had them.
	CubesCompared bool            `json:"cubes_compared,omitempty"`
	Cubes         []VMCCubeRegion `json:"cubes,omitempty"`
	BackAndForth  []VMCBackForth  `json:"back_and_forth,omitempty"`
}

type VMCSettled struct {
	Part     string   `json:"part"`
	Key      string   `json:"key,omitempty"` // a value set by hand: "dims.x", "box.max.z", "loc.y", "angle.z"
	Want     float64  `json:"want,omitempty"`
	Tol      float64  `json:"tol,omitempty"`
	Since    int      `json:"since"`
	Request  string   `json:"request"`
	Settled  VMCPart  `json:"settled"`
	Rejected *VMCPart `json:"rejected,omitempty"`
	By       string   `json:"by"`    // "accepted" or "hand"
	State    string   `json:"state"` // "holds" or "broken"
	BrokenIn int      `json:"broken_in,omitempty"`

	// Silent says it was settled by the person's silence: the next request didn't name it, and they never said
	// in words that it's right ("the boom looks perfect now", "looks good") or settled it by hand. A model can
	// hold it more loosely than one the person approved. (Settlements from before this was kept have it false.)
	Silent bool `json:"silent,omitempty"`
	// With, CoupledIn and Was are the last time it was settled again because it changed with a part the
	// request asked about: that part, that round, and the state it was settled in before.
	With      string   `json:"with,omitempty"`
	CoupledIn int      `json:"coupled_in,omitempty"`
	Was       *VMCPart `json:"was,omitempty"`

	// Empty makes it a settlement of a space instead of a part: kept empty (vmc_grid.go). Its Part is "empty:"
	// and the space's name; it's always by hand.
	Empty *VMCEmptySpace `json:"empty,omitempty"`
}

type VMCCandidate struct {
	Part    string  `json:"part"`
	Round   int     `json:"round"`
	Request string  `json:"request"`
	Before  VMCPart `json:"before"`
	After   VMCPart `json:"after"`
}

type VMCBudget struct {
	Sees      bool   `json:"sees"`
	Formula   string `json:"formula"`    // "qwen": (w/32)*(h/32)+2 a picture; "claude": w*h/750; "words": no pictures
	MaxTokens int    `json:"max_tokens"` // for the pictures, all together; default 1500
}

type VMCBriefOut struct {
	Text     string   `json:"text"`
	Pictures []string `json:"pictures"` // full paths, in order
	Tokens   int      `json:"tokens"`   // words and pictures by the budget's formula
}

// VMCSettledFile is settled.json.
type VMCSettledFile struct {
	Settled    []VMCSettled   `json:"settled"`
	Candidates []VMCCandidate `json:"candidates"`
	// Round is the last round whose settling this holds (a snap writes its round's entry first, then this:
	// a file behind the last round is put back from that round's own copy, rounds/NNNN/settled.json).
	Round int `json:"round"`
	// Prev is the facts of the round the one being settled is compared with (VMCRound.Base): a fix's state
	// before (VMCCandidate.Before) comes from it. Snap sets it only while vmcSettleRound runs.
	Prev *VMCFacts `json:"-"`
}

// VMCSnapOpts is what a snap is told.
type VMCSnapOpts struct {
	// Asked is the person's request this round answers: their words, the parts they named (By says how the
	// parts were found, when the caller knows). Its Markup is ignored here: markups come in Markups.
	Asked VMCAsked
	// Note is the model's own note on what it changed (optional): its claims are checked against what was
	// measured.
	Note string
	// Ratchet keeps the round only if it doesn't go backwards (vmcRatchet): a round it rejects leaves
	// settled.json as it was before the round, and the next round is compared with the last one kept.
	Ratchet bool
	// RatchetNow, when given, says whether to ratchet as the round is decided, read just before (in place of
	// Ratchet): a chat's switch turned off while the round rendered then keeps the round.
	RatchetNow func() bool
	// Force makes a round even when nothing changed and nothing new was asked.
	Force bool
	// Markups are the person's markups: a view's name to a picture drawn over that view of the round they
	// saw (the last one kept), anywhere on disk. Each is kept as the round's markup/<view>.png.
	Markups map[string]string
	// Blender is a Blender the person names for this snap (chimera vmc snap --blender): a Blender subject is
	// rendered with it, as their own choice. It isn't recorded: the visual memory still names its own.
	Blender string
}

// VMCLedger is a visual memory opened from its folder. Its fields are what was read when it was opened, or
// what it last wrote: every writer (Snap, SettleByHand, Unsettle, AddTarget, RebuildBrief) reads vmc.json
// and settled.json again once it holds the lock, so another process's change is never written over.
type VMCLedger struct {
	Project string         // the project's folder, absolute (links resolved)
	Dir     string         // the ledger's folder, absolute (links resolved)
	Rig     VMCRig         // vmc.json (Rig.Dir is Dir)
	Settled VMCSettledFile // settled.json

	// notes are what reading the ledger found wrong and went round (a settled.json broken by hand, a round
	// that couldn't be read), in words: a snap says them in its round, the commands print them (Notes).
	notes []string
	// held are the parts round 0 left out (vmcRoundZeroHeld): every later round's cube grid and comparison leave
	// them out too. Its facts carry them (Facts).
	held []string
}

// Notes are what reading the visual memory found wrong and went round, in words (none when all was well).
func (l *VMCLedger) Notes() []string { return slices.Clone(l.notes) }

// note adds a note once.
func (l *VMCLedger) note(format string, args ...any) {
	if s := fmt.Sprintf(format, args...); !slices.Contains(l.notes, s) {
		l.notes = append(l.notes, s)
	}
}

// vmcRenderer renders one kind of subject. The picture's is below; Blender's and the page's are in
// vmc_blender.go and vmc_page.go.
type vmcRenderer interface {
	// Setup is called once, by InitVMC: with rig.Views empty it picks the views; with views given (chimera
	// vmc init --view) it keeps them and fills in what they lack (a camera view's frozen matrix and lens,
	// sizes). It may set Passes and Main too (InitVMC fills them when it doesn't).
	Setup(ctx context.Context, project string, rig *VMCRig) error
	// Keep copies the subject (and what goes with it) from the project into state/, a new round's empty
	// folder, laid out as in the project, and gives the state's sum (vmcStateSum, or vmcSumFiles over what
	// decides the state).
	Keep(ctx context.Context, project string, rig VMCRig, state string) (sum string, err error)
	// Render renders the kept state into views/ (<view>.<pass>.png for each of rig.Views and rig.Passes)
	// and measures it.
	Render(ctx context.Context, state string, rig VMCRig, views string) (VMCFacts, error)
}

// vmcRendererFor is the renderer for a kind of subject.
func vmcRendererFor(kind string) (vmcRenderer, error) {
	switch kind {
	case "picture":
		return vmcPictureRenderer{}, nil
	case "blend", "script", "glb":
		return newVMCBlenderRenderer(kind), nil
	case "page":
		return newVMCPageRenderer(), nil
	}
	return nil, fmt.Errorf("there's no renderer for %q", kind)
}

// ---------- settings ----------

const (
	vmcVersion     = 1
	vmcDefaultSize = 1024
	vmcSizeMax     = 8192                    // a view's longest side, at most: past it a picture is too big to render and read
	vmcPixMax      = vmcSizeMax * vmcSizeMax // the biggest view a rig allows is read back; a bigger picture is made smaller by sips first (on a Mac), or not read
	vmcWordsMax    = 20_000                  // characters of a request kept
	vmcNoteMax     = 1 << 20                 // a model's note
	vmcLockPoll    = 100 * time.Millisecond
)

// vmcLockWait is how long a writer waits for the lock before giving up (tests make it shorter).
var vmcLockWait = 5 * time.Minute

var vmcDefaultBudget = VMCBudget{Sees: true, Formula: "qwen", MaxTokens: 1500}

var (
	vmcKinds  = []string{"blend", "script", "glb", "page", "picture"}
	vmcPasses = []string{"clay", "ids", "parts", "look"}
)

// Seams for tests: Snap settles and ratchets through these, and tells vmcSnapHook how far it got.
var (
	vmcSettleFor  = vmcSettleRound
	vmcRatchetFor = vmcRatchet
	vmcSnapHook   func(stage string) // "locked", "kept", "rendered", "written"
)

func vmcDefaultPasses(kind string) []string {
	switch kind {
	case "blend", "script", "glb":
		return []string{"clay", "ids", "parts"}
	}
	return []string{"clay"}
}

func vmcUnits(kind string) string {
	if kind == "page" || kind == "picture" {
		return "px"
	}
	return "m"
}

// ---------- making and opening a ledger ----------

// InitVMC starts a visual memory of rig.Subject (a path relative to project) in dir (default
// <project>/.vmc; a relative dir is relative to the project): the kind (told by the subject when rig.Kind
// is empty), the views (the renderer's Setup), the targets (rig.Targets' Image and Outline are pictures
// anywhere, absolute or relative to the project: they're copied into targets/), round 0, then vmc.json,
// settled.json, the brief and ledger.md. A folder that holds a ledger already is refused (StartVMCAgain
// starts one again), as is one that holds anything but what an init that didn't finish left (vmcCanStart).
// An init that fails leaves the folder as it was: the folders it made go, else its lock. Blender's kinds
// record the Blender they're rendered with: rig.Blender (a Mac's Blender.app is its program inside), else
// vmcFindBlender's.
func InitVMC(ctx context.Context, project, dir string, rig VMCRig) (*VMCLedger, error) {
	vmcSweepRunFolders()
	proj, err := vmcProjectDir(project)
	if err != nil {
		return nil, err
	}
	subject, full, err := vmcSubject(proj, rig.Subject)
	if err != nil {
		return nil, err
	}
	ldir := vmcLedgerDir(proj, dir)
	for try := 1; ; try++ {
		made, err := vmcMakeFolder(ldir)
		if errors.Is(err, errVMCGone) && try < vmcInitTries {
			time.Sleep(time.Duration(try) * 20 * time.Millisecond)
			continue
		} else if err != nil {
			return nil, err
		}
		l, err := vmcInitIn(ctx, proj, ldir, subject, full, rig)
		if err == nil {
			return l, nil
		}
		// The folder can be taken away at any step, not only while this one waits for the lock: a step that
		// found no file there, with the folder gone, is the same (macOS says "invalid argument" for it as well).
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.EINVAL) {
			for i := 0; i < 10 && !errors.Is(err, errVMCGone); i++ { // what's in it goes first, so it may be going right now
				if _, e := os.Lstat(ldir); errors.Is(e, fs.ErrNotExist) {
					err = errVMCGone
				} else {
					time.Sleep(10 * time.Millisecond)
				}
			}
		}
		// A failed init leaves things as they were: the folders it made go (when nothing else got into
		// them), else its lock.
		vmcRemoveIfOnlyLock(ldir, len(made) > 0)
		for _, d := range made[min(1, len(made)):] {
			os.Remove(d) // only an empty folder goes
		}
		// Another init that failed while this one waited took back the folder they both made: start again.
		if !errors.Is(err, errVMCGone) || try == vmcInitTries {
			return nil, err
		}
		time.Sleep(time.Duration(try) * 10 * time.Millisecond)
	}
}

// vmcMakeFolder makes a ledger's folder and says which folders that took, the ledger's own first (--dir
// renders/vmc can take two). A folder on the way taken away at this very moment, by another init that failed,
// is errVMCGone (macOS answers "invalid argument" then, as often as "no such file").
func vmcMakeFolder(ldir string) (made []string, err error) {
	for d := ldir; filepath.Dir(d) != d; d = filepath.Dir(d) {
		if _, err := os.Lstat(d); !errors.Is(err, fs.ErrNotExist) {
			break
		}
		made = append(made, d)
	}
	if err := os.MkdirAll(ldir, 0o755); err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.EINVAL) {
			for _, d := range made {
				os.Remove(d) // only an empty folder goes
			}
			err = fmt.Errorf("couldn't make the visual memory's folder: %w", errVMCGone)
		}
		return nil, err
	}
	return made, nil
}

// vmcInitIn is the rest of InitVMC, its folder made: the folder checked, then round 0 under the lock.
func vmcInitIn(ctx context.Context, proj, ldir, subject, full string, rig VMCRig) (*VMCLedger, error) {
	if real, err := filepath.EvalSymlinks(ldir); err == nil {
		ldir = real
	}
	switch {
	case ldir == proj:
		return nil, errors.New("the visual memory needs a folder of its own, not the project's")
	case vmcInside(ldir, full):
		return nil, errors.New("the subject can't be inside the visual memory's own folder")
	}
	// Refused before the lock too, so a folder that isn't a ledger's isn't left with a lock file in it.
	if err := vmcCanStart(ldir); err != nil {
		return nil, err
	}
	unlock, err := vmcLock(ctx, ldir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	return vmcInitLocked(ctx, proj, ldir, subject, full, rig)
}

// StartVMCAgain starts a visual memory again in its folder: the one there, if any, is moved aside (beside
// it, as "<folder>-before-<date>-<time>": nothing is deleted), then InitVMC. It gives where the old one went
// ("" when there was none). When the new one can't start, the old one goes back where it was (a typo in
// a view mustn't leave the person without their history); if it can't, the error says where it is.
func StartVMCAgain(ctx context.Context, project, dir string, rig VMCRig) (*VMCLedger, string, error) {
	proj, err := vmcProjectDir(project)
	if err != nil {
		return nil, "", err
	}
	ldir := vmcLedgerDir(proj, dir)
	aside := ""
	if fileExists(filepath.Join(ldir, "vmc.json")) {
		if real, err := filepath.EvalSymlinks(ldir); err == nil {
			ldir = real
		}
		unlock, err := vmcLock(ctx, ldir)
		if err != nil {
			return nil, "", err
		}
		aside = ldir + "-before-" + time.Now().Format("20060102-150405")
		for i := 2; fileExists(aside); i++ {
			aside = fmt.Sprintf("%s-before-%s-%d", ldir, time.Now().Format("20060102-150405"), i)
		}
		err = os.Rename(ldir, aside)
		unlock()
		if err != nil {
			// Windows can't move a folder with a file open in it: the lock was just let go.
			if err = os.Rename(ldir, aside); err != nil {
				return nil, "", fmt.Errorf("couldn't move the old visual memory aside: %v", err)
			}
		}
	}
	l, err := InitVMC(ctx, proj, dir, rig)
	if err != nil && aside != "" {
		// A failed init took away the folder it made, so the old one's place is free again.
		if _, statErr := os.Lstat(ldir); errors.Is(statErr, fs.ErrNotExist) && os.Rename(aside, ldir) == nil {
			return nil, "", err
		}
		return nil, aside, fmt.Errorf("%w (the visual memory that was there is in %s)", err, aside)
	}
	return l, aside, err
}

// vmcCanStart refuses a folder a ledger can't be started in: one that holds a ledger already, or anything
// but what an init that didn't finish left there (which init moves aside). Such an init always left its
// marker (vmcInitMarker: Chimera's own words, written before anything else of the ledger's and taken away
// once it's whole), so in a folder without it even a targets/ or a brief.md is someone else's: the person's
// own reference pictures, say, beside a file of theirs called lock.
func vmcCanStart(ldir string) error {
	if fileExists(filepath.Join(ldir, "vmc.json")) {
		return fmt.Errorf("there's a visual memory in %s already (start it again to make a new one)", ldir)
	}
	ents, err := os.ReadDir(ldir)
	if err != nil {
		return err
	}
	leftovers := vmcIsInitMarker(filepath.Join(ldir, vmcInitMarker))
	for _, e := range ents {
		name := e.Name()
		if vmcKeptInPlace(name) {
			continue
		}
		if !leftovers || !vmcLedgerFile(name) {
			return fmt.Errorf("%s holds other files (%s, …): a visual memory needs an empty folder of its own", ldir, name)
		}
	}
	return nil
}

const (
	vmcInitTries = 8 // how often an init starts again when another that failed took its folder away
	// vmcInitMarker is the file an init writes first and takes away once the ledger is whole: a folder that
	// has it (with vmcInitMarkerWords in it) holds an init's leftovers, and nothing else does.
	vmcInitMarker      = ".vmc-init"
	vmcInitMarkerWords = "chimera vmc init: unfinished"
	// vmcUnfinishedPrefix starts the folder an init moves the leftovers of an init that didn't finish into
	// (".vmc-unfinished-20261215-090102"), inside the ledger's folder: moved aside, never deleted.
	vmcUnfinishedPrefix = ".vmc-unfinished-"
)

// vmcIsInitMarker says whether p is an init's marker, as Chimera writes it.
func vmcIsInitMarker(p string) bool {
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 4096 {
		return false
	}
	b, err := os.ReadFile(p)
	return err == nil && strings.HasPrefix(string(b), vmcInitMarkerWords)
}

// vmcKeptInPlace says a name at the top of a ledger's folder stays where it is when an init starts there:
// the lock, Finder's .DS_Store, what an earlier init moved aside, and the chat's own file (a chat owns the
// folder, whichever start of its ledger is in it).
func vmcKeptInPlace(name string) bool {
	return name == "lock" || name == ".DS_Store" || name == vmcChatFile || strings.HasPrefix(name, vmcUnfinishedPrefix)
}

// vmcMoveLeftoversAside moves what an init that didn't finish left in ldir (its marker vouches for it: see
// vmcCanStart) into a folder of its own beside them, and says where ("" when there was nothing).
func vmcMoveLeftoversAside(ldir string) (string, error) {
	if !vmcIsInitMarker(filepath.Join(ldir, vmcInitMarker)) {
		return "", nil
	}
	ents, err := os.ReadDir(ldir)
	if err != nil {
		return "", err
	}
	aside := filepath.Join(ldir, vmcUnfinishedPrefix+time.Now().Format("20060102-150405"))
	for i := 2; fileExists(aside); i++ {
		aside = filepath.Join(ldir, fmt.Sprintf("%s%s-%d", vmcUnfinishedPrefix, time.Now().Format("20060102-150405"), i))
	}
	if err := os.Mkdir(aside, 0o755); err != nil {
		return "", err
	}
	for _, e := range ents {
		name := e.Name()
		if vmcKeptInPlace(name) {
			continue
		}
		if err := os.Rename(filepath.Join(ldir, name), filepath.Join(aside, name)); err != nil {
			return "", fmt.Errorf("couldn't move what an unfinished start left aside: %w", err)
		}
	}
	return aside, nil
}

func vmcInitLocked(ctx context.Context, proj, ldir, subject, full string, rig VMCRig) (l *VMCLedger, err error) {
	if err := vmcCanStart(ldir); err != nil {
		return nil, err
	}
	aside, err := vmcMoveLeftoversAside(ldir) // what an init that didn't finish left
	if err != nil {
		return nil, err
	}
	marker := fmt.Sprintf("%s (process %d, %s)\n", vmcInitMarkerWords, os.Getpid(), time.Now().Format(time.RFC3339))
	if err := vmcAtomicWrite(filepath.Join(ldir, vmcInitMarker), []byte(marker)); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			vmcClearLedger(ldir) // what this init wrote: the folder is as it was (with what was moved aside)
		}
	}()

	if rig.Kind == "" {
		if rig.Kind, err = vmcDetectKind(full); err != nil {
			return nil, err
		}
	} else if !slices.Contains(vmcKinds, rig.Kind) {
		return nil, fmt.Errorf("there's no kind of subject called %q (%s)", rig.Kind, strings.Join(vmcKinds, ", "))
	}
	rig.Version = vmcVersion
	rig.Subject = subject
	rig.Dir = ldir
	rig.Made = time.Now().UTC().Truncate(time.Second)
	if rig.Size == 0 {
		rig.Size = vmcDefaultSize
	}
	if rig.Size < 64 || rig.Size > vmcSizeMax {
		return nil, fmt.Errorf("a view's longest side can be 64 to %d pixels, not %d", vmcSizeMax, rig.Size)
	}
	if len(rig.Passes) == 0 {
		rig.Passes = vmcDefaultPasses(rig.Kind)
	}
	switch rig.Kind {
	case "blend", "script", "glb":
		if rig.Blender == "" {
			rig.Blender, rig.BlenderVersion = vmcFindBlender()
		} else {
			if rig.Blender, err = vmcBlenderProgram(rig.Blender); err != nil {
				return nil, err
			}
			vmcGiveBlender(rig.Blender) // the caller's own choice: trusted when this run snaps it again (vmcBlenderFor)
			if rig.BlenderVersion == "" {
				rig.BlenderVersion = blenderVersionOf(rig.Blender)
			}
		}
		if rig.Blender != "" && !fileExists(rig.Blender) {
			return nil, fmt.Errorf("there's no Blender at %s", rig.Blender)
		}
	default:
		rig.Blender, rig.BlenderVersion = "", ""
	}
	targets := rig.Targets
	rig.Targets = nil

	r, err := vmcRendererFor(rig.Kind)
	if err != nil {
		return nil, err
	}
	if err := r.Setup(ctx, proj, &rig); err != nil {
		return nil, fmt.Errorf("couldn't set up the views: %w", err)
	}
	rig.Dir = ldir
	if err := vmcCheckRig(&rig); err != nil {
		return nil, err
	}
	l = &VMCLedger{Project: proj, Dir: ldir, Rig: rig}
	for _, t := range targets {
		pinned, err := l.pinTarget(t)
		if err != nil {
			return nil, err
		}
		l.Rig.Targets = vmcWithTarget(l.Rig.Targets, pinned)
	}

	// Round 0: nothing to compare with, nothing to settle.
	state, views := l.StateDir(0), l.ViewsDir(0)
	for _, d := range []string{state, views} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	sum, kept, err := vmcKeepWith(ctx, r, proj, l.Rig, state)
	if err != nil {
		return nil, fmt.Errorf("couldn't keep %s: %w", subject, err)
	}
	facts, err := r.Render(ctx, state, l.Rig, views)
	if err != nil {
		return nil, fmt.Errorf("couldn't render %s: %w", subject, err)
	}
	facts = vmcFactsDefaults(facts, l.Rig.Kind)
	if l.Rig.Grid != nil && facts.Grid != nil {
		// The parts round 0's grid left out (a floor, a sky round all the rest), named as its facts name them,
		// are kept with the frame: every later round's grid and comparison hold them out too, however the work
		// grows.
		l.Rig.Grid.Backdrops = vmcHeldBackdrops(facts.Grid.Backdrops)
	}
	if err := vmcWriteJSON(l.FactsPath(0), facts); err != nil {
		return nil, err
	}
	if kept != nil {
		if err := vmcWriteJSON(filepath.Join(l.RoundDir(0), "kept.json"), vmcKeptRecord{Files: kept}); err != nil {
			return nil, err
		}
	}
	score, scoreNotes := vmcScoreNotes(l.Rig, ldir, views)
	r0 := VMCRound{N: 0, At: time.Now().UTC().Truncate(time.Millisecond), StateSum: sum, Base: -1, Score: score}
	r0.Notes = append(slices.Clone(facts.Notes), scoreNotes...) // what the renderer couldn't do, said where it's read
	if aside != "" {
		r0.Notes = append(r0.Notes, fmt.Sprintf("What a start of a visual memory here that didn't finish left was moved aside to %s.", filepath.Base(aside)))
	}
	l.Settled = VMCSettledFile{Round: 0}
	if err := l.saveSettledTo(filepath.Join(l.RoundDir(0), "settled.json")); err != nil {
		return nil, err
	}
	if err := l.SaveRound(r0); err != nil {
		return nil, err
	}
	if err := l.SaveRig(); err != nil {
		return nil, err
	}
	if err := l.SaveSettled(); err != nil {
		return nil, err
	}
	if notes := l.rebuild(); len(notes) > 0 {
		r0.Notes = append(r0.Notes, notes...)
		_ = l.SaveRound(r0)
	}
	// Whole: nothing of it is unfinished now. (A marker left beside vmc.json vouches for nothing: a folder
	// with vmc.json is never started in again.)
	_ = os.Remove(filepath.Join(ldir, vmcInitMarker))
	return l, nil
}

// OpenVMC opens the visual memory in dir (default <project>/.vmc; a relative dir is relative to the
// project).
func OpenVMC(project, dir string) (*VMCLedger, error) {
	proj, err := vmcProjectDir(project)
	if err != nil {
		return nil, err
	}
	ldir := vmcLedgerDir(proj, dir)
	if real, err := filepath.EvalSymlinks(ldir); err == nil {
		ldir = real
	}
	if !fileExists(filepath.Join(ldir, "vmc.json")) {
		return nil, fmt.Errorf("there's no visual memory in %s (chimera vmc init starts one)", ldir)
	}
	l := &VMCLedger{Project: proj, Dir: ldir}
	if err := l.load(false); err != nil {
		return nil, err
	}
	return l, nil
}

// vmcHasLedger says whether dir (as OpenVMC takes it) holds a visual memory.
func vmcHasLedger(project, dir string) bool {
	proj, err := vmcProjectDir(project)
	return err == nil && fileExists(filepath.Join(vmcLedgerDir(proj, dir), "vmc.json"))
}

// load reads vmc.json and settled.json. Neither is taken on trust: Chimera wrote them, but anyone could have
// changed them (a visual memory shipped in someone's project), so the rig is checked as init checks it and
// for what only a changed file could hold (vmcCheckLoadedRig), and a settlement of no part is dropped. A
// settled.json that can't be read is taken from the newest round's own copy, with a note. Under the lock
// (fix), a settled.json behind the last round, or one that can't be read, is put back from that round's own
// copy: a snap stopped between writing its round and settled.json.
func (l *VMCLedger) load(fix bool) error {
	l.notes = nil
	var rig VMCRig
	if err := vmcReadJSON(filepath.Join(l.Dir, "vmc.json"), &rig); err != nil {
		return fmt.Errorf("couldn't read the visual memory's vmc.json: %w", err)
	}
	if rig.Version > vmcVersion {
		return fmt.Errorf("this visual memory was made by a newer Chimera (version %d)", rig.Version)
	}
	rig.Dir = l.Dir
	if err := vmcCheckLoadedRig(&rig); err != nil {
		return fmt.Errorf("the visual memory's vmc.json isn't as Chimera writes it, so it isn't used: %v. Fix it by hand, or start the visual memory again (chimera vmc init --again)", vmcShown(err.Error()))
	}
	rig.loaded = true
	l.Rig = rig
	l.held = l.roundZeroHeld()
	top := filepath.Join(l.Dir, "settled.json")
	var s VMCSettledFile
	broken := false
	if err := vmcReadJSON(top, &s); err != nil && !errors.Is(err, fs.ErrNotExist) {
		broken = true
		s = VMCSettledFile{}
		why := vmcShown(err.Error())
		if n, copied, ok := l.newestSettledCopy(); ok {
			s = copied
			l.note("settled.json couldn't be read (%s), so round %d's own copy of it was used.", why, n)
		} else {
			l.note("settled.json couldn't be read (%s), and no round kept a copy that can be, so nothing counts as settled.", why)
		}
	}
	l.Settled = vmcSettledClean(s, l)
	if n, _, err := l.Last(); err == nil && l.Settled.Round < n {
		var snap VMCSettledFile
		if vmcReadJSON(filepath.Join(l.RoundDir(n), "settled.json"), &snap) == nil && snap.Round == n {
			l.Settled, broken = vmcSettledClean(snap, l), true
		}
	}
	if fix && broken {
		// The file that couldn't be read is kept beside it, not written over: someone may have been editing it.
		if _, err := os.Stat(top); err == nil && !vmcReadJSONOK(top) {
			aside := top + ".unreadable"
			if os.Rename(top, aside) == nil {
				l.note("The settled.json that couldn't be read is kept as settled.json.unreadable.")
			}
		}
		return l.SaveSettled()
	}
	return nil
}

// vmcReadJSONOK says whether a JSON file can be read.
func vmcReadJSONOK(p string) bool {
	var v any
	return vmcReadJSON(p, &v) == nil
}

// newestSettledCopy is the newest round's own copy of settled.json that can be read.
func (l *VMCLedger) newestSettledCopy() (int, VMCSettledFile, bool) {
	rs := l.Rounds()
	for i := len(rs) - 1; i >= 0; i-- {
		var s VMCSettledFile
		if vmcReadJSON(filepath.Join(l.RoundDir(rs[i]), "settled.json"), &s) == nil {
			return rs[i], s, true
		}
	}
	return 0, VMCSettledFile{}, false
}

// vmcSettledClean is a settled file as it's used: a settlement or a fix waiting that names no part (a null
// in the list, say) is dropped, with a note: it would be a part "" broken for good, which nothing can free.
func vmcSettledClean(s VMCSettledFile, l *VMCLedger) VMCSettledFile {
	dropped := 0
	s.Settled = slices.DeleteFunc(s.Settled, func(se VMCSettled) bool {
		if strings.TrimSpace(se.Part) == "" || se.Empty != nil && !vmcEmptySpaceOK(se) {
			dropped++
			return true
		}
		return false
	})
	s.Candidates = slices.DeleteFunc(s.Candidates, func(c VMCCandidate) bool {
		if strings.TrimSpace(c.Part) == "" {
			dropped++
			return true
		}
		return false
	})
	if dropped > 0 && l != nil {
		l.note("settled.json had %s that named no part, so %s left out.", countOf(dropped, "entry", "entries"), map[bool]string{true: "it was", false: "they were"}[dropped == 1])
	}
	return s
}

var (
	vmcViewKinds    = []string{"camera", "persp", "ortho", "viewport", "full", "section", "picture"}
	vmcTargetRelRe  = regexp.MustCompile(`^targets/[A-Za-z0-9][A-Za-z0-9._-]{0,119}$`)
	vmcMarkupRelRe  = regexp.MustCompile(`^markup/[A-Za-z0-9][A-Za-z0-9._-]{0,79}\.png$`)
	vmcBudgetForms  = []string{"", "qwen", "claude", "words"}
	vmcBudgetTokens = 1_000_000
)

// vmcCheckLoadedRig checks a rig read from vmc.json: as init checks it (vmcCheckRig: plain view names, once
// each, sizes, passes), and what a changed file could hold that init never writes: a kind there's no
// renderer for, a subject outside the project, a view of no kind, numbers that aren't numbers, a target
// that isn't a file Chimera pinned in targets/, a brief for no reader. What's left (a Blender's path) is
// checked where it's used.
func vmcCheckLoadedRig(rig *VMCRig) error {
	if !slices.Contains(vmcKinds, rig.Kind) {
		return fmt.Errorf("its kind of subject is %q, which isn't one (%s)", rig.Kind, strings.Join(vmcKinds, ", "))
	}
	if err := vmcRelForm(rig.Subject); err != nil {
		return fmt.Errorf("its subject, %q: %v", rig.Subject, err)
	}
	if rig.Size != 0 && (rig.Size < 64 || rig.Size > vmcSizeMax) {
		return fmt.Errorf("its views' longest side is %d pixels, not 64 to %d", rig.Size, vmcSizeMax)
	}
	if err := vmcCheckRig(rig); err != nil {
		return err
	}
	finite := func(xs ...float64) bool {
		for _, x := range xs {
			if !vmcFinite(x) {
				return false
			}
		}
		return true
	}
	for _, v := range rig.Views {
		switch {
		case !slices.Contains(vmcViewKinds, v.Kind):
			return fmt.Errorf("view %s is of kind %q, which isn't one (%s)", v.Name, v.Kind, strings.Join(vmcViewKinds, ", "))
		case len(v.Matrix) != 0 && (len(v.Matrix) != 16 || !finite(v.Matrix...)):
			return fmt.Errorf("view %s's camera matrix has to be 16 numbers", v.Name)
		case !finite(v.Lens, v.Sensor, v.Ortho) || v.Lens < 0 || v.Sensor < 0 || v.Ortho < 0:
			return fmt.Errorf("view %s's lens, sensor and scale have to be numbers of 0 or more", v.Name)
		case len(v.Clip) != 0 && (len(v.Clip) != 2 || !finite(v.Clip...)):
			return fmt.Errorf("view %s's clipping has to be two numbers", v.Name)
		}
	}
	for _, t := range rig.Targets {
		switch {
		case !slices.ContainsFunc(rig.Views, func(v VMCView) bool { return v.Name == t.View }):
			return fmt.Errorf("it has a target for %q, a view it doesn't have", t.View)
		case !vmcTargetRelRe.MatchString(t.Image):
			return fmt.Errorf("the target for %s is %q, which isn't a picture in its targets folder (Chimera reads only targets it pinned itself)", t.View, t.Image)
		case t.Outline != "" && !vmcTargetRelRe.MatchString(t.Outline):
			return fmt.Errorf("the outline for %s is %q, which isn't a picture in its targets folder (Chimera reads only outlines it pinned itself)", t.View, t.Outline)
		}
	}
	if b := rig.Budget; b != nil && (!slices.Contains(vmcBudgetForms, b.Formula) || b.MaxTokens < 0 || b.MaxTokens > vmcBudgetTokens) {
		return fmt.Errorf("its brief is for %q with %d tokens of pictures, which isn't a reader it knows", b.Formula, b.MaxTokens)
	}
	return nil
}

// vmcRelForm checks a path kept in a record is one in the project as Chimera writes them: relative, with
// slashes, cleaned, never leaving it or naming something hidden.
func vmcRelForm(rel string) error {
	slash := strings.ReplaceAll(rel, "\\", "/")
	switch {
	case strings.TrimSpace(rel) == "":
		return errors.New("it's empty")
	case path.IsAbs(slash) || filepath.IsAbs(rel) || filepath.VolumeName(rel) != "":
		return errors.New("it's a full path, not one in the project")
	case path.Clean(slash) != slash:
		return errors.New("it isn't a plain path in the project")
	}
	for _, seg := range strings.Split(slash, "/") {
		switch {
		case seg == "..":
			return errors.New("it leaves the project")
		case strings.HasPrefix(seg, "."):
			return errors.New("it names something hidden")
		}
	}
	return nil
}

// ---------- reading rounds ----------

// Rounds are the finished rounds' numbers, in order (a round folder without entry.json isn't finished).
func (l *VMCLedger) Rounds() []int {
	ents, err := os.ReadDir(filepath.Join(l.Dir, "rounds"))
	if err != nil {
		return nil
	}
	var out []int
	for _, e := range ents {
		n, ok := vmcRoundNumber(e.Name())
		if ok && e.IsDir() && fileExists(filepath.Join(l.RoundDir(n), "entry.json")) {
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out
}

func vmcRoundNumber(name string) (int, bool) {
	if len(name) < 4 {
		return 0, false
	}
	for _, c := range name {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(name)
	return n, err == nil
}

// Round is round n's entry.json. Its number is its folder's, and a markup it names that isn't
// markup/<view>.png in its own folder is left out (the file's word isn't taken for a path).
func (l *VMCLedger) Round(n int) (VMCRound, error) {
	var r VMCRound
	if err := vmcReadJSON(filepath.Join(l.RoundDir(n), "entry.json"), &r); err != nil {
		return VMCRound{}, fmt.Errorf("couldn't read round %d: %w", n, err)
	}
	r.N = n
	r.Asked.Markup = slices.DeleteFunc(r.Asked.Markup, func(m string) bool { return !vmcMarkupRelRe.MatchString(m) })
	return r, nil
}

// readable is round n's entry, or a note that it can't be read (that round is then left out).
func (l *VMCLedger) readable(n int) (VMCRound, bool) {
	r, err := l.Round(n)
	if err != nil {
		l.note("Round %d's entry.json can't be read (%s), so round %d is left out.", n, vmcShown(vmcJSONWhy(err)), n)
		return VMCRound{}, false
	}
	return r, true
}

// vmcJSONWhy is why a JSON file couldn't be read, without its path (the round's number says which).
func vmcJSONWhy(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	if u := errors.Unwrap(err); u != nil {
		return u.Error()
	}
	return err.Error()
}

// Facts is round n's facts.json.
func (l *VMCLedger) Facts(n int) (VMCFacts, error) {
	var f VMCFacts
	if err := vmcReadJSON(l.FactsPath(n), &f); err != nil {
		return VMCFacts{}, fmt.Errorf("couldn't read round %d's facts: %w", n, err)
	}
	return f.holding(l.held), nil
}

// Last is the newest finished round that can be read: one whose entry.json can't be read (broken by hand)
// is left out, with a note, rather than stopping every snap and brief.
func (l *VMCLedger) Last() (int, VMCRound, error) {
	rs := l.Rounds()
	if len(rs) == 0 {
		return 0, VMCRound{}, errors.New("the visual memory has no rounds")
	}
	for i := len(rs) - 1; i >= 0; i-- {
		if r, ok := l.readable(rs[i]); ok {
			return rs[i], r, nil
		}
	}
	return 0, VMCRound{}, errors.New("none of the visual memory's rounds can be read")
}

// AllRounds are every finished round's entry, in order (one that can't be read is left out, with a note).
func (l *VMCLedger) AllRounds() ([]VMCRound, error) {
	var out []VMCRound
	for _, n := range l.Rounds() {
		if r, ok := l.readable(n); ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// kept is the newest round the ratchet kept: what the next round is compared with.
func (l *VMCLedger) kept() (int, error) {
	rs := l.Rounds()
	for i := len(rs) - 1; i >= 0; i-- {
		if r, ok := l.readable(rs[i]); ok && !r.Rejected {
			return rs[i], nil
		}
	}
	return 0, errors.New("the visual memory has no round to compare with")
}

func (l *VMCLedger) RoundDir(n int) string {
	return filepath.Join(l.Dir, "rounds", fmt.Sprintf("%04d", n))
}
func (l *VMCLedger) StateDir(n int) string   { return filepath.Join(l.RoundDir(n), "state") }
func (l *VMCLedger) ViewsDir(n int) string   { return filepath.Join(l.RoundDir(n), "views") }
func (l *VMCLedger) ChangesDir(n int) string { return filepath.Join(l.RoundDir(n), "changes") }
func (l *VMCLedger) FactsPath(n int) string  { return filepath.Join(l.RoundDir(n), "facts.json") }

// ViewPath is a round's picture of a view in a pass: rounds/NNNN/views/<view>.<pass>.png. A name that isn't
// plain is made plain first, so no name, however it came, makes a path outside the round's folder.
func (l *VMCLedger) ViewPath(n int, view, pass string) string {
	return filepath.Join(l.ViewsDir(n), vmcFileName(view)+"."+vmcFileName(pass)+".png")
}

// vmcFileName is a view's or a pass's name as part of a file's name: itself when it's plain (vmcCheckRig
// lets no other into a rig), else made plain.
func vmcFileName(name string) string {
	if vmcPlainNameRe.MatchString(name) {
		return name
	}
	return vmcPlainName(name)
}

// TargetPath is a target's picture, OutlinePath its outline: a file Chimera pinned in targets/ ("" when the
// target names none, or names something else, which isn't read).
func (l *VMCLedger) TargetPath(t VMCTarget) string { return vmcTargetFile(l.Dir, t.Image) }
func (l *VMCLedger) OutlinePath(t VMCTarget) string {
	if t.Outline == "" {
		return ""
	}
	return vmcTargetFile(l.Dir, t.Outline)
}

// vmcTargetFile is a pinned picture's file: rel has to be targets/<plain name> ("" otherwise).
func vmcTargetFile(ledger, rel string) string {
	if !vmcTargetRelRe.MatchString(rel) {
		return ""
	}
	return filepath.Join(ledger, filepath.FromSlash(rel))
}

// TargetFor is a view's target, if it has one.
func (l *VMCLedger) TargetFor(view string) (VMCTarget, bool) {
	for _, t := range l.Rig.Targets {
		if t.View == view {
			return t, true
		}
	}
	return VMCTarget{}, false
}

// BriefPath is brief.md.
func (l *VMCLedger) BriefPath() string { return filepath.Join(l.Dir, "brief.md") }

// BriefPicture is the brief's picture i, from 1: brief-1.png.
func (l *VMCLedger) BriefPicture(i int) string {
	return filepath.Join(l.Dir, fmt.Sprintf("brief-%d.png", i))
}

// LedgerMDPath is ledger.md, the history for a person.
func (l *VMCLedger) LedgerMDPath() string { return filepath.Join(l.Dir, "ledger.md") }

// MarkupPath is a round's markup over a view: rounds/NNNN/markup/<view>.png.
func (l *VMCLedger) MarkupPath(n int, view string) string {
	return filepath.Join(l.RoundDir(n), "markup", vmcFileName(view)+".png")
}

func (l *VMCLedger) hasView(name string) bool {
	return slices.ContainsFunc(l.Rig.Views, func(v VMCView) bool { return v.Name == name })
}

// Budget is whom the brief is made for: the rig's, else vmcDefaultBudget.
func (l *VMCLedger) Budget() VMCBudget {
	if l.Rig.Budget != nil {
		return *l.Rig.Budget
	}
	return vmcDefaultBudget
}

// ---------- writing ----------

// SaveRound writes round r's entry.json (its folder made if need be).
func (l *VMCLedger) SaveRound(r VMCRound) error {
	return vmcWriteJSON(filepath.Join(l.RoundDir(r.N), "entry.json"), r)
}

// SaveSettled writes settled.json.
func (l *VMCLedger) SaveSettled() error {
	return l.saveSettledTo(filepath.Join(l.Dir, "settled.json"))
}

func (l *VMCLedger) saveSettledTo(p string) error {
	s := l.Settled
	if s.Settled == nil {
		s.Settled = []VMCSettled{}
	}
	if s.Candidates == nil {
		s.Candidates = []VMCCandidate{}
	}
	return vmcWriteJSON(p, s)
}

// SaveRig writes vmc.json.
func (l *VMCLedger) SaveRig() error {
	rig := l.Rig
	if rig.Views == nil {
		rig.Views = []VMCView{}
	}
	if rig.Passes == nil {
		rig.Passes = []string{}
	}
	return vmcWriteJSON(filepath.Join(l.Dir, "vmc.json"), rig)
}

// Lock takes the ledger's lock (vmcLock), for a writer outside this file. The ledger's own writers take it
// themselves.
func (l *VMCLedger) Lock(ctx context.Context) (unlock func(), err error) {
	return vmcLock(ctx, l.Dir)
}

// ---------- a snap ----------

// Snap keeps, renders and measures the subject as it is now: a round, compared with the last round the
// ratchet kept, settled, written, and the brief and ledger.md rebuilt. When nothing changed since the last
// round and nothing new was asked, it makes no round and gives that one back (Fresh false), unless
// opts.Force. A snap that fails makes no round.
func (l *VMCLedger) Snap(ctx context.Context, opts VMCSnapOpts) (VMCRound, error) {
	unlock, err := vmcLock(ctx, l.Dir)
	if err != nil {
		return VMCRound{}, err
	}
	defer unlock()
	vmcHook("locked")
	vmcSweepRunFolders()
	if err := l.load(true); err != nil {
		return VMCRound{}, err
	}
	l.dropLeftovers()
	lastN, last, err := l.Last()
	if err != nil {
		return VMCRound{}, err
	}
	baseN, err := l.kept()
	if err != nil {
		return VMCRound{}, err
	}
	r, err := vmcRendererFor(l.Rig.Kind)
	if err != nil {
		return VMCRound{}, err
	}
	asked, err := vmcCleanAsked(opts.Asked)
	if err != nil {
		return VMCRound{}, err
	}
	markups, err := l.readMarkups(opts.Markups)
	if err != nil {
		return VMCRound{}, err
	}
	// What this snap renders with: the rig, with the Blender the person names for it in place of the one the
	// visual memory names (theirs to choose, so trusted: vmcBlenderFor), and its grid holding out round 0's
	// backdrops (gridFrame).
	rig := l.Rig
	rig.Grid = l.gridFrame()
	var blenderNote string
	if opts.Blender != "" && rig.Kind != "page" && rig.Kind != "picture" {
		p, err := vmcBlenderProgram(opts.Blender)
		if err != nil {
			return VMCRound{}, err
		}
		vmcGiveBlender(p)
		if vmcRealFile(p) != vmcRealFile(rig.Blender) {
			v := blenderVersionOf(p)
			blenderNote = fmt.Sprintf("Rendered with the Blender given for this snap, %s (%s), not the one this visual memory names, %s: the pictures may differ a little from earlier rounds'.",
				vmcShown(p), vmcOr(v, "version unknown"), vmcShown(vmcOr(rig.Blender, "none")))
		}
		rig.Blender, rig.BlenderVersion, rig.loaded = p, "", false
	}

	// What's kept of the subject, summed where it is first: when nothing changed and nothing new was asked,
	// no round is made and nothing is copied.
	planner, _ := r.(vmcPlanner)
	var plan vmcKeepPlan
	var sums map[string]vmcFileSum
	sum := ""
	if planner != nil {
		if plan, err = planner.Plan(ctx, l.Project, rig); err == nil {
			sum, sums, err = vmcPlanSum(ctx, plan)
		}
		if err != nil {
			return VMCRound{}, fmt.Errorf("couldn't keep %s: %w", l.Rig.Subject, err)
		}
		if !opts.Force && sum == last.StateSum && !l.askedNew(asked, markups, lastN, last) {
			vmcHook("kept")
			last.Broken = vmcStillSettled(last.Broken, l.Settled.Settled)
			return last, nil
		}
	}

	n := lastN + 1
	rd := l.RoundDir(n)
	if err := os.RemoveAll(rd); err != nil {
		return VMCRound{}, err
	}
	finished := false
	defer func() {
		if !finished {
			os.RemoveAll(rd) // no round: a failed or needless one leaves nothing behind
		}
	}()
	for _, d := range []string{l.StateDir(n), l.ViewsDir(n)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return VMCRound{}, err
		}
	}
	var keptFiles map[string]vmcFileSum
	if planner != nil {
		// A file that's the same bytes as one the last round or the one compared with kept is linked to it,
		// not copied: rounds of a page or a script share what didn't change.
		sum, keptFiles, err = vmcKeepPlanned(ctx, plan, sum, sums, l.StateDir(n), l.linkSources(lastN, baseN))
	} else {
		sum, err = r.Keep(ctx, l.Project, rig, l.StateDir(n))
	}
	if err != nil {
		return VMCRound{}, fmt.Errorf("couldn't keep %s: %w", l.Rig.Subject, err)
	}
	vmcHook("kept")
	if planner == nil && !opts.Force && sum == last.StateSum && !l.askedNew(asked, markups, lastN, last) {
		last.Broken = vmcStillSettled(last.Broken, l.Settled.Settled)
		return last, nil
	}
	facts, err := r.Render(ctx, l.StateDir(n), rig, l.ViewsDir(n))
	if err != nil {
		return VMCRound{}, fmt.Errorf("couldn't render %s: %w", l.Rig.Subject, err)
	}
	facts = vmcFactsDefaults(facts, l.Rig.Kind).holding(l.held) // compared and settled holding round 0's backdrops out
	if err := vmcWriteJSON(l.FactsPath(n), facts); err != nil {
		return VMCRound{}, err
	}
	if keptFiles != nil {
		if err := vmcWriteJSON(filepath.Join(rd, "kept.json"), vmcKeptRecord{Files: keptFiles}); err != nil {
			return VMCRound{}, err
		}
	}
	vmcHook("rendered")

	round := VMCRound{N: n, At: time.Now().UTC().Truncate(time.Millisecond), StateSum: sum, Base: baseN, Note: opts.Note}
	round.Notes = append(round.Notes, l.notes...) // what reading the visual memory found and went round
	if blenderNote != "" {
		round.Notes = append(round.Notes, blenderNote)
	}
	base, err := l.Facts(baseN)
	if err != nil {
		round.Notes = append(round.Notes, fmt.Sprintf("Round %d's facts couldn't be read, so nothing was compared with it.", baseN))
	}

	// What was asked, as parts: the parts named, the parts the words name, the parts under the markup.
	views := make([]string, 0, len(markups))
	for v := range markups {
		views = append(views, v)
	}
	sort.Strings(views)
	byWords, byMarkup := false, false
	given := len(asked.Parts) > 0
	var kept []string
	if asked.Words != "" {
		req := vmcCmpReadRoundRequest(asked.Words, base, facts)
		for _, p := range req.asked {
			byWords = true
			asked.Parts = vmcAddName(asked.Parts, p)
		}
		kept = req.kept
	}
	for _, v := range views {
		p := l.MarkupPath(n, v)
		if err := vmcWritePNG(p, markups[v]); err != nil {
			return VMCRound{}, err
		}
		asked.Markup = append(asked.Markup, "markup/"+v+".png")
		ids := base.Views[v].IDs
		under := "" // brief-2 is still the one the person saw (the brief is rebuilt after): drawn over it, its own red isn't theirs
		if v == l.Rig.Main && fileExists(l.BriefPicture(2)) {
			under = l.BriefPicture(2)
		}
		if idsPNG := l.ViewPath(baseN, v, "ids"); len(ids) > 0 && fileExists(idsPNG) {
			for _, part := range vmcMarkupPartsOver(p, under, idsPNG, ids) {
				byMarkup = true
				asked.Parts = vmcAddName(asked.Parts, part)
			}
		}
	}
	if asked.By == "" {
		switch {
		case byMarkup:
			asked.By = "markup"
		case given:
			asked.By = "hand"
		case byWords:
			asked.By = "words"
		}
	}
	// What the words keep or praise, unless the request asked about it too (by name or by markup).
	asked.Kept = vmcKeptOnly(append(asked.Kept, kept...), asked.Parts)
	round.Asked = asked

	changes, regions, err := vmcCompare(base, facts, l.ViewsDir(baseN), l.ViewsDir(n), l.Rig, l.ChangesDir(n))
	if err != nil {
		// vmcCompare's error is whole sentences about what one view couldn't compare ("The picture view is 683 ×
		// 1024 pixels now…"), and its changes and regions are good either way: kept as it is, so the brief
		// doesn't read it as a round nothing could be measured in.
		round.Notes = append(round.Notes, err.Error())
	}
	// A part renamed this round was asked about under either name (asked.Parts comes from both rounds' names).
	renamedFrom := map[string]string{}
	for _, c := range changes {
		if c.Kind == "renamed" {
			renamedFrom[c.Part] = strings.TrimPrefix(c.Words, "renamed from ")
		}
	}
	for i := range changes {
		if slices.Contains(asked.Parts, changes[i].Part) || slices.Contains(asked.Parts, renamedFrom[changes[i].Part]) {
			changes[i].Asked = true
		}
	}
	round.Changes, round.Regions = changes, regions
	l.vmcCubesForRound(&round, base, facts)
	score, scoreNotes := vmcScoreNotes(l.Rig, l.Dir, l.ViewsDir(n))
	round.Score, round.ScoredWith = score, vmcScoredWith(score, l.vmcTargetSums())
	round.Notes = append(round.Notes, scoreNotes...)

	before := vmcCloneSettled(l.Settled)
	l.Settled.Prev = &base
	vmcSettleFor(&l.Settled, &round, facts)
	l.Settled.Prev = nil
	if opts.Note != "" {
		round.Claims = vmcClaims(opts.Note, facts.Parts, round.Changes)
	}
	ratchet := opts.Ratchet
	if opts.RatchetNow != nil {
		ratchet = opts.RatchetNow() // as it is now, not as it was when the snap began
	}
	if ratchet {
		earlier, err := l.AllRounds()
		if err != nil {
			return VMCRound{}, err
		}
		vmcRatchetFor(earlier, &round)
		if round.Rejected {
			l.Settled = before // a round that isn't kept settles nothing
		}
	}
	l.Settled.Round = n
	// What the renderer couldn't do, said in the round (facts.json alone was read by nobody), after what the
	// round itself says (the brief shows a round's first notes): once, so a note the round compared with had
	// too (Blender's every round) isn't said again.
	for _, note := range facts.Notes {
		if !slices.Contains(base.Notes, note) {
			round.Notes = append(round.Notes, note)
		}
	}

	// The round's own copy of settled.json, then its entry (the round is finished once that's written), then
	// settled.json: a snap stopped in between leaves a settled.json put back from the round's copy.
	if err := l.saveSettledTo(filepath.Join(rd, "settled.json")); err != nil {
		return VMCRound{}, err
	}
	if err := l.SaveRound(round); err != nil {
		return VMCRound{}, err
	}
	finished = true
	if err := l.SaveSettled(); err != nil {
		round.Notes = append(round.Notes, "settled.json couldn't be written: "+err.Error())
		_ = l.SaveRound(round)
	}
	vmcHook("written")
	// Past vmcStatesKeep rounds, the states no rule keeps are let go (their pictures and records stay).
	if gone := l.pruneStates(); len(gone) > 0 {
		round.Notes = append(round.Notes, fmt.Sprintf("To keep the visual memory small, the kept copies of %s were let go (their pictures and records stay).", vmcRoundList(gone)))
		_ = l.SaveRound(round)
	}
	if notes := l.rebuild(); len(notes) > 0 {
		round.Notes = append(round.Notes, notes...)
		_ = l.SaveRound(round)
	}
	round.Fresh = true
	return round, nil
}

func vmcHook(stage string) {
	if vmcSnapHook != nil {
		vmcSnapHook(stage)
	}
}

// rebuild rebuilds the brief and ledger.md, and says what went wrong in words (nothing when all went well).
// The ledger is locked.
func (l *VMCLedger) rebuild() []string {
	var notes []string
	if _, err := l.Brief(l.Budget()); err != nil {
		notes = append(notes, "The brief couldn't be rebuilt: "+err.Error())
	}
	if err := l.WriteLedgerMD(); err != nil {
		notes = append(notes, "ledger.md couldn't be rebuilt: "+err.Error())
	}
	return notes
}

// dropLeftovers clears what a writer that stopped halfway left, holding the lock (no writer is using it): a
// round folder after the newest finished round (a snap stops before its entry.json, the last thing it
// writes), and temporary files at the top of the ledger's folder. A round folder without entry.json among
// the finished ones wasn't left by a snap (its entry was taken out, or it was put there by hand), and a
// finished round whose entry.json can't be read was broken by hand: each is moved aside in rounds/
// (0004.unfinished, 0005.unreadable), with a note, never deleted, and isn't a round any more.
func (l *VMCLedger) dropLeftovers() {
	rounds := filepath.Join(l.Dir, "rounds")
	if ents, err := os.ReadDir(rounds); err == nil {
		newest := -1
		for _, n := range l.Rounds() {
			newest = max(newest, n)
		}
		for _, e := range ents {
			n, ok := vmcRoundNumber(e.Name())
			if !ok || !e.IsDir() || e.Name() != filepath.Base(l.RoundDir(n)) {
				continue // not a round's folder as Chimera names them: not Chimera's to touch
			}
			entry := filepath.Join(l.RoundDir(n), "entry.json")
			switch {
			case fileExists(entry) && vmcReadJSONOK(entry):
			case fileExists(entry):
				if to, err := l.moveRoundAside(e.Name(), ".unreadable"); err == nil {
					l.note("Round %d's entry.json couldn't be read, so its folder was moved aside to rounds/%s: it isn't a round any more.", n, to)
				}
			case n > newest:
				os.RemoveAll(l.RoundDir(n))
			default:
				if to, err := l.moveRoundAside(e.Name(), ".unfinished"); err == nil {
					l.note("Round %d's folder had no entry.json (taken out, or never finished), so it was moved aside to rounds/%s: it isn't a round.", n, to)
				}
			}
		}
	}
	if ents, err := os.ReadDir(l.Dir); err == nil {
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), ".vmc-tmp-") {
				os.Remove(filepath.Join(l.Dir, e.Name()))
			}
		}
	}
}

// vmcStatesKeep is how many rounds keep every state; past it, only the states a rule keeps (pruneStates).
// vmcStatesLast is how many of the newest rounds always keep theirs.
const (
	vmcStatesKeep = 20
	vmcStatesLast = 5
)

// pruneStates lets go of old rounds' kept states (rounds/NNNN/state/, a copy of the subject: a .blend a
// round) once there are more than vmcStatesKeep rounds, all but those of round 0, the last vmcStatesLast
// rounds and the rounds they were compared with, the newest round the ratchet kept, the best round, the
// rounds something settled in or that a settlement or a fix waiting goes back to, and the rounds with the
// person's markup (the plan's decision 5). Only the states go: a round's pictures, facts and record stay, so
// the filmstrip, the history and comparisons don't change. Files linked between rounds stay with the rounds
// that keep them. The ledger is locked. Gives the rounds whose states went.
func (l *VMCLedger) pruneStates() []int {
	rs := l.Rounds()
	if len(rs) <= vmcStatesKeep {
		return nil
	}
	all, _ := l.AllRounds()
	byN := map[int]VMCRound{}
	for _, r := range all {
		byN[r.N] = r
	}
	keep := map[int]bool{0: true}
	for _, n := range rs[len(rs)-vmcStatesLast:] {
		keep[n] = true
		if r, ok := byN[n]; ok && r.Base >= 0 {
			keep[r.Base] = true
		}
	}
	if k, err := l.kept(); err == nil {
		keep[k] = true
	}
	if b := vmcBestRound(all); b >= 0 {
		keep[b] = true
	}
	for _, r := range all {
		if len(r.Settled) > 0 || len(r.Asked.Markup) > 0 {
			keep[r.N] = true
		}
	}
	for _, se := range l.Settled.Settled {
		keep[se.Since] = true
	}
	for _, c := range l.Settled.Candidates {
		keep[c.Round] = true
	}
	var gone []int
	for _, n := range rs {
		if keep[n] || !fileExists(l.StateDir(n)) {
			continue
		}
		if os.RemoveAll(l.StateDir(n)) == nil {
			os.Remove(filepath.Join(l.RoundDir(n), "kept.json"))
			gone = append(gone, n)
		}
	}
	return gone
}

// vmcRoundList is rounds in words: "round 3", "rounds 3 to 7 and 9".
func vmcRoundList(ns []int) string {
	ns = slices.Sorted(slices.Values(ns))
	var parts []string
	for i := 0; i < len(ns); {
		j := i
		for j+1 < len(ns) && ns[j+1] == ns[j]+1 {
			j++
		}
		if j > i+1 {
			parts = append(parts, fmt.Sprintf("%d to %d", ns[i], ns[j]))
		} else {
			for k := i; k <= j; k++ {
				parts = append(parts, strconv.Itoa(ns[k]))
			}
		}
		i = j + 1
	}
	if len(ns) == 1 {
		return "round " + parts[0]
	}
	return "rounds " + vmcAndList(parts, len(parts))
}

// Size is how much room the visual memory takes on disk: each file once, however many rounds link to it.
func (l *VMCLedger) Size() int64 {
	var total int64
	seen := map[[2]uint64]bool{}
	_ = filepath.WalkDir(l.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		if id, ok := vmcFileID(fi); ok {
			if seen[id] {
				return nil
			}
			seen[id] = true
		}
		total += fi.Size()
		return nil
	})
	return total
}

// moveRoundAside moves a round's folder aside within rounds/// moveRoundAside moves a round's folder aside within rounds/ under its name and suffix ("0004.unfinished",
// "-2" and on when that's taken), and gives the new name.
func (l *VMCLedger) moveRoundAside(name, suffix string) (string, error) {
	rounds := filepath.Join(l.Dir, "rounds")
	to := name + suffix
	for i := 2; fileExists(filepath.Join(rounds, to)); i++ {
		to = fmt.Sprintf("%s%s-%d", name, suffix, i)
	}
	return to, os.Rename(filepath.Join(rounds, name), filepath.Join(rounds, to))
}

// askedNew says whether a snap is asked something the last round wasn't: words other than its, a part it
// didn't have, or a markup other than its.
func (l *VMCLedger) askedNew(asked VMCAsked, markups map[string]*image.NRGBA, lastN int, last VMCRound) bool {
	if asked.Words != "" && asked.Words != last.Asked.Words {
		return true
	}
	for _, p := range asked.Parts {
		if !slices.Contains(last.Asked.Parts, p) {
			return true
		}
	}
	for v, img := range markups {
		old, err := vmcReadPNG(l.MarkupPath(lastN, v))
		if err != nil || old.Rect != img.Rect || !bytes.Equal(old.Pix, img.Pix) {
			return true
		}
	}
	return false
}

// readMarkups reads the markups a snap is given, each for a view of the rig.
func (l *VMCLedger) readMarkups(in map[string]string) (map[string]*image.NRGBA, error) {
	out := map[string]*image.NRGBA{}
	for view, p := range in {
		if !l.hasView(view) {
			return nil, fmt.Errorf("there's no view called %q to mark up (%s)", view, vmcViewNames(l.Rig.Views))
		}
		img, err := vmcDecodeAny(p)
		if err != nil {
			return nil, fmt.Errorf("the markup for %s: %w", view, err)
		}
		out[view] = img
	}
	return out, nil
}

// vmcCleanAsked is a request as kept: its words trimmed (and cut past vmcWordsMax), its parts once each.
func vmcCleanAsked(a VMCAsked) (VMCAsked, error) {
	out := VMCAsked{Words: strings.TrimSpace(a.Words), By: a.By}
	if r := []rune(out.Words); len(r) > vmcWordsMax {
		out.Words = string(r[:vmcWordsMax]) + "…"
	}
	for _, p := range a.Parts {
		out.Parts = vmcAddName(out.Parts, strings.TrimSpace(p))
	}
	out.Kept = vmcKeptOnly(a.Kept, out.Parts)
	switch out.By {
	case "", "words", "markup", "model", "hand":
	default:
		return VMCAsked{}, fmt.Errorf("asked by %q: it's words, markup, model or hand", out.By)
	}
	return out, nil
}

// vmcShown is words that came from outside Chimera's own (a part's name from Blender, a page's text, a request,
// a model's note, a path read from a record) as Chimera quotes them in the brief, ledger.md and the command's
// output: a control character is shown as its picture (a line break as ␊, an escape as ␛, a tab as ␉), a
// line or paragraph separator as ␤, and a mark that turns text round as �, so no name can start a line of
// its own ("BROKEN: …"), colour a terminal or reorder what's read. Bytes that aren't UTF-8 are � too. The
// rest is as it was: a name with none of these is itself.
func vmcShown(s string) string {
	if !strings.ContainsFunc(s, vmcUnshowable) && utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for _, r := range strings.ToValidUTF8(s, "�") {
		switch {
		case r < 0x20:
			b.WriteRune(0x2400 + r) // ␀ to ␟
		case r == 0x7f:
			b.WriteRune('␡') // ␡
		case r == 0x85 || r == 0x2028 || r == 0x2029:
			b.WriteRune('␤') // ␤
		case vmcUnshowable(r):
			b.WriteRune('�')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// vmcUnshowable says a character can't be quoted as it is: a control character (C0, DEL, C1), a line or
// paragraph separator, or a mark that changes which way text runs.
func vmcUnshowable(r rune) bool {
	switch {
	case r < 0x20 || r >= 0x7f && r < 0xa0:
		return true
	case r == 0x2028 || r == 0x2029, r == 0x061c, r == 0x200e || r == 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}

// vmcShownList is vmcShown on each of names (a new list).
func vmcShownList(names []string) []string {
	if names == nil {
		return nil
	}
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = vmcShown(n)
	}
	return out
}

// vmcAddName adds name to names once ("" is never added).
func vmcAddName(names []string, name string) []string {
	if name == "" || slices.Contains(names, name) {
		return names
	}
	return append(names, name)
}

// vmcAllParts is two rounds' parts together, each name once (the first's first): a part the request names
// may be gone from one of them.
func vmcAllParts(a, b []VMCPart) []VMCPart {
	seen := map[string]bool{}
	var out []VMCPart
	for _, p := range append(append([]VMCPart(nil), a...), b...) {
		if !seen[p.Name] {
			seen[p.Name] = true
			out = append(out, p)
		}
	}
	return out
}

func vmcCloneSettled(s VMCSettledFile) VMCSettledFile {
	var out VMCSettledFile
	b, _ := json.Marshal(s)
	_ = json.Unmarshal(b, &out)
	return out
}

// vmcFactsDefaults fills in what a renderer left out of its facts.
func vmcFactsDefaults(f VMCFacts, kind string) VMCFacts {
	if f.Version == 0 {
		f.Version = vmcVersion
	}
	if f.Kind == "" {
		f.Kind = kind
	}
	if f.Units == "" {
		f.Units = vmcUnits(kind)
	}
	if f.Parts == nil {
		f.Parts = []VMCPart{}
	}
	if f.Views == nil {
		f.Views = map[string]VMCViewFacts{}
	}
	return f
}

// ---------- settling by hand, targets and the brief (through the lock) ----------

// SettleByHand settles part by hand at the newest round the ratchet kept: its state then is the settled
// one; with key, a value instead (want, within tol). why is the person's words.
func (l *VMCLedger) SettleByHand(ctx context.Context, part, key string, want, tol float64, why string) error {
	return l.changeSettled(ctx, func(n int, cur VMCFacts) error {
		return vmcSettleHand(&l.Settled, strings.TrimSpace(part), n, cur, strings.TrimSpace(key), want, tol, strings.TrimSpace(why))
	})
}

// vmcStillSettled are the breaks whose settlement still stands. A part unsettled since the round that broke it,
// or settled again as it is now, isn't to be put back any more: the brief doesn't ask for it, nor does a snap
// that gives that round back. (The round's own record keeps what it broke.)
func vmcStillSettled(broken []VMCBroken, settled []VMCSettled) []VMCBroken {
	var out []VMCBroken
	for _, b := range broken {
		if slices.ContainsFunc(settled, func(s VMCSettled) bool { return s.Part == b.Part && s.Since == b.Since }) {
			out = append(out, b)
		}
	}
	return out
}

// Unsettle takes part's settlements away.
func (l *VMCLedger) Unsettle(ctx context.Context, part string) error {
	return l.changeSettled(ctx, func(int, VMCFacts) error {
		return vmcUnsettleHand(&l.Settled, strings.TrimSpace(part))
	})
}

func (l *VMCLedger) changeSettled(ctx context.Context, change func(n int, cur VMCFacts) error) error {
	unlock, err := vmcLock(ctx, l.Dir)
	if err != nil {
		return err
	}
	defer unlock()
	if err := l.load(true); err != nil {
		return err
	}
	// The newest round the ratchet kept, not the newest round: a rejected round's state was thrown away (a
	// chat puts the subject back to the kept one), and settled.json only follows kept rounds.
	n, err := l.kept()
	if err != nil {
		return err
	}
	cur, err := l.Facts(n)
	if err != nil {
		return err
	}
	if err := change(n, cur); err != nil {
		return err
	}
	if err := l.SaveSettled(); err != nil {
		return err
	}
	l.rebuild()
	return nil
}

// AddTarget pins a target for a view: image (and outline, a mask where white is the thing) are pictures
// anywhere, absolute or relative to the project, copied into targets/. A view's target replaces the one
// it had.
func (l *VMCLedger) AddTarget(ctx context.Context, view, image, outline, note string) error {
	unlock, err := vmcLock(ctx, l.Dir)
	if err != nil {
		return err
	}
	defer unlock()
	if err := l.load(true); err != nil {
		return err
	}
	t, err := l.pinTarget(VMCTarget{View: view, Image: image, Outline: outline, Note: note})
	if err != nil {
		return err
	}
	l.Rig.Targets = vmcWithTarget(l.Rig.Targets, t)
	if err := l.SaveRig(); err != nil {
		return err
	}
	l.rescore()
	l.rebuild()
	return nil
}

// rescore scores every round again against the targets as they are now: once a target is pinned for another
// view, or replaced, the earlier rounds' scores were against something else, and the ratchet compared a
// round's two views with the best round's one, or a harder photo with an easier one, and kept nothing. Each
// round keeps its flags (whether it was kept, and why) as they were. The ledger is locked.
func (l *VMCLedger) rescore() {
	sums := l.vmcTargetSums()
	for _, n := range l.Rounds() {
		r, err := l.Round(n)
		if err != nil {
			continue
		}
		score, _ := vmcScoreNotes(l.Rig, l.Dir, l.ViewsDir(n))
		r.Score, r.ScoredWith = score, vmcScoredWith(score, sums)
		_ = l.SaveRound(r)
	}
}

// vmcTargetSums is each view's target as a sum of its picture and its outline: what a score is measured
// against.
func (l *VMCLedger) vmcTargetSums() map[string]string {
	out := map[string]string{}
	for _, t := range l.Rig.Targets {
		h := sha256.New()
		for _, p := range []string{t.Image, t.Outline} {
			if p != "" {
				if f := vmcTargetFile(l.Dir, p); f == "" {
					h.Write([]byte("not pinned " + p))
				} else if b, err := os.ReadFile(f); err == nil {
					h.Write(b)
				} else {
					h.Write([]byte("missing " + p))
				}
			}
			h.Write([]byte{0})
		}
		out[t.View] = hex.EncodeToString(h.Sum(nil))[:16]
	}
	return out
}

// vmcScoredWith is, for each view a round has a score for, the target it was measured against.
func vmcScoredWith(score map[string]float64, sums map[string]string) map[string]string {
	out := map[string]string{}
	for v := range score {
		if sum, ok := sums[v]; ok {
			out[v] = sum
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// vmcKeptOnly is the parts kept (once each) that weren't asked about.
func vmcKeptOnly(kept, asked []string) []string {
	var out []string
	for _, p := range kept {
		if p = strings.TrimSpace(p); !slices.Contains(asked, p) {
			out = vmcAddName(out, p)
		}
	}
	return out
}

// RebuildBrief rebuilds the brief and ledger.md and gives the brief. A budget given becomes the ledger's
// (later snaps make the brief for it too).
func (l *VMCLedger) RebuildBrief(ctx context.Context, budget *VMCBudget) (VMCBriefOut, error) {
	unlock, err := vmcLock(ctx, l.Dir)
	if err != nil {
		return VMCBriefOut{}, err
	}
	defer unlock()
	if err := l.load(true); err != nil {
		return VMCBriefOut{}, err
	}
	if budget != nil {
		b := *budget
		l.Rig.Budget = &b
		if err := l.SaveRig(); err != nil {
			return VMCBriefOut{}, err
		}
	}
	out, err := l.Brief(l.Budget())
	if err != nil {
		return VMCBriefOut{}, err
	}
	if err := l.WriteLedgerMD(); err != nil {
		return out, err
	}
	return out, nil
}

// pinTarget copies a target's picture (and outline) into targets/ under plain names: the same bytes there
// already are that file; another file of that name gets "-2" and so on. The ledger is locked.
func (l *VMCLedger) pinTarget(t VMCTarget) (VMCTarget, error) {
	if !l.hasView(t.View) {
		return VMCTarget{}, fmt.Errorf("there's no view called %q for a target (%s)", t.View, vmcViewNames(l.Rig.Views))
	}
	pin := func(src, what string) (string, error) {
		if !filepath.IsAbs(src) {
			src = filepath.Join(l.Project, src)
		}
		st, err := os.Stat(src)
		if err != nil || !st.Mode().IsRegular() {
			return "", fmt.Errorf("there's no %s picture at %s", what, src)
		}
		// Read every round (scored, and drawn in the brief): one bigger than the biggest view would cost a
		// shrinking by sips each time (a 30,000 × 30,000 PNG of 100 KB: 2 s and 1 GB), so it isn't pinned.
		if w, h, ok := vmcPictureSize(src); ok && w*h > vmcPixMax {
			return "", fmt.Errorf("the %s picture: %w", what, vmcTooBig(filepath.Base(src), w, h))
		}
		if _, err := vmcDecodeAny(src); err != nil {
			return "", fmt.Errorf("the %s picture: %w", what, err)
		}
		name, err := vmcFreeName(filepath.Join(l.Dir, "targets"), src)
		if err != nil {
			return "", err
		}
		dst := filepath.Join(l.Dir, "targets", name)
		if !fileExists(dst) {
			if err := vmcCopyFile(src, dst); err != nil {
				return "", err
			}
		}
		return "targets/" + name, nil
	}
	out := VMCTarget{View: t.View, Note: strings.TrimSpace(t.Note)}
	var err error
	if out.Image, err = pin(t.Image, "target"); err != nil {
		return VMCTarget{}, err
	}
	if t.Outline != "" {
		if out.Outline, err = pin(t.Outline, "outline"); err != nil {
			return VMCTarget{}, err
		}
	}
	return out, nil
}

// vmcFreeName is a plain name in dir for a copy of src: src's own made plain, or, when dir has another file
// of that name, with "-2", "-3"… (a file there with the same bytes is that name).
func vmcFreeName(dir, src string) (string, error) {
	base := vmcPlainName(filepath.Base(src))
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; i < 1000; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		p := filepath.Join(dir, name)
		if !fileExists(p) || vmcSameBytes(p, src) {
			return name, nil
		}
	}
	return "", fmt.Errorf("too many files called %s", base)
}

func vmcSameBytes(a, b string) bool {
	x, err1 := os.ReadFile(a)
	y, err2 := os.ReadFile(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

// vmcWithTarget is targets with t in place of its view's target.
func vmcWithTarget(targets []VMCTarget, t VMCTarget) []VMCTarget {
	out := slices.DeleteFunc(slices.Clone(targets), func(o VMCTarget) bool { return o.View == t.View })
	return append(out, t)
}

// ---------- the rig ----------

var vmcPlainNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$`)

// vmcCheckRig checks a rig after its renderer's Setup: views with plain names (they name files), once
// each even ignoring case (Front and front are one file on a Mac or a PC), sides of at most vmcSizeMax, a
// main view among them, and passes it knows, each once, clay always among them (the comparison, the
// brief and the changes drawn over a view all read the clay pass).
func vmcCheckRig(rig *VMCRig) error {
	if len(rig.Views) == 0 {
		return errors.New("the renderer found no views")
	}
	seen := map[string]string{} // a name in lower case to the view's own
	for _, v := range rig.Views {
		switch {
		case !vmcPlainNameRe.MatchString(v.Name):
			return fmt.Errorf("a view's name has to be plain (letters, digits, dots, dashes and underscores), not %q", v.Name)
		case seen[strings.ToLower(v.Name)] != "":
			return fmt.Errorf("there are two views called %s and %s (their pictures would be one file)", seen[strings.ToLower(v.Name)], v.Name)
		case v.Width < 0 || v.Height < 0:
			return fmt.Errorf("view %s has a size below zero", v.Name)
		case v.Width > vmcSizeMax || v.Height > vmcSizeMax:
			return fmt.Errorf("view %s is %d × %d pixels: a view's sides can be at most %d", v.Name, v.Width, v.Height, vmcSizeMax)
		case len(v.Shift) != 0 && (len(v.Shift) != 2 || !vmcFinite(v.Shift[0]) || !vmcFinite(v.Shift[1])):
			return fmt.Errorf("view %s's lens shift has to be two numbers, not %v", v.Name, v.Shift)
		}
		seen[strings.ToLower(v.Name)] = v.Name
	}
	if rig.Main == "" {
		rig.Main = rig.Views[0].Name
	} else if !slices.ContainsFunc(rig.Views, func(v VMCView) bool { return v.Name == rig.Main }) {
		return fmt.Errorf("there's no view called %q to lead with (%s)", rig.Main, vmcViewNames(rig.Views))
	}
	if err := vmcCheckGridFrame(rig.Grid, rig.Kind); err != nil {
		return err
	}
	if len(rig.Passes) == 0 {
		rig.Passes = vmcDefaultPasses(rig.Kind)
	}
	passes := []string{"clay"}
	for _, p := range rig.Passes {
		if !slices.Contains(vmcPasses, p) {
			return fmt.Errorf("there's no pass called %q (%s)", p, strings.Join(vmcPasses, ", "))
		}
		passes = vmcAddName(passes, p)
	}
	rig.Passes = passes
	return nil
}

// vmcFinite says x is a number JSON can hold (not NaN or an infinity).
func vmcFinite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

func vmcViewNames(views []VMCView) string {
	var names []string
	for _, v := range views {
		names = append(names, v.Name)
	}
	if len(names) == 0 {
		return "it has none"
	}
	return "it has " + strings.Join(names, ", ")
}

// vmcPlainName is a name safe as a file's: letters, digits, dots, dashes and underscores (anything else
// a dash), starting with a letter or digit ("file" when nothing plain is left of it: "写真.png" is
// file.png), not ending with a dot, at most 80 characters with the extension kept.
func vmcPlainName(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range s {
		ok := r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-')
		if ok {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	plain := b.String()
	ext := path.Ext(plain)
	stem := strings.TrimSuffix(plain, ext)
	if stem == "" { // a dotfile (".hidden"): its name is all extension
		stem, ext = ext, ""
	}
	if ext == "." {
		ext = "" // "name." (Windows drops a name's last dot)
	}
	stem = strings.Trim(stem, ".-_")
	if stem == "" {
		stem = "file"
	}
	if len(stem)+len(ext) > 80 {
		if len(ext) > 12 {
			stem, ext = stem+ext, ""
		}
		stem = strings.TrimRight(stem[:80-len(ext)], ".-_")
	}
	return stem + ext // "Photo 014 (front).jpg" is Photo-014-front.jpg
}

// vmcBlenderProgram is the Blender program a path given names: an app on a Mac ("/Applications/Blender
// 3.app", what a person types) is the program inside it (Contents/MacOS/Blender), as findBlender gives it;
// another folder isn't one.
func vmcBlenderProgram(p string) (string, error) {
	st, err := os.Stat(p)
	if err != nil {
		return "", fmt.Errorf("there's no Blender at %s", p)
	}
	if !st.IsDir() {
		return p, nil
	}
	if inside := filepath.Join(p, "Contents", "MacOS", "Blender"); strings.HasSuffix(filepath.Clean(p), ".app") && fileExists(inside) {
		return inside, nil
	}
	return "", fmt.Errorf("%s is a folder, not the Blender program", p)
}

// vmcFindBlender is the Blender a new ledger records, and its version ("5.2.2"; "" when it doesn't say):
// CHIMERA_TEST_BLENDER when set (a test's stand-in), else the one Chimera finds (findBlender).
func vmcFindBlender() (string, string) {
	if p := os.Getenv("CHIMERA_TEST_BLENDER"); p != "" {
		return p, blenderVersionOf(p)
	}
	p, v := findBlender()
	v = strings.TrimPrefix(v, "Blender")
	return p, strings.TrimSpace(v)
}

// ---------- paths ----------

// vmcProjectDir is a project folder, absolute, its links resolved.
func vmcProjectDir(project string) (string, error) {
	if strings.TrimSpace(project) == "" {
		return "", errors.New("which project folder?")
	}
	abs, err := filepath.Abs(project)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("there's no project folder at %s", project)
	}
	if st, err := os.Stat(real); err != nil || !st.IsDir() {
		return "", fmt.Errorf("%s isn't a folder", project)
	}
	return real, nil
}

// vmcLedgerDir is the ledger's folder: dir, relative to the project when it isn't absolute, or the
// project's .vmc.
func vmcLedgerDir(proj, dir string) string {
	switch {
	case strings.TrimSpace(dir) == "":
		return filepath.Join(proj, ".vmc")
	case filepath.IsAbs(dir):
		return filepath.Clean(dir)
	}
	return filepath.Join(proj, dir)
}

// vmcSubject is a subject's path as the rig keeps it (with slashes, cleaned) and as a full path, checked
// by vmcSafeRel.
func vmcSubject(proj, subject string) (rel, full string, err error) {
	if strings.TrimSpace(subject) == "" {
		return "", "", errors.New("which file is the subject?")
	}
	full, err = vmcSafeRel(proj, subject)
	if err != nil {
		return "", "", err
	}
	if st, err := os.Stat(full); err != nil || !st.Mode().IsRegular() {
		return "", "", fmt.Errorf("the subject %s isn't a file", subject)
	}
	rel = path.Clean(strings.ReplaceAll(strings.TrimSpace(subject), "\\", "/"))
	return rel, full, nil
}

// vmcSafeRel is rel, a path relative to the project, as a full path inside it (its links resolved). It's
// refused when it's empty or absolute, climbs out with "..", names something hidden (a part starting with
// "."), doesn't exist, or reaches outside the project, or into something hidden, through a link.
func vmcSafeRel(project, rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	slash := strings.ReplaceAll(rel, "\\", "/")
	if rel == "" {
		return "", errors.New("no path was given")
	}
	if filepath.IsAbs(rel) || strings.HasPrefix(slash, "/") || filepath.VolumeName(rel) != "" {
		return "", fmt.Errorf("%s isn't a path in the project: it has to be relative to the project", rel)
	}
	var parts []string
	for _, seg := range strings.Split(slash, "/") {
		switch {
		case seg == "" || seg == ".":
			continue
		case seg == "..":
			return "", fmt.Errorf("%s leaves the project", rel)
		case strings.HasPrefix(seg, "."):
			return "", fmt.Errorf("%s is hidden", rel)
		}
		parts = append(parts, seg)
	}
	if len(parts) == 0 {
		return "", errors.New("no path was given")
	}
	root, err := filepath.EvalSymlinks(project)
	if err != nil {
		return "", fmt.Errorf("there's no project folder at %s", project)
	}
	real, err := filepath.EvalSymlinks(filepath.Join(append([]string{root}, parts...)...))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("there's no %s in the project", rel)
		}
		return "", err
	}
	if !vmcInside(root, real) {
		return "", fmt.Errorf("%s leads out of the project (through a link)", rel)
	}
	if r, err := filepath.Rel(root, real); err == nil {
		for _, seg := range strings.Split(filepath.ToSlash(r), "/") {
			if strings.HasPrefix(seg, ".") && seg != "." {
				return "", fmt.Errorf("%s leads to something hidden (through a link)", rel)
			}
		}
	}
	return real, nil
}

// vmcInside says whether p is root or inside it (both cleaned, absolute).
func vmcInside(root, p string) bool {
	return p == root || strings.HasPrefix(p, root+string(filepath.Separator))
}

// ---------- the ledger's folder ----------

// vmcChatFile is the file a chat keeps in the ledger it owns (vmc_chat.go: which chat, what each round put
// back): the ledger's own, never foreign to it, and never cleared, moved aside or let go by itself.
const vmcChatFile = "chat.json"

// vmcLedgerFile says whether name is one a ledger keeps at the top of its folder.
func vmcLedgerFile(name string) bool {
	switch name {
	case "vmc.json", "settled.json", "settled.json.unreadable", "targets", "rounds", "brief.md", "ledger.md", "filmstrip.png", "lock", ".DS_Store", vmcInitMarker, vmcChatFile:
		return true
	}
	if strings.HasPrefix(name, ".vmc-tmp-") || strings.HasPrefix(name, vmcUnfinishedPrefix) {
		return true
	}
	if strings.HasPrefix(name, "brief-") && strings.HasSuffix(name, ".png") {
		return true
	}
	return false
}

// vmcClearLedger removes what an init that failed wrote in its folder, holding the lock: the folder held
// nothing else (vmcCanStart took it, and what an earlier init left was moved aside first), so what's left
// is its own, all but the lock and what was moved aside.
func vmcClearLedger(dir string) {
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if name := e.Name(); !vmcKeptInPlace(name) && vmcLedgerFile(name) {
			os.RemoveAll(filepath.Join(dir, name))
		}
	}
}

// vmcRemoveIfOnlyLock takes away what a failed init left when that's nothing but its lock (and Finder's
// .DS_Store): the folder, when the init made it, else the lock, so the folder is as it was.
func vmcRemoveIfOnlyLock(dir string, folder bool) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.Name() != "lock" && e.Name() != ".DS_Store" {
			return
		}
	}
	if folder {
		os.RemoveAll(dir)
	} else {
		os.Remove(filepath.Join(dir, "lock"))
	}
}

// ---------- the lock ----------

// vmcLock takes the lock of a ledger's folder: one writer at a time, across processes. It waits while
// another writer holds it, as long as ctx allows and at most vmcLockWait, then gives up naming that writer.
// The lock is the kernel's, so a writer that crashed or was killed holds nothing. unlock lets it go (the
// file "lock" stays: removing it would let two writers lock two different files).
func vmcLock(ctx context.Context, dir string) (unlock func(), err error) {
	p := filepath.Join(dir, "lock")
	deadline := time.Now().Add(vmcLockWait)
	for {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			// A folder taken away at this very moment: macOS answers "invalid argument" about half the time.
			if _, e := os.Stat(dir); errors.Is(err, fs.ErrNotExist) || errors.Is(e, fs.ErrNotExist) {
				err = errVMCGone
			}
			return nil, fmt.Errorf("couldn't open the visual memory's lock: %w", err)
		}
		got, err := vmcTryLockFile(f)
		if err != nil {
			f.Close()
			return nil, fmt.Errorf("couldn't lock the visual memory: %w", err)
		}
		if got {
			// The file may have been removed (a ledger moved aside or started again) between opening and
			// locking it: a lock on a file no longer at that path guards nothing.
			held, e1 := f.Stat()
			there, e2 := os.Stat(p)
			if e1 == nil && e2 == nil && os.SameFile(held, there) {
				_ = f.Truncate(0)
				_, _ = f.WriteAt([]byte(fmt.Sprintf("%d %s\n", os.Getpid(), time.Now().Format(time.RFC3339))), 0)
				return func() {
					vmcUnlockFile(f)
					f.Close()
				}, nil
			}
			vmcUnlockFile(f)
			f.Close()
			continue
		}
		f.Close()
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("another snap of this visual memory is still running%s; try again once it's done", vmcLockHolder(p))
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("stopped waiting for another snap of this visual memory%s: %w", vmcLockHolder(p), ctx.Err())
		case <-time.After(vmcLockPoll):
		}
	}
}

// errVMCGone is a ledger's folder gone while a writer waited for its lock: moved aside (StartVMCAgain), or
// taken back by an init that failed (InitVMC then starts again).
var errVMCGone = errors.New("its folder went away")

// vmcLockHolder says who holds a lock, as its holder wrote it (" (process 123, since 23:41:07)").
func vmcLockHolder(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	pid, when, ok := strings.Cut(strings.TrimSpace(string(b)), " ")
	if !ok {
		return ""
	}
	if t, err := time.Parse(time.RFC3339, when); err == nil {
		return fmt.Sprintf(" (process %s, since %s)", pid, t.Local().Format("15:04:05"))
	}
	return " (process " + pid + ")"
}

// ---------- folders of one run ----------

// vmcTempDir is a throwaway folder of this process's (a Blender run's, a page's look, a picture read through
// sips) in the system's temporary folder, named with the process's id so one a crash left behind can be
// told and cleared later (vmcSweepRunFolders). The caller removes it when done.
func vmcTempDir(what string) (string, error) {
	return os.MkdirTemp("", fmt.Sprintf("chimera-vmc-%d-%s-", os.Getpid(), what))
}

var (
	vmcRunFolderRe = regexp.MustCompile(`^chimera-vmc-([0-9]+)-`)
	vmcSweepOnce   sync.Once
)

// vmcSweepRunFolders clears the throwaway folders (vmcTempDir) of processes that don't run any more: a snap
// killed while Blender rendered leaves its run folder (a copy of the subject) behind, and nothing else would
// ever take it away. Once a run: a folder of a process still running is never touched.
func vmcSweepRunFolders() {
	vmcSweepOnce.Do(func() {
		tmp := os.TempDir()
		ents, err := os.ReadDir(tmp)
		if err != nil {
			return
		}
		for _, e := range ents {
			m := vmcRunFolderRe.FindStringSubmatch(e.Name())
			if m == nil || !e.IsDir() {
				continue
			}
			pid, err := strconv.Atoi(m[1])
			if err != nil || pid == os.Getpid() || !vmcProcessGone(pid) {
				continue
			}
			os.RemoveAll(filepath.Join(tmp, e.Name()))
		}
	})
}

// ---------- files written whole ----------

// vmcAtomicWrite writes data to p whole: a temporary file beside it, synced, then renamed over it. Its
// folders are made if need be. A write that fails leaves p as it was and no temporary file.
func vmcAtomicWrite(p string, data []byte) error {
	return vmcAtomicWriteWith(p, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// vmcAtomicWriteWith is vmcAtomicWrite for a writer that streams (a PNG encoder, a copy).
func vmcAtomicWriteWith(p string, write func(io.Writer) error) (err error) {
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".vmc-tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(tmp)
		}
	}()
	bw := bufio.NewWriterSize(f, 256<<10)
	if err = write(bw); err != nil {
		return err
	}
	if err = bw.Flush(); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Chmod(tmp, 0o644); err != nil {
		return err
	}
	return renameOver(tmp, p)
}

// vmcWriteJSON writes v as indented JSON, whole (vmcAtomicWrite), without escaping <, > and & (a brief's
// words read as they are).
func vmcWriteJSON(p string, v any) error {
	b, err := vmcJSONBytes(v)
	if err != nil {
		return err
	}
	return vmcAtomicWrite(p, b)
}

// vmcJSONBytes is v as vmcWriteJSON writes it.
func vmcJSONBytes(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// vmcReadJSON reads a ledger's JSON file into v (64 MB at most).
func vmcReadJSON(p string, v any) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// vmcCopyFile copies the regular file src to dst, whole.
func vmcCopyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if st, err := in.Stat(); err != nil || !st.Mode().IsRegular() {
		return fmt.Errorf("%s isn't a file", filepath.Base(src))
	}
	return vmcAtomicWriteWith(dst, func(w io.Writer) error {
		_, err := io.Copy(w, in)
		return err
	})
}

// vmcKeepFiles copies files of the project (paths relative to it, each checked by vmcSafeRel) into state/,
// laid out as in the project.
func vmcKeepFiles(project, state string, rels []string) error {
	for _, rel := range rels {
		src, err := vmcSafeRel(project, rel)
		if err != nil {
			return err
		}
		dst := filepath.Join(state, filepath.FromSlash(path.Clean(strings.ReplaceAll(rel, "\\", "/"))))
		if err := vmcCopyFile(src, dst); err != nil {
			return err
		}
	}
	return nil
}

// ---------- what a round keeps, planned before it's kept ----------

// vmcKeepFile is a file a round keeps of the subject: its place in state/ (relative, with slashes) and the
// file it's copied from, or the bytes Chimera writes itself (a note of what was left out). Sum says it
// counts in the state's sum.
type vmcKeepFile struct {
	Rel  string
	Src  string
	Data []byte
	Sum  bool
}

// vmcKeepPlan is what a renderer keeps of the subject, decided without copying anything: a snap sums the
// files where they are (vmcPlanSum) and keeps them only when that isn't the last round's sum.
type vmcKeepPlan []vmcKeepFile

// vmcPlanner is a renderer that says what it keeps before keeping it (all of Chimera's do).
type vmcPlanner interface {
	Plan(ctx context.Context, project string, rig VMCRig) (vmcKeepPlan, error)
}

// vmcFileSum is a kept file's size and SHA-256: a round's kept.json holds one for each file of its state,
// so the next round links a file that's the same bytes rather than copying it.
type vmcFileSum struct {
	Size int64  `json:"size"`
	Sum  string `json:"sha256"`
}

// vmcKeptRecord is a round's kept.json.
type vmcKeptRecord struct {
	Files map[string]vmcFileSum `json:"files"`
}

// vmcPlanFiles is a plan of files of the project (paths relative to it, each checked by vmcSafeRel), each
// counted in the sum.
func vmcPlanFiles(project string, rels []string) (vmcKeepPlan, error) {
	var plan vmcKeepPlan
	for _, rel := range rels {
		src, err := vmcSafeRel(project, rel)
		if err != nil {
			return nil, err
		}
		plan = append(plan, vmcKeepFile{Rel: path.Clean(strings.ReplaceAll(rel, "\\", "/")), Src: src, Sum: true})
	}
	return plan, nil
}

// vmcStateRel checks a path in a state as a plan or a kept.json gives it: relative, with slashes, cleaned,
// never climbing out.
func vmcStateRel(rel string) bool {
	return rel != "" && rel != "." && !path.IsAbs(rel) && path.Clean(rel) == rel && rel != ".." && !strings.HasPrefix(rel, "../") &&
		!strings.Contains(rel, "\\") && filepath.VolumeName(filepath.FromSlash(rel)) == ""
}

// vmcPlanSum is the sum the plan's state will have, read where its files are (vmcSumFiles' sum over the
// files it counts, the same as vmcStateSum of the state once kept), and each file's own size and SHA-256.
func vmcPlanSum(ctx context.Context, plan vmcKeepPlan) (string, map[string]vmcFileSum, error) {
	byRel := map[string]vmcKeepFile{}
	var counted []string
	for _, f := range plan {
		if !vmcStateRel(f.Rel) {
			return "", nil, fmt.Errorf("%q isn't a path a state can keep", f.Rel)
		}
		if _, ok := byRel[f.Rel]; ok {
			continue // once: the first says where it comes from
		}
		byRel[f.Rel] = f
		if f.Sum {
			counted = append(counted, f.Rel)
		}
	}
	sort.Strings(counted)
	sums := map[string]vmcFileSum{}
	h := sha256.New()
	one := func(rel string, f vmcKeepFile, into io.Writer) error {
		fh := sha256.New()
		w := io.Writer(fh)
		if into != nil {
			w = io.MultiWriter(into, fh)
		}
		var size int64
		if f.Src == "" {
			size = int64(len(f.Data))
			if into != nil {
				fmt.Fprintf(into, "%s\x00%d\x00", rel, size)
			}
			w.Write(f.Data)
		} else {
			in, err := os.Open(f.Src)
			if err != nil {
				return err
			}
			defer in.Close()
			st, err := in.Stat()
			if err != nil {
				return err
			}
			if !st.Mode().IsRegular() {
				return fmt.Errorf("%s isn't a file", rel)
			}
			size = st.Size()
			if into != nil {
				fmt.Fprintf(into, "%s\x00%d\x00", rel, size)
			}
			if _, err := io.Copy(w, in); err != nil {
				return err
			}
		}
		sums[rel] = vmcFileSum{Size: size, Sum: hex.EncodeToString(fh.Sum(nil))}
		return nil
	}
	for _, rel := range counted {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		if err := one(rel, byRel[rel], h); err != nil {
			return "", nil, err
		}
	}
	for rel, f := range byRel {
		if !f.Sum {
			if err := one(rel, f, nil); err != nil {
				return "", nil, err
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)), sums, nil
}

// vmcLinkFrom is an earlier round's state a new one may take files from: its folder and its kept.json.
type vmcLinkFrom struct {
	state string
	files map[string]vmcFileSum
}

// linkSources are rounds' states a new round may take files from (each round once): those with a kept.json
// that can be read, whose paths are a state's.
func (l *VMCLedger) linkSources(rounds ...int) []vmcLinkFrom {
	var out []vmcLinkFrom
	seen := map[int]bool{}
	for _, n := range rounds {
		if n < 0 || seen[n] {
			continue
		}
		seen[n] = true
		var rec vmcKeptRecord
		if vmcReadJSON(filepath.Join(l.RoundDir(n), "kept.json"), &rec) != nil || !fileExists(l.StateDir(n)) {
			continue
		}
		files := map[string]vmcFileSum{}
		for rel, fs := range rec.Files {
			if vmcStateRel(rel) {
				files[rel] = fs
			}
		}
		out = append(out, vmcLinkFrom{state: l.StateDir(n), files: files})
	}
	return out
}

// vmcKeepPlanned keeps a plan in state/: each file that's the same bytes (size and SHA-256 as planned) as a
// file an earlier round kept is linked to it (a hard link: no copy and no room taken; a state is never
// written into once kept, so the two can't part), any other copied, none synced by itself, then everything
// put down on disk at once (vmcSyncNow). Gives the state's sum (the planned one, unless a file changed while
// it was kept: then the state's own) and what each kept file is, for kept.json.
func vmcKeepPlanned(ctx context.Context, plan vmcKeepPlan, planned string, sums map[string]vmcFileSum, state string, from []vmcLinkFrom) (string, map[string]vmcFileSum, error) {
	byContent := map[vmcFileSum]string{} // an earlier round's file by what it is
	for _, src := range from {
		rels := slices.Sorted(maps.Keys(src.files))
		for _, rel := range rels {
			p := filepath.Join(src.state, filepath.FromSlash(rel))
			if _, ok := byContent[src.files[rel]]; !ok && vmcInside(src.state, p) {
				byContent[src.files[rel]] = p
			}
		}
	}
	kept := map[string]vmcFileSum{}
	same := true
	var counted []string
	last := ""
	done := map[string]bool{}
	for _, f := range plan {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		if !vmcStateRel(f.Rel) || done[f.Rel] {
			continue
		}
		done[f.Rel] = true
		if f.Sum {
			counted = append(counted, f.Rel)
		}
		dst := filepath.Join(state, filepath.FromSlash(f.Rel))
		if !vmcInside(state, dst) {
			return "", nil, fmt.Errorf("%s would be kept outside the state", f.Rel)
		}
		want, known := sums[f.Rel]
		if f.Src != "" && known {
			if old, ok := byContent[want]; ok && vmcLinkKept(old, dst, want.Size) {
				kept[f.Rel] = want
				continue
			}
		}
		var got vmcFileSum
		var err error
		if f.Src == "" {
			got, err = vmcWriteKept(dst, bytes.NewReader(f.Data))
		} else {
			got, err = vmcCopyKept(f.Src, dst)
		}
		if err != nil {
			return "", nil, fmt.Errorf("couldn't keep %s: %w", f.Rel, err)
		}
		kept[f.Rel], last = got, dst
		if f.Sum && (!known || got != want) {
			same = false // it changed between its sum and its copy
		}
	}
	if err := vmcSyncNow(last); err != nil {
		return "", nil, err
	}
	if same && planned != "" {
		return planned, kept, nil
	}
	sum, err := vmcSumFiles(state, counted)
	return sum, kept, err
}

// vmcLinkKept links dst to old, an earlier round's kept file, when old is still a plain file of that size.
func vmcLinkKept(old, dst string, size int64) bool {
	st, err := os.Lstat(old)
	if err != nil || !st.Mode().IsRegular() || st.Size() != size {
		return false
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return false
	}
	return os.Link(old, dst) == nil
}

// vmcCopyKept copies the regular file src to dst for a state (vmcWriteKept), and says what was copied.
func vmcCopyKept(src, dst string) (vmcFileSum, error) {
	in, err := os.Open(src)
	if err != nil {
		return vmcFileSum{}, err
	}
	defer in.Close()
	if st, err := in.Stat(); err != nil || !st.Mode().IsRegular() {
		return vmcFileSum{}, fmt.Errorf("%s isn't a file", filepath.Base(src))
	}
	return vmcWriteKept(dst, in)
}

// vmcWriteKept writes a state's file whole (a temporary file beside it, renamed over it), its data handed
// to the drive (vmcSyncSoon) but not put down for good, which vmcSyncNow does for a round's files at once:
// a sync of its own each (macOS's F_FULLFSYNC) cost 8 s for 1,500 small files, against 0.3 s.
func vmcWriteKept(dst string, r io.Reader) (vmcFileSum, error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return vmcFileSum{}, err
	}
	f, err := os.CreateTemp(filepath.Dir(dst), ".vmc-tmp-*")
	if err != nil {
		return vmcFileSum{}, err
	}
	tmp := f.Name()
	fh := sha256.New()
	bw := bufio.NewWriterSize(f, 256<<10)
	n, err := io.Copy(io.MultiWriter(bw, fh), r)
	if err == nil {
		err = bw.Flush()
	}
	if err == nil {
		err = vmcSyncSoon(f)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o644)
	}
	if err == nil {
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		os.Remove(tmp)
		return vmcFileSum{}, err
	}
	return vmcFileSum{Size: n, Sum: hex.EncodeToString(fh.Sum(nil))}, nil
}

// vmcKeepWith keeps the subject in state with its renderer: planned, summed and kept when it plans (with
// what each kept file is, for the round's kept.json), else by its Keep.
func vmcKeepWith(ctx context.Context, r vmcRenderer, project string, rig VMCRig, state string) (string, map[string]vmcFileSum, error) {
	p, ok := r.(vmcPlanner)
	if !ok {
		sum, err := r.Keep(ctx, project, rig, state)
		return sum, nil, err
	}
	plan, err := p.Plan(ctx, project, rig)
	if err != nil {
		return "", nil, err
	}
	sum, sums, err := vmcPlanSum(ctx, plan)
	if err != nil {
		return "", nil, err
	}
	return vmcKeepPlanned(ctx, plan, sum, sums, state, nil)
}

// vmcKeepNow is a renderer's Keep for one that plans: its plan summed and kept in state, with no earlier
// round to take files from.
func vmcKeepNow(ctx context.Context, p vmcPlanner, project string, rig VMCRig, state string) (string, error) {
	plan, err := p.Plan(ctx, project, rig)
	if err != nil {
		return "", err
	}
	sum, sums, err := vmcPlanSum(ctx, plan)
	if err != nil {
		return "", err
	}
	got, _, err := vmcKeepPlanned(ctx, plan, sum, sums, state, nil)
	return got, err
}

// SumNow is the sum the subject has now in the project, as a snap would keep it, read where it is: nothing
// is copied (Keep into a folder of its own costs a copy of every file each time). Compare it with a round's
// StateSum to know whether the subject changed since.
func (l *VMCLedger) SumNow(ctx context.Context) (string, error) {
	r, err := vmcRendererFor(l.Rig.Kind)
	if err != nil {
		return "", err
	}
	p, ok := r.(vmcPlanner)
	if !ok {
		tmp, err := vmcTempDir("check")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(tmp)
		return r.Keep(ctx, l.Project, l.Rig, tmp)
	}
	plan, err := p.Plan(ctx, l.Project, l.Rig)
	if err != nil {
		return "", fmt.Errorf("couldn't keep %s: %w", l.Rig.Subject, err)
	}
	sum, _, err := vmcPlanSum(ctx, plan)
	return sum, err
}

// ---------- state sums ----------

// vmcStateSum is the SHA-256 of a kept state: every file under state/, sorted by its path there (with
// slashes), each path and its bytes hashed.
func vmcStateSum(state string) (string, error) {
	var rels []string
	err := filepath.WalkDir(state, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			r, err := filepath.Rel(state, p)
			if err != nil {
				return err
			}
			rels = append(rels, filepath.ToSlash(r))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return vmcSumFiles(state, rels)
}

// vmcSumFiles is the SHA-256 of some files under root (paths relative to it, with slashes): sorted by path,
// each one's path, its length and its bytes hashed, so no two different sets of files hash alike.
func vmcSumFiles(root string, rels []string) (string, error) {
	sorted := slices.Clone(rels)
	sort.Strings(sorted)
	h := sha256.New()
	for _, rel := range sorted {
		f, err := os.Open(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		st, err := f.Stat()
		if err != nil {
			f.Close()
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", rel, st.Size())
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ---------- pictures ----------

// vmcReadPNG reads a PNG as *image.NRGBA from (0, 0): an RGB one (the ids pass) has every alpha 255.
func vmcReadPNG(p string) (*image.NRGBA, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	c, err := png.DecodeConfig(f)
	if err != nil {
		return nil, fmt.Errorf("%s isn't a PNG", filepath.Base(p))
	}
	if c.Width <= 0 || c.Height <= 0 || c.Width*c.Height > vmcPixMax {
		return nil, fmt.Errorf("%s is too big to read here", filepath.Base(p))
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s can't be read as a PNG: %v", filepath.Base(p), err)
	}
	return vmcNRGBA(img), nil
}

// vmcKeepAlpha is an opaque *image.NRGBA that Go's PNG encoder still writes with an alpha channel.
type vmcKeepAlpha struct{ *image.NRGBA }

func (vmcKeepAlpha) Opaque() bool { return false }

// vmcWritePNG writes img as a PNG, whole (vmcAtomicWriteWith). An *image.NRGBA keeps its alpha channel in
// the file (RGBA) even when it's all opaque; any other image is written as Go's encoder picks (an opaque
// *image.RGBA as RGB, as the ids pass wants).
func vmcWritePNG(p string, img image.Image) error {
	if n, ok := img.(*image.NRGBA); ok && n.Opaque() {
		img = vmcKeepAlpha{n}
	}
	return vmcAtomicWriteWith(p, func(w io.Writer) error { return png.Encode(w, img) })
}

// vmcDecodeAny reads any picture this computer can, as *image.NRGBA from (0, 0): PNG, JPEG (turned the way
// its camera said, as a browser shows it) and GIF here, the rest (WebP, HEIC, TIFF, BMP…) through macOS's
// sips. One over 60 megapixels is made smaller by sips first, on a Mac, or isn't read.
func vmcDecodeAny(p string) (*image.NRGBA, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	c, format, err := image.DecodeConfig(f)
	if err != nil || c.Width*c.Height > vmcPixMax {
		f.Close()
		return vmcSipsDecode(p)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	img, _, err := image.Decode(f)
	f.Close()
	if err != nil {
		return nil, fmt.Errorf("%s can't be read as a picture: %v", filepath.Base(p), err)
	}
	out := vmcNRGBA(img)
	if format == "jpeg" {
		out = orient(out, exifOrientation(readHead(p, 64<<10)))
	}
	return out, nil
}

// vmcDecodeTarget reads a pinned target or outline (p from TargetPath or OutlinePath: "" is one that isn't
// Chimera's): as vmcDecodeAny, but one over vmcPixMax isn't read at all, rather than made smaller by sips
// every round (pinning refuses one that big; this is for one put there another way).
func vmcDecodeTarget(p string) (*image.NRGBA, error) {
	if p == "" {
		return nil, errors.New("it isn't a picture Chimera pinned in the targets folder")
	}
	if w, h, ok := vmcPictureSize(p); ok && w*h > vmcPixMax {
		return nil, vmcTooBig(filepath.Base(p), w, h)
	}
	return vmcDecodeAny(p)
}

// vmcTooBig says a picture has more pixels than a target may.
func vmcTooBig(name string, w, h int) error {
	return fmt.Errorf("%s is %s × %s pixels, more than a target can be (%s × %s at most, or as many pixels): make it smaller first",
		name, fmtNum(w), fmtNum(h), fmtNum(vmcSizeMax), fmtNum(vmcSizeMax))
}

// vmcPictureSize is a picture's size from its header, without decoding it: Go reads PNG's, JPEG's and GIF's,
// and on a Mac sips -g reads the others' (WebP, HEIC, TIFF). ok is false when neither can tell.
func vmcPictureSize(p string) (w, h int, ok bool) {
	f, err := os.Open(p)
	if err != nil {
		return 0, 0, false
	}
	c, _, err := image.DecodeConfig(f)
	f.Close()
	if err == nil {
		return c.Width, c.Height, true
	}
	if runtime.GOOS != "darwin" || !fileExists(sipsPath) {
		return 0, 0, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	w, h = sipsSize(ctx, p)
	return w, h, w > 0 && h > 0
}

// vmcSipsDecode reads a picture Go can't through macOS's sips, as a PNG.
func vmcSipsDecode(p string) (*image.NRGBA, error) {
	if runtime.GOOS != "darwin" || !fileExists(sipsPath) {
		return nil, fmt.Errorf("%s can't be read as a picture on this computer (PNG, JPEG and GIF can)", filepath.Base(p))
	}
	dir, err := vmcTempDir("sips")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "copy.png")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	args := []string{"-s", "format", "png"}
	if w, h := sipsSize(ctx, p); w*h > vmcPixMax {
		args = append(args, "-Z", strconv.Itoa(vmcSizeMax)) // 8,192 × 8,192 is vmcPixMax
	}
	cmd := exec.CommandContext(ctx, sipsPath, append(args, p, "--out", out)...)
	hideWindow(cmd)
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s can't be read as a picture", filepath.Base(p))
	}
	if st, err := os.Lstat(out); err != nil || !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s can't be read as a picture", filepath.Base(p))
	}
	return vmcReadPNG(out)
}

// vmcNRGBA is img as *image.NRGBA from (0, 0): itself when it's one already.
func vmcNRGBA(img image.Image) *image.NRGBA {
	if n, ok := img.(*image.NRGBA); ok && n.Rect.Min == (image.Point{}) {
		return n
	}
	b := img.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	return out
}

// ---------- kinds ----------

var vmcBpyRe = regexp.MustCompile(`(?m)^[ \t]*(?:import[ \t]+(?:[\w.]+(?:[ \t]+as[ \t]+\w+)?[ \t]*,[ \t]*)*bpy\b|from[ \t]+bpy(?:\.[\w.]+)?[ \t]+import\b)`)

// vmcDetectKind tells a subject's kind by its file: a .blend is "blend", a .py that imports bpy "script",
// a page "page", a 3D model "glb", a picture "picture".
func vmcDetectKind(full string) (string, error) {
	ext := strings.ToLower(filepath.Ext(full))
	switch ext {
	case ".blend":
		return "blend", nil
	case ".py":
		if vmcBpyRe.Match(readHead(full, 1<<20)) {
			return "script", nil
		}
		return "", fmt.Errorf("%s doesn't import bpy, so it isn't a Blender script", filepath.Base(full))
	case ".html", ".htm":
		return "page", nil
	case ".glb", ".gltf", ".obj", ".fbx", ".stl", ".ply":
		return "glb", nil
	case ".png", ".jpg", ".jpeg", ".webp", ".heic", ".tif", ".tiff":
		return "picture", nil
	}
	return "", fmt.Errorf("a visual memory can't be kept of %s: it can of a .blend, a Blender script (.py), a page (.html), a 3D model (.glb, .gltf, .obj, .fbx, .stl, .ply) or a picture (.png, .jpg, .webp, .heic, .tif)", filepath.Base(full))
}

// ---------- the picture subject ----------

// vmcPictureRenderer is the picture subject (a picture a Head drew, say): the picture is the state, and
// its one view, "picture", is the picture itself.
type vmcPictureRenderer struct{}

func (vmcPictureRenderer) Setup(ctx context.Context, project string, rig *VMCRig) error {
	full, err := vmcSafeRel(project, rig.Subject)
	if err != nil {
		return err
	}
	img, err := vmcDecodeAny(full)
	if err != nil {
		return err
	}
	small := shrink(img, vmcSide(*rig))
	w, h := small.Rect.Dx(), small.Rect.Dy()
	for _, v := range rig.Views {
		if v.Kind != "picture" && v.Name != "picture" {
			return fmt.Errorf("a picture has one view, picture (not %s)", v.Name)
		}
	}
	rig.Views = []VMCView{{Name: "picture", Kind: "picture", Width: w, Height: h}}
	rig.Main = "picture"
	rig.Passes = []string{"clay"}
	return nil
}

// Plan keeps the picture itself.
func (vmcPictureRenderer) Plan(ctx context.Context, project string, rig VMCRig) (vmcKeepPlan, error) {
	return vmcPlanFiles(project, []string{rig.Subject})
}

func (r vmcPictureRenderer) Keep(ctx context.Context, project string, rig VMCRig, state string) (string, error) {
	return vmcKeepNow(ctx, r, project, rig, state)
}

func (vmcPictureRenderer) Render(ctx context.Context, state string, rig VMCRig, views string) (VMCFacts, error) {
	img, err := vmcDecodeAny(filepath.Join(state, filepath.FromSlash(rig.Subject)))
	if err != nil {
		return VMCFacts{}, err
	}
	small := shrink(img, vmcSide(rig))
	w, h := small.Rect.Dx(), small.Rect.Dy()
	facts := VMCFacts{Version: vmcVersion, Kind: "picture", Units: "px", Parts: []VMCPart{}, Views: map[string]VMCViewFacts{}}
	for _, v := range rig.Views {
		if err := vmcWritePNG(filepath.Join(views, v.Name+".clay.png"), small); err != nil {
			return VMCFacts{}, err
		}
		facts.Views[v.Name] = VMCViewFacts{}
		// The view keeps the picture's shape from round 0; a picture of another shape is shown as it is.
		if v.Width > 0 && v.Height > 0 && (v.Width != w || v.Height != h) {
			facts.Notes = append(facts.Notes, fmt.Sprintf("The picture is %d × %d pixels now, not %d × %d as at the start: its shape or size changed.", w, h, v.Width, v.Height))
		}
	}
	return facts, nil
}

// vmcSide is a rig's longest side of a view.
func vmcSide(rig VMCRig) int {
	if rig.Size > 0 {
		return rig.Size
	}
	return vmcDefaultSize
}
