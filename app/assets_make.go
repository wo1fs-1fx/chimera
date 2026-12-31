package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"log"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// assets_make.go: makes the things a model asked for (assets.go), sharing the work among
// the computers that have the Heads for it: this one, and every lending computer in the
// network with an image Head or a 3D Head. Each computer does one GPU step at a time; a
// step that fails on one is tried on another. What Chimera does itself (cut-outs, plant
// cards, finishing meshes in Blender) happens here.

// assetMaker is one computer and the Heads it has for making assets.
type assetMaker struct {
	Device string // "" is this computer
	Name   string
	Image  string // a Head that makes a picture from words
	Avoids bool   // which takes, beside them, what isn't to be in the picture
	Draw   string // one that can redraw a given picture (a character over the rig's pose)
	Edits  bool   // its Draw changes a picture by an instruction, as FLUX.2 klein does, rather than drawing over it
	Mesh   string // a Head that makes a 3D mesh from a picture
	Rig    string // this computer's rig Head
	// RigGiven: that one also rigs a model it's given, which another 3D tool made of the same drawing.
	RigGiven bool
	// Textured is a Head that makes whole textured models: it makes the shapes only when no computer has a mesh
	// Head (shapesFromTextured).
	Textured string
	// Paints: its Mesh Head gives models with good textures of their own (paintsWell). A prop keeps them, instead of
	// being painted from its one picture.
	Paints bool
	// Surface is a Head that makes materials that repeat, with their relief and roughness (assets_surface.go).
	Surface string
	// Looker is this computer's lane for the vision model's looks, beside its GPU steps:
	// a weapon another computer drew isn't held up behind a rig here (Make adds it).
	Looker bool
}

// lane is what a maker does one step at a time in: a computer, or this one's looks.
func (m assetMaker) lane() string {
	if m.Looker {
		return "look"
	}
	return m.Device
}

// has says whether a maker has what a kind of step needs.
func (m assetMaker) has(kind string) bool {
	switch kind {
	case "draw":
		return m.Draw != ""
	case "rig":
		return m.Rig != ""
	case "picture":
		return m.Image != ""
	case "surface": // a picture tool can draw one too
		return m.Surface != "" || m.Image != ""
	case "mesh":
		return m.Mesh != ""
	case "look", "check": // a check may ask another computer itself (assets_check.go)
		return m.Device == ""
	}
	return false
}

func pictureHead(p PluginInfo) (fromWords, redraw bool) {
	if !p.Have || !slices.Contains(p.Produces, "image/png") ||
		!slices.Contains(p.TaskKinds, "image-generation") && !slices.Contains(p.Caps, "image-generation") {
		return false, false
	}
	return p.OptionalInput || len(p.Accepts) == 0, p.OptionalInput && len(p.Accepts) > 0 && acceptsType(p.Accepts, "image/png")
}

// meshHead says whether a Head makes a 3D mesh from a picture. Heads made by hand name
// the job in their own words: the one on FX2 from Oct 25 says "3d" and "mesh" (Nov 30).
func meshHead(p PluginInfo) bool {
	if !p.Have || !slices.Contains(p.Produces, "model/gltf-binary") || len(p.Accepts) == 0 || !acceptsType(p.Accepts, "image/png") {
		return false
	}
	for _, k := range append(append([]string(nil), p.TaskKinds...), p.Caps...) {
		switch strings.ToLower(k) {
		case "mesh-generation", "image-to-3d", "mesh-gen", "mesh", "3d", "3d-generation", "image-to-mesh":
			return true
		}
	}
	return false
}

func (m *assetMaker) add(plugins []PluginInfo) {
	meshKind := false // the mesh Head says mesh-generation, as Chimera's own do
	for _, p := range plugins {
		words, redraw := pictureHead(p)
		if words && m.Image == "" {
			m.Image, m.Avoids = p.ID, hasOption(p.Options, "negative")
		}
		if redraw && m.Draw == "" {
			m.Draw, m.Edits = p.ID, slices.Contains(p.Caps, "image-edit")
		}
		if meshHead(p) {
			kind, paints := slices.Contains(p.TaskKinds, "mesh-generation"), paintsWell(p)
			if m.Mesh == "" || paints && !m.Paints || paints == m.Paints && kind && !meshKind {
				m.Mesh, m.Paints, meshKind = p.ID, paints, kind
			}
		}
		if m.Textured == "" && texturedHead(p) {
			m.Textured = p.ID
		}
		if m.Surface == "" && surfaceHead(p) {
			m.Surface = p.ID
		}
	}
}

func (m assetMaker) useful() bool {
	return m.Image != "" || m.Draw != "" || m.Mesh != "" || m.Rig != "" || m.Textured != "" || m.Surface != ""
}

// paintsWell says whether a mesh Head's models come with good textures of their own. FX4's says so of itself: a ship it
// made kept its rigging, its planks and its patched sails, where the same mesh painted from one picture had smears on every
// side the picture didn't show (Dec 25 2026). Hunyuan3D's paint on a Mac is patchy, and it doesn't say so.
//
// It was upside down (assets_upright.go, Dec 26 2026): turned over it's good all round, and the Head says "pbr-texture"
// where that part of it is installed.
func paintsWell(p PluginInfo) bool {
	return slices.Contains(p.Caps, "textured-3d") || slices.Contains(p.Caps, "pbr-texture")
}

// texturedHead says whether a Head makes whole textured models of one object, as TRELLIS.2's does.
func texturedHead(p PluginInfo) bool {
	return p.Have && slices.Contains(p.TaskKinds, "textured-3d-model") && slices.Contains(p.Produces, "model/gltf-binary") && acceptsType(p.Accepts, "image/png")
}

// shapesFromTextured has such Heads make the props' shapes where no computer has a mesh Head, and only there: they
// take minutes for one, and Chimera paints a prop itself.
func shapesFromTextured(ms []assetMaker) []assetMaker {
	none := !slices.ContainsFunc(ms, func(m assetMaker) bool { return m.Mesh != "" })
	for i := range ms {
		if none {
			ms[i].Mesh = ms[i].Textured
		}
		ms[i].Textured = ""
	}
	return slices.DeleteFunc(ms, func(m assetMaker) bool { return !m.useful() })
}

// rigHead is a rig Head here that can make a character (characterMakers reads its pose
// picture when one is made).
func (a *App) rigHead() string {
	for _, p := range a.tools.installed() {
		if p.Probe.Have && p.Err == "" && p.Manifest.PosePicture != "" && slices.Contains(p.Manifest.Produces, "model/gltf-binary") {
			return p.Manifest.ID
		}
	}
	return ""
}

// rigsGiven is what a rig Head's probe says when it can rig a model it's given (heads/rig-transfer/run.py, GIVEN).
const rigsGiven = "rigs-a-given-model"

// assetMakers is the computers that can make assets for a request: this one first.
func (a *App) assetMakers(scope pluginScope) []assetMaker {
	cfg := a.config()
	here := assetMaker{Name: cfg.DeviceName}
	if a.tools != nil {
		here.add(a.tools.PluginInfos())
		here.Rig = a.rigHead()
		if p := a.tools.Plugin(here.Rig); p != nil {
			here.RigGiven = slices.Contains(p.Probe.Caps, rigsGiven)
		}
	}
	var out []assetMaker
	if here.useful() {
		out = append(out, here)
	}
	if !cfg.Joined() || scope.Offline || a.node == nil {
		return shapesFromTextured(out)
	}
	for _, d := range a.node.devices() {
		if d.ID == cfg.DeviceID || !d.Online || !d.Lending || d.Draining || !d.OllamaOK {
			continue
		}
		if scope.Private && !sameOwner(d.Owner, cfg.Owner) {
			continue
		}
		m := assetMaker{Device: d.ID, Name: d.Name}
		ps := slices.Clone(d.Profile.Plugins)
		for i := range ps { // one that only waits for its graphics card counts: runHeadStep waits with it
			if _, waits := cardBusy(ps[i]); waits {
				ps[i].Have = true
			}
		}
		m.add(ps)
		if m.useful() {
			out = append(out, m)
		}
	}
	return shapesFromTextured(out)
}

// assetAbilities is what the computers that can help can do, for words to the model and
// the window.
func assetAbilities(makers []assetMaker) (picture, mesh, character bool, names []string) {
	draw, rig := false, false
	for _, m := range makers {
		picture = picture || m.Image != ""
		mesh = mesh || m.Mesh != ""
		draw = draw || m.Draw != ""
		rig = rig || m.Rig != ""
		if m.Device == "" {
			names = append(names, "this computer")
		} else {
			names = append(names, m.Name)
		}
	}
	return picture, mesh && picture, draw && rig, names
}

// assetHeadRunner runs one Head on one computer. A part done under 0 is of one that waits for the graphics card there.
type assetHeadRunner func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error)

func (a *App) runHeadStep(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
	if m.Device == "" {
		res := a.runPlugin(ctx, "asset-"+randomID(6), head, input, progress)
		switch {
		case res.Cancelled || ctx.Err() != nil:
			return nil, "", context.Canceled
		case !res.OK:
			return nil, "", errors.New(res.Error)
		}
		return res.Files, res.Summary, nil
	}
	c, err := a.node.client()
	if err != nil {
		return nil, "", err
	}
	if err := a.waitForHead(ctx, head, pluginScope{Target: m.Device}, func(s string) { progress(s, -1) }); err != nil {
		return nil, "", err
	}
	id, err := c.HandIn(ctx, submitReq{Kind: "run_plugin", Plugin: head, Input: input, Target: m.Device, Purpose: "Making a game asset", Person: true}, 30*time.Second) // (a reply waits for it, so it isn't given up behind a message that waits there)
	if err != nil && ctx.Err() != nil {
		return nil, "", context.Canceled
	} else if err != nil {
		return nil, "", errors.New(friendlyNetErr(err, "the hub"))
	}
	var files []StepFile
	var summary strings.Builder
	final := a.followStep(ctx, c, id, func(ev genEvent) {
		switch ev.Type {
		case "file":
			if f := ev.raw; f != nil && len(f.Data) > 0 && !slices.ContainsFunc(files, func(x StepFile) bool { return x.Name == f.Name && x.SHA256 == f.SHA256 }) {
				files = append(files, *f)
			}
		case "status":
			progress(ev.Reason, ev.Fraction)
		case "delta":
			summary.WriteString(ev.Content)
		case "requeued":
			files, summary = nil, strings.Builder{}
		}
	})
	switch final.Type {
	case "done":
		return files, summary.String(), nil
	case "cancelled":
		return nil, "", context.Canceled
	}
	if final.Error == stepLost { // it's tried again: once the computers are back too
		_ = rest(ctx, backAfter)
	}
	return nil, "", errors.New(firstNonEmpty(final.Error, "the step failed"))
}

// assetInput is a Head step's input. The options are given, so the computer running it
// doesn't ask a model of its own for them.
func assetInput(words string, opts map[string]any, name string, picture []byte) []byte {
	if opts == nil {
		opts = map[string]any{}
	}
	in := map[string]any{"request": words, "return": "files", "options": opts}
	if picture != nil {
		in["image"] = map[string]string{"name": name, "data_base64": base64.StdEncoding.EncodeToString(picture)}
	}
	b, _ := json.Marshal(in)
	return b
}

// rigInput is a character's drawing for the rig Head, with a model of it when another tool has made one.
func rigInput(name string, drawing, model []byte) []byte {
	in := map[string]any{"request": "rig this character", "return": "files", "options": map[string]any{},
		"image": map[string]string{"name": name + ".png", "data_base64": base64.StdEncoding.EncodeToString(drawing)}}
	if model != nil && base64.StdEncoding.EncodedLen(len(model)+len(drawing)) < pluginInputMax-1<<20 {
		in["mesh"] = map[string]string{"name": name + ".glb", "data_base64": base64.StdEncoding.EncodeToString(model)}
	}
	b, _ := json.Marshal(in)
	return b
}

// characterPicture is what a picture Head is asked for a character, given the picture of the rig's pose: a tool that
// edits needs an instruction, and what a tool that draws over the picture needs is poseWords.
func characterPicture(look string, edits bool) string {
	if look = dressChildren(look); edits && armsAsked(look) > 2 {
		return "Replace the grey mannequin in this picture with " + strings.TrimRight(look, " .") + ". " + poseEditMore
	} else if edits {
		words := "Dress up and repaint the grey mannequin in this picture as " + strings.TrimRight(look, " .") + ". " + poseEdit
		if faceCoveredRe.MatchString(faceBareRe.ReplaceAllString(look, "")) {
			words = strings.Replace(words, poseFace, poseHands, 1)
		}
		return words
	}
	return look + ". " + poseWords
}

// faceCoveredRe is a look whose face isn't to be seen, faceBareRe what says that nothing covers it.
var (
	faceCoveredRe = regexp.MustCompile(`(?i)\b(?:visor|mask(?:ed)?|helm(?:et(?:ed)?)?|robot(?:ic)?|android|skull|skeleton|skeletal|faceless|hood(?:ed)?)s?\b`)
	faceBareRe    = regexp.MustCompile(`(?i)\b(?:no|without(?: an?| any| his| her| their| its)?) (?:visor|mask|helm(?:et)?|hood)\b`)
)

// ---------- the run ----------

type assetJob struct {
	idx     int
	made    assetMade
	err     error
	done    bool
	stepNow string // the step being done to it now ("" while it waits), and where
	onNow   string
	cut     []byte // the cut-out the mesh is painted from
	alone   []byte // its picture as the 3D tool gets it, where what's round the thing was cut away (nil: as it was drawn)
	mesh    []byte
	maps    []StepFile // a surface's files from a tool that makes materials
	own     bool       // the mesh came with textures of its own, which it keeps
	front   bool       // it was made by a tool that gives things as their picture shows them, facing the camera
	shell   bool       // its shape alone was asked for: it's covered with a material (assets_covered.go)
	stuff   itsStuff   // what it's drawn as being made of, when only its shape was asked for
	covered *aCover    // the material it gets
	quilt   bool       // the tool's paint came as a patchwork
	judged  bool       // and that has been looked at
	cover   *aCover    // the material this one makes, for things that are covered with it
	corner  bool       // a vehicle drawn from its front corner, for a 3D tool that paints well (cornerPicture)
	facing  string
	grip    *[2]float64
	redrawn bool   // a vehicle drawn at an angle is drawn once more, and a layer with a backdrop of its own
	drawn   int    // how many times a character was drawn (again when one had extra arms)
	drewOn  string // the computer that drew it last
	armsSay string // what the check of its drawing leaves to say
	bare    int    // how many times it was drawn again because a child in it wasn't dressed
	unseen  bool   // a weapon or vehicle the vision model didn't look at (no room beside a running engine, or no answer)
	looking bool   // a look at it is still to come, which its finishing waits for
	shaping bool   // its 3D shape has been asked for
	sizing  bool   // finishing started
	part    float64
	where   []string
	before  *assetMade // a layer that's drawn once more, as its first picture gave it (nil: that gave none)
}

type assetStep struct {
	job   *assetJob
	kind  string // draw, check, rig, picture, mesh, look
	avoid map[string]bool
	lost  bool // it went with the network's host once
	// While it's done: in which lane, on which computer, since when, and what stops it. twin is the same
	// step on a second computer, once this one took too long (assets_second.go); beaten, that its twin was
	// done first.
	lane   string
	place  string
	began  time.Time
	waited time.Time // when it last was waiting for the graphics card there (head_waits.go)
	stop   context.CancelFunc
	twin   *assetStep
	beaten bool
	own    bool // the mesh is asked for with its own textures there (assetMaker.Paints), or a surface as a material (assetMaker.Surface)
	front  bool // the mesh is made by a tool that gives things as their picture shows them (assetMaker.Paints)
	plain  bool // a surface no tool for materials could make: a picture tool draws it
}

type assetRun struct {
	run     assetHeadRunner
	makers  []assetMaker
	blender string
	pose    []byte // the rig's pose picture
	look    func(ctx context.Context, kind string, cut []byte) (assetSeen, bool)
	// check counts the arms and hands on a character's drawing (nil: drawings aren't
	// checked); one with extra arms is drawn again (assets_check.go).
	check func(ctx context.Context, drawing []byte) (characterCount, bool)
	// dressed looks whether every child in a picture that names one is dressed (nil: nothing can look; pictures_children.go).
	dressed func(ctx context.Context, pic []byte) (dressed, ok bool)
	// wayUp picks the right one on a picture of a model's six positions (nil: nothing can look; assets_stands.go).
	wayUp    func(ctx context.Context, sheet []byte) (place int, ok bool)
	finish   func(ctx context.Context, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error)
	progress func(string, float64)
	// lookRoom says whether the vision model has room now beside what runs here (nil:
	// always); without it, this computer's GPU lane looks once it's free.
	lookRoom func() bool
	// spare says whether this computer should leave its pictures and 3D shapes to the
	// other computers that can make them: an engine is writing here (nil: never). It's
	// asked often, so it must be quick; call wake when it changes.
	spare func() bool
	// roomy says whether this computer has the memory for a tool that makes materials (nil: it has), asked only while an
	// engine writes here; roomyAt is when it was, and isRoomy what it said.
	roomy   func() bool
	roomyAt time.Time
	isRoomy bool
	// taken says whether another computer's graphics card is with a model now, so that its picture and 3D tools wait for
	// their turn (nil: never; head_waits.go). Quick, too.
	taken func(m assetMaker) bool
	// onDone is told each asset as soon as it's made (nil: nothing), before Make returns.
	onDone func(j *assetJob)
	// lift cuts a thing out of a picture whose backdrop isn't even, and things finds all that stand out in one (nil: nothing
	// here can; assets_lift.go).
	lift   func(ctx context.Context, picture []byte) (aLift, error)
	things func(ctx context.Context, img *image.NRGBA) ([][]float64, error)
	// Materials to cover things with (assets_covered.go): those that are kept, what keeps a new one, and what looks at a
	// thing's picture to say what it's made of (nil: none, nobody, nothing can look).
	coatKept  func(itsStuff) (coat, bool)
	keepCoat  func(itsStuff, assetMade)
	stuffSeen func(ctx context.Context, cut []byte) (itsStuff, bool)
	covers    map[string]*aCover
	// tell is told what the other computers do and have made, each time that changes (helper_now.go; nil: nobody).
	tell   func([]makerNow)
	others []*makerNow

	ctx      context.Context
	once     sync.Once
	allDone  chan struct{} // closed once every asset is made or has failed
	queued   bool          // every asset asked for is in jobs
	mu       sync.Mutex
	cond     *sync.Cond
	jobs     []*assetJob
	ready    []*assetStep
	open     int
	doing    map[string]string        // per maker: what it's doing
	going    []*assetStep             // the steps being done
	took     map[string]time.Duration // by lane and kind of step: how long the last one took there
	wakeAt   time.Time                // when every lane looks again by itself (wakeInLocked)
	local    sync.WaitGroup
	blenders chan struct{}
	last     time.Time
}

var stepWords = map[string]string{"draw": "drawing", "check": "checking the drawing of", "rig": "rigging", "picture": "picture of", "surface": "texture of", "mesh": "3D of", "look": "looking at"}

// lookRoomPoll is how often the look lane asks again whether the vision model has room.
const lookRoomPoll = 2 * time.Second

func (s *assetStep) canRun(m assetMaker, r *assetRun) bool {
	if s.avoid[m.Device] || m.Looker && s.kind != "look" && s.kind != "check" || !m.has(s.kind) {
		return false
	}
	if s.kind == "mesh" && !m.Paints {
		if s.job.made.Kind == kindCharacter { // the rig Head makes such a shape itself
			return false
		}
		if s.began.IsZero() && r != nil && r.paintersKeepUp(s) {
			return false
		}
	}
	surfacer := s.kind == "surface" && m.Surface != "" && !s.plain && (r == nil || r.roomForSurface(m))
	if s.kind == "surface" && !surfacer {
		if m.Image == "" || s.began.IsZero() && r != nil && r.leftToSurfacers(s) {
			return false
		}
	}
	// While an engine writes here, this computer leaves the pictures and 3D shapes to
	// the others that can make them, and rigs only (the rig Head is its own). A surface it
	// makes itself all the same when it has the tool for materials, and the room.
	if m.Device == "" && s.kind != "look" && s.kind != "check" && s.kind != "rig" && !surfacer && r != nil && r.spare != nil && r.spare() {
		for _, o := range r.makers {
			if o.Device != "" && !s.avoid[o.Device] && o.has(s.kind) {
				return false
			}
		}
	}
	return true
}

// paintersAhead is how many shapes may wait for each computer whose 3D Head paints well before the others help.
const paintersAhead = 4

// hasPainter says whether a computer's 3D Head paints its models well (paintsWell).
func (r *assetRun) hasPainter() bool {
	return slices.ContainsFunc(r.makers, func(m assetMaker) bool { return m.Paints && m.Mesh != "" })
}

// modelsCharacters says whether a character's model comes from such a tool, with textures all round, and is only rigged
// here. The rig Head by itself builds a bare shape and paints it from the drawing, which shows nothing but the front; and
// that shape takes this computer's graphics chip a minute or more, where rigging alone takes its processor ten seconds
// (Dec 25 2026).
func modelsCharacters(makers []assetMaker) bool {
	return slices.ContainsFunc(makers, func(m assetMaker) bool { return m.RigGiven }) && slices.ContainsFunc(makers, func(m assetMaker) bool { return m.Paints && m.Mesh != "" })
}

// paintersKeepUp says whether a shape is left to the computers whose 3D Head paints well. One made elsewhere is painted
// from its one picture, and smeared on every side that doesn't show, so the others help only when many are waiting, or
// once those have failed at it.
func (r *assetRun) paintersKeepUp(s *assetStep) bool {
	painters, waiting := 0, 0
	for _, m := range r.makers {
		if m.Paints && m.Mesh != "" && !s.avoid[m.Device] && (m.Device != "" || r.spare == nil || !r.spare()) { // an engine that writes here has the shapes made elsewhere (canRun)
			painters++
		}
	}
	for _, x := range r.ready {
		if x.kind == "mesh" {
			waiting++
		}
	}
	return waiting <= painters*paintersAhead && painters > 0
}

// wake has every lane look again at what it can take (spare changed). It may be
// called from any goroutine, before Make or while it runs.
func (r *assetRun) wake() {
	r.setup()
	r.mu.Lock()
	r.cond.Broadcast()
	r.mu.Unlock()
}

func (r *assetRun) setup() {
	r.once.Do(func() {
		r.cond = sync.NewCond(&r.mu)
		r.doing, r.took = map[string]string{}, map[string]time.Duration{}
		r.blenders = make(chan struct{}, 1)
		r.allDone = make(chan struct{})
	})
}

// overLocked closes allDone once every asset is queued, and made or failed.
func (r *assetRun) overLocked() {
	if r.queued && r.open == 0 {
		select {
		case <-r.allDone:
		default:
			close(r.allDone)
		}
	}
}

// Make makes every asked-for asset; each job says how it went.
func (r *assetRun) Make(ctx context.Context, asks []assetAsk) []*assetJob {
	r.setup()
	r.mu.Lock()
	r.ctx = ctx
	if r.look != nil || r.check != nil || r.dressed != nil { // this computer's looks and checks go in a lane of their own
		r.makers = append(r.makers, assetMaker{Name: "this computer", Looker: true})
	}
	r.mu.Unlock()
	stop := context.AfterFunc(ctx, func() {
		r.mu.Lock()
		r.cond.Broadcast()
		r.mu.Unlock()
	})
	defer stop()
	r.mu.Lock()
	for i, a := range asks {
		j := &assetJob{idx: i, made: assetMade{assetAsk: a}, facing: "right", corner: a.Kind == kindVehicle && r.hasPainter()}
		r.jobs = append(r.jobs, j)
		r.open++
		first := drawsAs(a.Kind)
		if a.Kind == kindCharacter {
			first = "draw"
			if r.pose == nil {
				r.failLocked(j, errors.New("the rigging tool isn't ready on this computer"))
				continue
			}
		}
		if s, sure, _ := coverFor(a); sure {
			j.shell, j.stuff = true, s
			r.coverLocked(j, s)
			j.shell = j.covered.err == nil // with nothing that could make it, the 3D tool paints it
		}
		r.pushLocked(&assetStep{job: j, kind: first, avoid: map[string]bool{}})
	}
	r.queued = true
	r.overLocked()
	r.mu.Unlock()
	var workers sync.WaitGroup
	for _, m := range r.makers {
		workers.Add(1)
		go func(m assetMaker) {
			defer workers.Done()
			r.work(m)
		}(m)
	}
	workers.Wait()
	r.local.Wait()
	for _, j := range r.jobs {
		if !j.done {
			j.err = context.Canceled
		}
	}
	return r.jobs
}

// pushLocked queues a step, or fails its asset when no computer can run it.
func (r *assetRun) pushLocked(s *assetStep) {
	if slices.ContainsFunc(r.makers, func(m assetMaker) bool { return s.canRun(m, r) }) {
		r.ready = append(r.ready, s)
		r.cond.Broadcast()
		return
	}
	if s.kind == "look" { // nothing to look with: the defaults will do
		r.lookedLocked(s.job, assetSeen{}, false)
		return
	}
	if s.kind == "check" {
		r.checkedLocked(s.job, assetSeen{}, false)
		return
	}
	what := map[string]string{"draw": "drawing tool", "rig": "rigging tool", "picture": "picture tool", "surface": "picture tool", "mesh": "3D tool"}[s.kind]
	r.failLocked(s.job, fmt.Errorf("no %s online can make it", what))
}

// nextLocked takes the best step m can run: a look first (it's quick, and another
// computer may be waiting on it), then one no other computer can take (this one's
// drawing and rigging of characters are the longest way through, so it starts the next
// character before a 3D shape another computer could make), then one finishing an asset
// before one starting another, then in the order asked.
func (r *assetRun) nextLocked(m assetMaker) *assetStep {
	rank := map[string]int{"look": 0, "check": 0, "rig": 1, "mesh": 1, "draw": 2, "picture": 2, "surface": 2}
	only := func(s *assetStep) bool {
		return !slices.ContainsFunc(r.makers, func(o assetMaker) bool { return o.lane() != m.lane() && s.canRun(o, r) })
	}
	// feeds: a prop's picture whose 3D shape another computer would make while it has
	// nothing to do, or a character's drawing where another makes its model. On Nov 30 the
	// Studio drew and rigged both characters first, and FX2, which could only make 3D
	// shapes, waited 11 minutes for its first picture.
	hungry := map[string]bool{}
	for _, o := range r.makers {
		if o.lane() != m.lane() && !o.Looker && o.Mesh != "" && (o.Paints || !r.hasPainter()) && !slices.ContainsFunc(r.ready, func(x *assetStep) bool { return x.canRun(o, r) }) {
			hungry[o.Device] = true
		}
	}
	feeds := func(s *assetStep) bool {
		return len(hungry) > 0 && (s.kind == "picture" && budgetClass(s.job.made.Kind) == 1 || s.kind == "draw" && modelsCharacters(r.makers))
	}
	type key struct {
		look, feeds, only bool
		rank, idx         int
	}
	before := func(a, b key) bool {
		switch {
		case a.look != b.look:
			return a.look
		case a.feeds != b.feeds:
			return a.feeds
		case a.only != b.only:
			return a.only
		case a.rank != b.rank:
			return a.rank < b.rank
		}
		return a.idx < b.idx
	}
	best := -1
	var bk key
	taken := r.taken != nil && r.taken(m)
	for i, s := range r.ready {
		if !s.canRun(m, r) {
			continue
		}
		if taken && !only(s) { // another computer can make it now, or this one when its card is free
			r.wakeInLocked(headWaitLook)
			continue
		}
		k := key{s.kind == "look" || s.kind == "check", feeds(s), only(s), rank[s.kind], s.job.idx}
		if best < 0 || before(k, bk) {
			best, bk = i, k
		}
	}
	if best < 0 {
		return nil
	}
	s := r.ready[best]
	r.ready = slices.Delete(r.ready, best, best+1)
	return s
}

// lookWaitsForRoom says whether this computer's look lane should leave a look to its GPU
// lane for now: the vision model has no room beside what runs here, and the GPU lane
// (which has Heads of its own) will look once it's free.
func (r *assetRun) lookWaitsForRoom(m assetMaker) bool {
	if !m.Looker || r.lookRoom == nil || !slices.ContainsFunc(r.makers, func(o assetMaker) bool { return o.Device == "" && !o.Looker }) {
		return false
	}
	return !r.lookRoom()
}

func (r *assetRun) work(m assetMaker) {
	for {
		r.mu.Lock()
		var s *assetStep
		for {
			if r.open == 0 || r.ctx.Err() != nil {
				r.mu.Unlock()
				return
			}
			if m.Looker && slices.ContainsFunc(r.ready, func(s *assetStep) bool { return s.kind == "look" }) {
				// Room for the vision model is measured outside the lock; with none, the
				// GPU lane takes the look when it's free, or this lane does a moment later.
				r.mu.Unlock()
				if r.lookWaitsForRoom(m) {
					select {
					case <-r.ctx.Done():
					case <-r.allDone:
					case <-time.After(lookRoomPoll):
					}
					r.mu.Lock()
					continue
				}
				r.mu.Lock()
			}
			if s = r.nextLocked(m); s == nil {
				s = r.secondLocked(m)
			}
			if s != nil {
				break
			}
			r.cond.Wait()
		}
		if s.job.done {
			r.mu.Unlock()
			continue
		}
		where := m.Name
		if m.Device == "" {
			where = "this computer"
		}
		ctx, stop := context.WithCancel(r.ctx)
		s.lane, s.place, s.began, s.stop, s.own = m.lane(), where, time.Now(), stop, s.kind == "mesh" && m.Paints && !s.job.bareLocked() || s.kind == "surface" && m.Surface != "" && !s.plain && r.roomForSurface(m)
		s.front = s.kind == "mesh" && m.Paints
		r.going = append(r.going, s)
		doing := stepWords[s.kind] + " " + s.job.made.Name
		r.doing[m.lane()] = doing + " on " + where
		r.placesLocked(s.job)
		r.makerStartsLocked(m, s)
		r.reportLocked(true)
		r.mu.Unlock()

		files, summary, seen, looked, err := r.runStep(ctx, m, s, func(_ string, f float64) {
			r.mu.Lock()
			if part := stepPart(s, f); s.twin == nil || part > s.job.part {
				s.job.part = part
			}
			if r.doing[m.lane()] = doing + " on " + where; f < 0 {
				r.doing[m.lane()], s.waited = doing+" once "+where+"'s graphics card is free", time.Now()
			}
			r.reportLocked(false)
			r.mu.Unlock()
		})

		r.mu.Lock()
		stop()
		r.going = slices.DeleteFunc(r.going, func(x *assetStep) bool { return x == s })
		delete(r.doing, m.lane())
		twin := r.twinGoesOnLocked(s)
		if twin && err == nil && !s.beaten {
			s.twin.beaten = true
			s.twin.stop()
		}
		if !s.beaten {
			r.placesLocked(s.job)
		}
		r.makerEndsLocked(m, s, err)
		switch {
		case r.ctx.Err() != nil || s.beaten:
		case s.kind == "look":
			r.lookedLocked(s.job, seen, looked)
		case s.kind == "check":
			r.checkedLocked(s.job, seen, looked)
		case err != nil:
			log.Printf("assets: %s failed on %s: %v", doing, where, err)
			if err.Error() == stepLost && !s.lost {
				s.lost = true // once more, there too
			} else if s.kind == "surface" && s.own {
				s.plain = true // a picture tool draws it, there too
			} else {
				s.avoid[m.Device] = true
			}
			if twin { // the other computer goes on with it
				s.twin.twin = nil
			} else if slices.ContainsFunc(r.makers, func(o assetMaker) bool { return s.canRun(o, r) }) {
				r.ready = append(r.ready, s)
			} else if s.kind == "mesh" && s.job.made.Kind == kindCharacter { // the rig Head can do without
				r.pushLocked(&assetStep{job: s.job, kind: "rig", avoid: map[string]bool{}})
			} else {
				r.failLocked(s.job, err)
			}
		default:
			if s.waited.After(s.began) {
				s.began = s.waited
			}
			r.took[m.lane()+" "+s.kind] = time.Since(s.began)
			if !slices.Contains(s.job.where, where) {
				s.job.where = append(s.job.where, where)
			}
			if s.kind == "draw" {
				s.job.drewOn = m.Device
			}
			r.advanceLocked(s, files, summary)
		}
		r.cond.Broadcast()
		r.mu.Unlock()
	}
}

// stepPart is how far an asset is, given how far one of its steps is.
func stepPart(s *assetStep, f float64) float64 {
	f = min(1, max(0, f))
	character := s.job.made.Kind == kindCharacter
	switch {
	case s.kind == "draw":
		return 0.2 * f
	case s.kind == "check":
		return 0.2
	case s.kind == "rig" && s.job.mesh != nil:
		return 0.85 + 0.15*f
	case s.kind == "rig":
		return 0.2 + 0.8*f
	case s.kind == "picture":
		return 0.25 * f
	case s.kind == "surface":
		return 0.95 * f
	case s.kind == "mesh" && character:
		return 0.2 + 0.65*f
	case s.kind == "mesh":
		return 0.25 + 0.65*f
	}
	return 0
}

func (r *assetRun) runStep(ctx context.Context, m assetMaker, s *assetStep, progress func(string, float64)) (files []StepFile, summary string, seen assetSeen, looked bool, err error) {
	j := s.job
	switch s.kind {
	case "draw":
		files, summary, err = r.run(ctx, m, m.Draw, assetInput(characterPicture(j.made.Look, m.Edits), nil, "pose.png", r.pose), progress)
	case "rig":
		files, summary, err = r.run(ctx, m, m.Rig, rigInput(j.made.Name, j.made.Picture, j.mesh), progress)
		summary = rigSays(summary, firstFile(files, isGLB)) // assets_rig.go
	case "picture":
		words, opts := assetPicture(j.made.assetAsk)
		if cut := j.made.Layer == layerBand || j.made.Layer == layerThing; cut { // assets_layers_words.go
			if words, opts = layerWords(j.made.assetAsk, j.redrawn); m.Avoids {
				opts["negative"] = layerNever(j.made.assetAsk)
			}
		}
		if j.corner {
			words = cornerPicture(j.made.assetAsk)
		}
		if j.shell {
			a := j.made.assetAsk
			a.Look = j.stuff.pictured(a.Look)
			if words, opts = assetPicture(a); j.corner {
				words = cornerPicture(a)
			}
		}
		files, summary, err = r.run(ctx, m, m.Image, assetInput(words, opts, "", nil), progress)
	case "surface":
		if s.own {
			files, summary, err = r.run(ctx, m, m.Surface, assetInput(surfaceWords(j.made.assetAsk), nil, "", nil), progress)
			break
		}
		words, opts := assetPicture(j.made.assetAsk)
		files, summary, err = r.run(ctx, m, m.Image, assetInput(words, opts, "", nil), progress)
	case "mesh":
		opts := map[string]any{"texture": false}
		if s.own {
			opts = map[string]any{"texture": true, "faces": ownTriangles[j.made.Kind]}
		} else if j.shell {
			opts["faces"] = 2 * coveredTriangles[j.made.Kind]
		}
		if j.made.Kind == kindCharacter { // as drawn: with its arms held out, a tool that stands things up straight tilted a knight by 10 degrees
			opts["upright"] = false
		}
		picture := j.made.Picture
		if j.alone != nil {
			picture = j.alone
		}
		files, summary, err = r.run(ctx, m, m.Mesh, assetInput("make a 3D mesh", opts, j.made.Name+".png", picture), progress)
		for i := range files {
			if err == nil && isGLB(files[i]) && boarded(files[i].Data) {
				err = errBoard // another computer's tool gets the picture
			}
			if s.own && isGLB(files[i]) {
				files[i].Data = paintUpright(files[i].Data)
			}
		}
	case "look":
		seen, looked = r.look(ctx, j.made.Kind, j.cut)
	case "check":
		if j.made.Kind == kindCharacter && r.check != nil && armsAsked(j.made.Look) <= 2 {
			seen.Count, looked = r.check(ctx, j.made.Picture)
		}
		if childLook(j) && r.dressed != nil {
			seen.Dressed, seen.Children = r.dressed(ctx, j.made.Picture)
		}
	}
	return
}

func firstFile(files []StepFile, ok func(StepFile) bool) []byte {
	for _, f := range files {
		if ok(f) {
			return f.Data
		}
	}
	return nil
}

func isPNG(f StepFile) bool { return sniffMIME(f.Name, f.Data) == "image/png" }
func isGLB(f StepFile) bool { return len(f.Data) > 20 && string(f.Data[:4]) == "glTF" }

func (r *assetRun) advanceLocked(s *assetStep, files []StepFile, summary string) {
	j := s.job
	switch s.kind {
	case "draw":
		if j.made.Picture = firstFile(files, isPNG); j.made.Picture == nil {
			r.failLocked(j, errors.New("the picture tool made no picture"))
			return
		}
		j.drawn++
		if r.check != nil && armsAsked(j.made.Look) <= 2 || childLook(j) {
			r.pushLocked(&assetStep{job: j, kind: "check", avoid: map[string]bool{}})
			return
		}
		r.drawnLocked(j)
	case "rig":
		glb := firstFile(files, isGLB)
		if glb == nil {
			r.failLocked(j, errors.New("the rigging tool made no model"))
			return
		}
		facts, err := readCharacterGLB(glb)
		if err != nil {
			r.failLocked(j, fmt.Errorf("its model can't be read: %w", err))
			return
		}
		j.made.Data, j.made.MIME = oneSided(glb), "model/gltf-binary"
		j.made.Facts = assetFacts{Size: [3]float64{0, facts.Height, 0}, Character: &facts}
		j.made.Poses = firstFile(files, func(f StepFile) bool { return strings.HasSuffix(strings.ToLower(f.Name), "_poses.png") })
		if i := strings.Index(summary, "Warning: "); i >= 0 {
			j.made.Warning = strings.TrimSpace(summary[i+len("Warning: "):])
		}
		if j.armsSay != "" {
			j.made.Warning = strings.TrimSpace(j.made.Warning + " " + j.armsSay)
		}
		r.doneLocked(j)
	case "picture":
		pic := firstFile(files, isPNG)
		if pic == nil {
			r.failLocked(j, errors.New("the picture tool made no picture"))
			return
		}
		j.made.Picture, j.part = pic, 0.25
		if childLook(j) {
			r.pushLocked(&assetStep{job: j, kind: "check", avoid: map[string]bool{}})
			return
		}
		r.picturedLocked(j)
	case "surface":
		pic := firstFile(files, isPNG)
		if pic == nil {
			r.failLocked(j, errors.New("the picture tool made no picture"))
			return
		}
		j.made.Picture, j.part, j.maps = pic, 0.95, nil
		if s.own {
			j.maps = files
		}
		if childLook(j) {
			r.pushLocked(&assetStep{job: j, kind: "check", avoid: map[string]bool{}})
			return
		}
		r.picturedLocked(j)
	case "mesh":
		j.mesh = firstFile(files, isGLB)
		if j.made.Kind == kindCharacter { // with none, the rig Head makes the shape
			r.pushLocked(&assetStep{job: j, kind: "rig", avoid: map[string]bool{}})
			return
		}
		if j.mesh == nil {
			r.failLocked(j, errors.New("the 3D tool made no mesh"))
			return
		}
		j.part, j.own, j.front = 0.9, s.own, s.front
		r.maybeFinishLocked(j)
	}
}

// drawnLocked goes on with a character once its drawing is there: to a 3D tool that makes a whole model of it, textures
// all round, where there is one and the rig Head takes it (modelsCharacters), else straight to the rig.
func (r *assetRun) drawnLocked(j *assetJob) {
	s := &assetStep{job: j, kind: "mesh", avoid: map[string]bool{}}
	if !modelsCharacters(r.makers) || !slices.ContainsFunc(r.makers, func(m assetMaker) bool { return s.canRun(m, r) }) {
		s.kind = "rig"
	}
	r.pushLocked(s)
}

// picturedLocked goes on with an asset once its picture is there: a flat one is done, a prop's is cut out for its mesh.
func (r *assetRun) picturedLocked(j *assetJob) {
	r.local.Add(1)
	switch j.made.Kind {
	case kindPlant, kindGround, kindWall, kindSky, kindPicture:
		go r.flat(j)
	default:
		go r.prepare(j)
	}
}

// lookedLocked takes what the vision model saw of a weapon or vehicle, then finishes it when
// its shape is there, queues its shape, or draws an angled vehicle once more.
func (r *assetRun) lookedLocked(j *assetJob, seen assetSeen, ok bool) {
	j.looking = false
	if ok {
		if j.made.Kind == kindVehicle && !seen.SideOn && !j.redrawn && !j.corner {
			j.redrawn, j.part = true, 0
			log.Printf("assets: %s was drawn at an angle, so it's drawn again", j.made.Name)
			r.pushLocked(&assetStep{job: j, kind: "picture", avoid: map[string]bool{}})
			return
		}
		j.facing, j.grip = seen.Facing, seen.Grip
	} else if j.made.Kind == kindWeapon || j.made.Kind == kindVehicle {
		j.unseen = true
	}
	if j.shaping {
		r.maybeFinishLocked(j)
		return
	}
	j.shaping = true
	r.pushLocked(&assetStep{job: j, kind: "mesh", avoid: map[string]bool{}})
}

// checkedLocked takes what the vision model counted on a character's drawing: one with
// extra arms is drawn again, by another computer when one can (the one that drew it may
// draw it the same way), up to characterRedraws times; then it's rigged.
func (r *assetRun) checkedLocked(j *assetJob, seen assetSeen, ok bool) {
	c, kind := seen.Count, drawsAs(j.made.Kind)
	if childLook(j) && r.notDressedLocked(j, kind, seen.Dressed, seen.Children) {
		return
	}
	if j.made.Kind != kindCharacter {
		r.picturedLocked(j)
		return
	}
	switch {
	case r.check == nil || armsAsked(j.made.Look) > 2:
	case !ok:
		log.Printf("assets: %s's drawing wasn't checked for extra arms: no vision model could look at it", j.made.Name)
		j.armsSay = "Its drawing wasn't checked for extra arms (no vision model could look at it then)."
	case c.extra() && j.drawn <= characterRedraws:
		log.Printf("assets: %s was drawn with %d arms and %d hands (counted by %s), so it's drawn again", j.made.Name, c.Arms, c.Hands, c.By)
		// Not onto this computer while an engine writes here (spare): it leaves drawing to others.
		avoid, spare := map[string]bool{}, r.spare != nil && r.spare()
		if slices.ContainsFunc(r.makers, func(o assetMaker) bool {
			return !o.Looker && o.Device != j.drewOn && o.has("draw") && !(o.Device == "" && spare)
		}) {
			avoid[j.drewOn] = true
		}
		j.part = 0
		r.pushLocked(&assetStep{job: j, kind: "draw", avoid: avoid})
		return
	case c.extra():
		log.Printf("assets: %s still has %d arms and %d hands after %d drawings (counted by %s); rigging the last", j.made.Name, c.Arms, c.Hands, j.drawn, c.By)
		j.armsSay = fmt.Sprintf("It was drawn %d times and each drawing had extra arms or hands (the last, %d arms and %d hands), so the model may have them too.", j.drawn, c.Arms, c.Hands)
	default:
		j.armsSay = ""
	}
	r.drawnLocked(j)
}

// prepare cuts a prop's picture out and queues a look at it, or its mesh.
func (r *assetRun) prepare(j *assetJob) {
	defer r.local.Done()
	var alone []byte
	img, _, err := cutOut(j.made.Picture, true)
	if r.lift != nil && !evenBackdrop(j.made.Picture) {
		if l, lerr := r.lift(r.ctx, j.made.Picture); lerr == nil {
			img, alone, err = l.clear, l.plain, nil
		}
	}
	var cut []byte
	if err == nil {
		cut, err = encodePNG(img)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		r.failLocked(j, err)
		return
	}
	j.cut, j.alone = cut, alone
	j.looking = (j.made.Kind == kindWeapon || j.made.Kind == kindVehicle) && r.look != nil
	// Its shape needn't wait for the look, unless that may have it drawn once more: another computer that's busy may
	// take minutes over a look, and the one that makes the shapes had nothing to do meanwhile (Dec 25 2026).
	if !j.looking || j.made.Kind == kindWeapon || j.corner || j.redrawn {
		j.shaping = true
		r.pushLocked(&assetStep{job: j, kind: "mesh", avoid: map[string]bool{}})
	}
	if j.looking {
		r.pushLocked(&assetStep{job: j, kind: "look", avoid: map[string]bool{}})
	}
}

// drawsAs is the step a kind of thing begins with.
func drawsAs(kind string) string {
	switch {
	case kind == kindCharacter:
		return "draw"
	case isSurface(kind):
		return "surface"
	}
	return "picture"
}

// flat finishes a plant (cards), a surface, the sky or a page's picture.
func (r *assetRun) flat(j *assetJob) {
	defer r.local.Done()
	made := j.made
	var err error
	switch made.Kind {
	case kindPlant:
		var img *image.NRGBA
		if img, err = cutPlant(made.Picture); err == nil {
			var width float64
			made.Data, width, err = cardGLB(made.Name, img, made.Size)
			made.MIME = "model/gltf-binary"
			made.Facts = assetFacts{Size: [3]float64{width, made.Size, width}, Triangles: 8}
		}
	case kindPicture:
		if made.Layer != "" {
			made, err = r.layered(j, made) // assets_layers.go
			break
		}
		var w, h int
		if made.Data, w, h, err = pageJPEG(made.Picture); err == nil {
			made.MIME, made.Facts.Pixels = "image/jpeg", [2]int{w, h}
		}
	case kindSky:
		made.Data, err = skyAround(made.Picture)
		made.MIME = "image/jpeg"
	default:
		made.MIME = "image/jpeg"
		if j.maps != nil {
			made.Data, made.Also, err = surfaceMade(j.maps)
		}
		if made.Data == nil { // drawn by a picture tool, or by one for materials that gave no maps
			made.Data, made.Also, made.Facts.Every, err = surfaceDrawn(made.Picture)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if errors.Is(err, errLayerAgain) {
		j.redrawn, j.part = true, 0
		log.Printf("assets: the layer %s was painted with a backdrop of its own, so it's painted once more", made.Name)
		r.pushLocked(&assetStep{job: j, kind: "picture", avoid: map[string]bool{}})
		return
	}
	if err != nil {
		r.failLocked(j, err)
		return
	}
	j.made = made
	r.doneLocked(j)
}

func (r *assetRun) maybeFinishLocked(j *assetJob) {
	if j.done || j.sizing || j.looking || j.mesh == nil || j.waitsForCoatLocked() {
		return
	}
	j.sizing = true
	r.local.Add(1)
	go r.size(j)
}

// size runs the Blender finisher on a prop's mesh, and lays a material on it when it's to have one.
func (r *assetRun) size(j *assetJob) {
	defer r.local.Done()
	r.mu.Lock()
	mesh, cut := j.mesh, j.cut
	r.mu.Unlock()
	if j.own && !j.judged && r.quiltWaits(j, mesh, cut) {
		return // it's finished once the material it gets instead is there
	}
	mesh, turned := standsRight(r.ctx, mesh, cut, r.wayUp) // assets_stands.go
	select {
	case r.blenders <- struct{}{}:
	case <-r.ctx.Done():
		return
	}
	defer func() { <-r.blenders }()
	r.mu.Lock()
	r.doing["blender"] = "finishing " + j.made.Name
	j.stepNow, j.onNow = "finish", "this computer"
	r.reportLocked(true)
	job := finishJob{Kind: j.made.Kind, Size: j.made.Size, Facing: j.facing, Grip: j.grip, Triangles: assetTriangles[j.made.Kind], Front: j.front}
	if j.own {
		job.Own = ownTriangles[j.made.Kind]
	}
	c := j.covered
	if c != nil && c.ready {
		job.Own, job.Bare, job.Triangles = 0, true, coveredTriangles[j.made.Kind]
	}
	r.mu.Unlock()
	glb, facts, err := r.finish(r.ctx, mesh, cut, job, nil)
	of := ""
	if err == nil && job.Bare {
		var on []byte
		if on, _, err = covered(glb, c.coat, true); err == nil {
			glb, of = on, c.stuff.words
		} else if r.ctx.Err() == nil { // it's painted, as it would have been
			log.Printf("assets: %s couldn't be covered with %s: %v", j.made.Name, c.stuff.words, err)
			if job.Bare, job.Triangles = false, assetTriangles[j.made.Kind]; j.own {
				job.Own = ownTriangles[j.made.Kind]
			}
			glb, facts, err = r.finish(r.ctx, mesh, cut, job, nil)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.doing, "blender")
	j.stepNow, j.onNow = "", ""
	defer r.cond.Broadcast()
	if r.ctx.Err() != nil {
		return
	}
	if err != nil {
		r.failLocked(j, fmt.Errorf("it couldn't be finished: %w", err))
		return
	}
	j.made.Data, j.made.MIME, j.made.Of = oneSided(glb), "model/gltf-binary", of
	j.made.Facts = assetFacts{Size: facts.Size, Triangles: facts.Triangles, Grip: facts.Grip}
	if facts.Outline < 0.45 {
		j.made.Warning = "the 3D shape doesn't match its picture well."
	}
	if turned != "" {
		j.made.Warning = strings.TrimSpace(j.made.Warning + " " + turned)
	}
	if of == "" && j.shell && !j.own {
		j.made.Warning = strings.TrimSpace(j.made.Warning + " no " + j.stuff.words + " could be made for it, so it's painted from its picture, and what that doesn't show is only roughly right.")
	} else if of == "" && j.quilt {
		j.made.Warning = strings.TrimSpace(j.made.Warning + " " + quiltNote)
	}
	if j.unseen {
		// Said, so whoever uses it knows (a running engine's memory isn't the vision model's).
		note := "the vision model didn't look at it (no room beside a running engine, or no answer), so "
		if j.made.Kind == kindWeapon {
			note += "it's assumed to point right in its picture and is centred on the origin, not held at its grip."
		} else if j.corner {
			note += "it's assumed to face right in its picture."
		} else {
			note += "it's assumed to face right in its picture, and it wasn't checked to be drawn side on."
		}
		j.made.Warning = strings.TrimSpace(j.made.Warning + " " + note)
	}
	r.doneLocked(j)
}

// quiltWaits looks whether the paint a thing came with is a patchwork, and has a material made for one that is and whose
// stuff is known. true when its finishing waits for that.
func (r *assetRun) quiltWaits(j *assetJob, mesh, cut []byte) (waits bool) {
	j.judged = true
	if !quilted(mesh) {
		return false
	}
	var seen itsStuff
	ok := false
	if _, _, named := coverFor(j.made.assetAsk); !named && r.stuffSeen != nil && !livingThing(j.made.assetAsk) {
		seen, ok = r.stuffSeen(r.ctx, cut)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil {
		return true
	}
	if waits = r.quiltLocked(j, seen, ok); waits {
		j.sizing = false
	}
	return waits
}

// quiltNote is what's said of a model that keeps such a paint.
const quiltNote = "its paint came out as a patchwork, and nothing says what it's made of: with a material named for it, it gets a real surface."

func (r *assetRun) doneLocked(j *assetJob) {
	if j.done {
		return
	}
	j.done, j.part = true, 1
	r.open--
	r.overLocked()
	if j.cover != nil { // a material for things that wait for it
		if r.keepCoat != nil {
			go r.keepCoat(j.cover.stuff, j.made)
		}
		r.coverMadeLocked(j)
	} else if r.onDone != nil {
		r.local.Add(1)
		go func() {
			defer r.local.Done()
			r.onDone(j)
		}()
	}
	r.reportLocked(true)
	r.cond.Broadcast()
}

func (r *assetRun) failLocked(j *assetJob, err error) {
	if j.done {
		return
	}
	j.done, j.err, j.part = true, err, 1
	r.open--
	if j.cover != nil {
		r.coverMadeLocked(j)
	} else {
		r.coatsNobodyWantsLocked()
	}
	r.overLocked()
	r.reportLocked(true)
	r.cond.Broadcast()
}

// assetState is how one asked-for asset is going (asset_status).
type assetState struct {
	Name, Kind string
	Done       bool
	Err        error
	Part       float64
	Step, On   string   // what's being done to it now and where ("" while it waits)
	Where      []string // the computers that made it
}

// States is how each asset is going now, in the order asked (none before Make starts).
func (r *assetRun) States() []assetState {
	r.setup()
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]assetState, 0, len(r.jobs))
	for _, j := range r.jobs {
		s := assetState{Name: j.made.Name, Kind: j.made.Kind, Done: j.done, Err: j.err, Part: j.part,
			Step: j.stepNow, On: j.onNow, Where: append([]string(nil), j.where...)}
		if !j.done && s.Step == "" && j.mesh != nil && j.waitsForCoatLocked() {
			s.Step, s.On = "coat", firstNonEmpty(j.covered.job.onNow, "the first computer that's free")
		}
		out = append(out, s)
	}
	return out
}

// reportLocked tells the window how far it all is and who is doing what.
func (r *assetRun) reportLocked(now bool) {
	if r.progress == nil || !now && time.Since(r.last) < time.Second {
		return
	}
	r.last = time.Now()
	done, part := 0, 0.0
	for _, j := range r.jobs {
		if j.done {
			done++
		}
		part += j.part
	}
	var doing []string
	for _, d := range r.doing {
		doing = append(doing, d)
	}
	slices.Sort(doing)
	msg := fmt.Sprintf("Making %s, %d done", plural(len(r.jobs), "asset"), done)
	if len(r.jobs) == 1 {
		msg = "Making the " + r.jobs[0].made.Name
	}
	if len(doing) > 0 {
		msg += ": " + strings.Join(doing, ", ")
	}
	r.progress(msg+"…", part/float64(max(1, len(r.jobs))))
}

// ---------- the vision model's look ----------

const assetLookPrompt = "You look at one object cut out of a product photo, on grey. Reply with JSON only."

// assetSeen is what the vision model saw of a weapon or vehicle in its picture.
type assetSeen struct {
	Facing string // left, right or up: where its front or tip points
	Grip   *[2]float64
	SideOn bool // drawn exactly from the side
	// Count is what a check counted on a character's drawing (a "check" step).
	Count characterCount
	// Dressed: every child in it is; Children: a vision model could look (pictures_children.go).
	Dressed, Children bool
}

// looksFor has pictures and models that are being made looked at, where something can: this computer's vision model or one
// another computer lends.
func (a *App) looksFor(run *assetRun, scope pluginScope) {
	if !a.canCheckCharacters(scope) {
		return
	}
	run.lookRoom = a.lookRoom
	run.look = func(ctx context.Context, kind string, cut []byte) (assetSeen, bool) {
		return a.lookAtAsset(ctx, scope, kind, cut)
	}
	run.check = func(ctx context.Context, drawing []byte) (characterCount, bool) {
		return a.checkCharacter(ctx, scope, drawing)
	}
	run.dressed = func(ctx context.Context, pic []byte) (bool, bool) { return a.childrenDressed(ctx, scope, pic) }
	run.wayUp = func(ctx context.Context, sheet []byte) (int, bool) { return a.askWay(ctx, scope, sheet) }
}

// lookRoom says whether the vision model could look now beside what runs here: it's
// loaded already, or there's room in memory for it (with none, a look gives up at once).
func (a *App) lookRoom() bool {
	m, ok := a.describeModel()
	if !ok || a.ollama == nil || !a.ollama.Running() || a.modelInUse(m) {
		return true
	}
	if a.engines.AnyRunning() {
		// Beside an engine the GPU lane finishing its step makes no room (the memory is the
		// engine's), so the look goes now and lookAtAsset decides who can.
		return true
	}
	room, _ := a.roomToLoad(m.SizeBytes)
	return room
}

// assetQuestion is what a vision model is asked about a weapon or vehicle in its picture.
func assetQuestion(kind string) pictureQuestion {
	q := pictureQuestion{system: assetLookPrompt, purpose: "Seeing which way a " + kind + " points", keep: "1m", wait: 2 * time.Minute,
		ask:    "This is a vehicle, cut out onto grey. Which way does its front point in the picture: left or right? And is it seen exactly from the side (side_on true), or at an angle that shows its front or back face too (side_on false)?",
		schema: json.RawMessage(`{"type":"object","properties":{"points":{"type":"string","enum":["left","right"]},"side_on":{"type":"boolean"}},"required":["points","side_on"]}`)}
	if kind == kindWeapon {
		q.ask = "This is a weapon seen from the side, cut out onto grey. Which way does its tip or muzzle point: left, right or up? And where would the right hand hold it (pistol grip or handle)? Give grip_x and grip_y as fractions of the picture's width and height from its top left corner."
		q.schema = json.RawMessage(`{"type":"object","properties":{"points":{"type":"string","enum":["left","right","up"]},"grip_x":{"type":"number"},"grip_y":{"type":"number"}},"required":["points","grip_x","grip_y"]}`)
	}
	return q
}

// lookAtAsset asks a vision model which way a weapon or vehicle points in its picture, where a hand holds a weapon, and
// whether a vehicle was drawn side on: this computer's, or, where that has no room (beside a big engine that's writing), one
// another computer lends. Only this one's was asked until Dec 25 2026, and what nobody had looked at was taken to point
// right: of four vehicles drawn that day "pointing towards the lower right", an excavator pointed left.
func (a *App) lookAtAsset(ctx context.Context, scope pluginScope, kind string, cut []byte) (seen assetSeen, ok bool) {
	ok = a.askOfPicture(ctx, scope, cut, assetQuestion(kind), func(reply, _ string) (read bool) {
		seen, read = readAssetSeen(reply)
		return read
	})
	return seen, ok
}

// readAssetSeen reads the vision model's answer.
func readAssetSeen(reply string) (assetSeen, bool) {
	var ans struct {
		Points string   `json:"points"`
		X      *float64 `json:"grip_x"`
		Y      *float64 `json:"grip_y"`
		SideOn *bool    `json:"side_on"`
	}
	if !extractJSON(reply, &ans) || !slices.Contains([]string{"left", "right", "up"}, ans.Points) {
		return assetSeen{}, false
	}
	seen := assetSeen{Facing: ans.Points, SideOn: ans.SideOn == nil || *ans.SideOn}
	if ans.X != nil && ans.Y != nil && *ans.X >= 0 && *ans.X <= 1 && *ans.Y >= 0 && *ans.Y <= 1 {
		seen.Grip = &[2]float64{*ans.X, *ans.Y}
	}
	return seen, true
}

func toNRGBA(src image.Image) *image.NRGBA {
	if n, ok := src.(*image.NRGBA); ok {
		return n
	}
	out := image.NewNRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	draw.Draw(out, out.Rect, src, src.Bounds().Min, draw.Src)
	return out
}
