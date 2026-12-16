package main

// chimera vmc …: the visual memory's commands (vmc.go), so any tool can use it: the machine-modelling skill
// in Claude Code, a person in a terminal, Chimera's own tests (runVMCCLI runs in the same process).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const vmcUsage = `chimera vmc: a visual memory for long visual work (ChimeraVMC)

  chimera vmc init <project> --subject PATH [--kind K] [--dir D] [--view SPEC]... [--target VIEW=PICTURE[,outline=MASK]]...
                   [--size N] [--blender PATH] [--main VIEW] [--passes clay,ids,parts,look] [--seed N]
                   [--cube METRES | --grid off] [--again] [--json]
      start a visual memory of the subject (a .blend, a Blender script, a page, a 3D model or a picture):
      its views, then round 0. --again starts it again, the old one moved aside. A Blender subject gets a
      cube grid: cubes of a sixteenth of round 0's longest side (--cube sets their side), fixed from then
      on, measured every round; --grid off leaves it out.
  chimera vmc snap <project> [--dir D] [--asked WORDS] [--asked-parts A,B] [--markup PICTURE [--markup-view VIEW]]
                   [--note FILE|-] [--ratchet] [--force] [--blender PATH] [--json]
      keep, render and measure the subject as it is now: a round, compared with the one before, settled,
      and the brief rebuilt. When nothing changed and nothing new was asked, no round (--force makes one).
      A Blender subject renders with the Blender the visual memory names when Chimera finds that one
      itself (--blender gives another for this snap).
  chimera vmc brief <project> [--dir D] [--formula qwen|claude|words] [--tokens N] [--json]
      rebuild the brief and print it, then its pictures' paths
  chimera vmc settle <project> <part> [--dir D] [--key K --want V --tol T] [--why WORDS]
  chimera vmc unsettle <project> <part> [--dir D]
      settle a part by hand (as it is now, or a value), or take its settlements away
  chimera vmc keep-empty <project> --name WORDS (--box x0,y0,z0,x1,y1,z1 | --between A,B) [--why WORDS] [--dir D]
      keep a space empty (the cube grid's cubes inside a box in metres, or the empty cubes between two
      parts): a later round that fills it is a broken settlement. unsettle empty:NAME frees it.
  chimera vmc target <project> --view V --image PICTURE [--outline MASK] [--note WORDS] [--dir D]
      pin the picture a view should look like (a mask's white is the thing)
  chimera vmc show <project> [--dir D] [--round N] [--compare A B] --out PNG
      a picture for a person: a round's views, or two rounds side by side
  chimera vmc show <project> [--dir D] [--round N] --grid | --heat
      the cube grid as maps, a layer a height: how full each cube is (--grid), or how many rounds each cube
      changed in (--heat)

The visual memory is kept in <project>/.vmc, or in --dir (relative to the project). A view (--view) is
three-quarter, blender-front, blender-right, blender-top, desktop, phone, full or picture; camera=OBJECT for
a camera in the .blend (another word is taken as a camera's name too); section=SELECTOR for a part of a
page; NAME=WIDTHxHEIGHT for a page's viewport; any of them with @WIDTHxHEIGHT after it for its size. A
page's full view is taken WIDTH wide and keeps at most HEIGHT of the page (1440x4000 unless given), a
section is cut from the page as a window that size shows it (1440x900), and a viewport under 768 pixels
wide is taken as a phone's.
With --json, init and snap print the round as JSON, with "fresh": false when a snap made no round.

Exit codes: 0 done, 1 an error (said on standard error), 3 a snap found a broken settlement.
`

// runVMCCLI is chimera vmc …. It gives the exit code: 0 done, 1 an error (its words on stderr), 3 a snap
// that found a broken settlement.
func runVMCCLI(args []string, stdout, stderr io.Writer) int {
	return runVMCCLIWith(args, os.Stdin, stdout, stderr)
}

// runVMCCLIWith is runVMCCLI reading standard input (--note -) from stdin.
func runVMCCLIWith(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, vmcUsage)
		return 1
	}
	// Ctrl-C stops a snap cleanly: the round it was making is removed (a kill does no harm either: the
	// next snap removes it).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	cmd, rest := args[0], args[1:]
	var code int
	var err error
	switch cmd {
	case "init":
		code, err = vmcInitCLI(ctx, rest, stdout, stderr)
	case "snap":
		code, err = vmcSnapCLI(ctx, rest, stdin, stdout, stderr)
	case "brief":
		code, err = vmcBriefCLI(ctx, rest, stdout, stderr)
	case "settle":
		code, err = vmcSettleCLI(ctx, rest, stdout, stderr, false)
	case "unsettle":
		code, err = vmcSettleCLI(ctx, rest, stdout, stderr, true)
	case "target":
		code, err = vmcTargetCLI(ctx, rest, stdout, stderr)
	case "keep-empty":
		code, err = vmcKeepEmptyCLI(ctx, rest, stdout, stderr)
	case "show":
		code, err = vmcShowCLI(rest, stdout, stderr)
	case "help", "-h", "-help", "--help":
		fmt.Fprint(stdout, vmcUsage)
		return 0
	default:
		fmt.Fprintf(stderr, "chimera vmc: there's no command %q\n\n%s", cmd, vmcUsage)
		return 1
	}
	switch {
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprint(stdout, vmcUsage)
		return 0
	case errors.Is(err, errVMCSaid):
		return 1
	case err != nil:
		// An error can quote a name from the visual memory's files (a part's, a path): shown as vmcShown says, so
		// it can't make a line of its own (a BROKEN line a tool reads) or reach the terminal as an escape.
		fmt.Fprintf(stderr, "chimera vmc %s: %s\n", cmd, breakTurnCodes(vmcShown(err.Error())))
		return 1
	}
	return code
}

// vmcSayNotes prints what reading the visual memory found and went round (VMCLedger.Notes), on standard
// error.
func vmcSayNotes(l *VMCLedger, stderr io.Writer) {
	for _, n := range l.Notes() {
		fmt.Fprintf(stderr, "Note: %s\n", breakTurnCodes(n))
	}
}

// errVMCSaid is an error the flag package has said already.
var errVMCSaid = errors.New("said already")

func vmcFlags(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("chimera vmc "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprintln(stderr, "chimera vmc help shows the commands and their flags.") }
	return fs
}

// vmcParseArgs parses args with flags and words in any order (Go's flag package stops at the first word),
// and gives the words.
func vmcParseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var words []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, errVMCSaid
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return words, nil
		}
		words = append(words, rest[0])
		args = rest[1:]
	}
}

// vmcStrings is a flag given again for more.
type vmcStrings []string

func (s *vmcStrings) String() string     { return strings.Join(*s, " ") }
func (s *vmcStrings) Set(v string) error { *s = append(*s, v); return nil }

func vmcInitCLI(ctx context.Context, args []string, stdout, stderr io.Writer) (int, error) {
	fs := vmcFlags("init", stderr)
	subject := fs.String("subject", "", "the file to keep a visual memory of")
	kind := fs.String("kind", "", "blend, script, glb, page or picture (default: told by the subject)")
	dir := fs.String("dir", "", "the visual memory's folder (default <project>/.vmc; relative to the project)")
	var views, targets vmcStrings
	fs.Var(&views, "view", "a view to render (chimera vmc help says which); again for more")
	fs.Var(&targets, "target", "VIEW=PICTURE[,outline=MASK]: what a view should look like; again for more")
	size := fs.Int("size", 0, "a view's longest side in pixels (default 1024)")
	blender := fs.String("blender", "", "the Blender to render with (default: the one Chimera finds)")
	mainView := fs.String("main", "", "the view the brief leads with (default: the first)")
	passes := fs.String("passes", "", "the passes rendered, of clay,ids,parts,look (default: the subject's)")
	seed := fs.Int("seed", 0, "the seed a script's randomness gets")
	again := fs.Bool("again", false, "start again: a visual memory already there is moved aside")
	cube := fs.Float64("cube", 0, "the cube grid's cubes' side in metres (default: a sixteenth of round 0's longest side)")
	grid := fs.String("grid", "on", "on, or off to leave the cube grid out")
	asJSON := fs.Bool("json", false, "print round 0 as JSON")
	words, err := vmcParseArgs(fs, args)
	if err != nil {
		return 1, err
	}
	if len(words) != 1 {
		return 1, errors.New("give the project folder, once")
	}
	proj, err := vmcProjectDir(words[0])
	if err != nil {
		return 1, err
	}
	rel, err := vmcCLISubject(proj, *subject)
	if err != nil {
		return 1, err
	}
	rig := VMCRig{Kind: *kind, Subject: rel, Size: *size, Main: *mainView, Seed: *seed}
	switch strings.ToLower(strings.TrimSpace(*grid)) {
	case "on", "":
	case "off":
		rig.GridOff = true
	default:
		return 1, fmt.Errorf("--grid is on or off, not %q", *grid)
	}
	if *cube != 0 {
		if rig.GridOff {
			return 1, errors.New("--cube sets the grid's cubes, and --grid off leaves the grid out: give one of them")
		}
		if !vmcFinite(*cube) || *cube <= 0 {
			return 1, fmt.Errorf("--cube is a cube's side in metres, above zero, not %v", *cube)
		}
		rig.GridCube = *cube
	}
	sections := 0
	for _, s := range views {
		v, err := vmcParseView(s, &sections)
		if err != nil {
			return 1, err
		}
		rig.Views = append(rig.Views, v)
	}
	if *passes != "" {
		rig.Passes = vmcSplitList(*passes)
	}
	for _, s := range targets {
		t, err := vmcParseTarget(s, proj)
		if err != nil {
			return 1, err
		}
		rig.Targets = append(rig.Targets, t)
	}
	if *blender != "" {
		if rig.Blender, err = filepath.Abs(*blender); err != nil {
			return 1, err
		}
	}
	var l *VMCLedger
	aside := ""
	if *again {
		l, aside, err = StartVMCAgain(ctx, proj, *dir, rig)
	} else {
		l, err = InitVMC(ctx, proj, *dir, rig)
	}
	if err != nil {
		return 1, err
	}
	r0, err := l.Round(0)
	if err != nil {
		return 1, err
	}
	if *asJSON {
		return 0, vmcPrintJSON(stdout, vmcRoundJSON{r0, true})
	}
	if aside != "" {
		fmt.Fprintf(stdout, "The visual memory that was there is now in %s.\n", aside)
	}
	fmt.Fprint(stdout, vmcInitWords(l, r0))
	return 0, nil
}

func vmcSnapCLI(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	fs := vmcFlags("snap", stderr)
	dir := fs.String("dir", "", "the visual memory's folder (default <project>/.vmc; relative to the project)")
	asked := fs.String("asked", "", "the person's words this round answers")
	askedParts := fs.String("asked-parts", "", "the parts the person asked about, A,B")
	markup := fs.String("markup", "", "the person's markup: a picture drawn over a view of the last round")
	markupView := fs.String("markup-view", "", "the view the markup is drawn over (default: the main view)")
	note := fs.String("note", "", "the model's note on what it changed: a file, or - for standard input")
	ratchet := fs.Bool("ratchet", false, "keep the round only if it doesn't go backwards")
	force := fs.Bool("force", false, "make a round even when nothing changed and nothing new was asked")
	blender := fs.String("blender", "", "the Blender to render this snap with (default: the one the visual memory names, if Chimera finds it)")
	asJSON := fs.Bool("json", false, "print the round as JSON")
	words, err := vmcParseArgs(fs, args)
	if err != nil {
		return 1, err
	}
	if len(words) != 1 {
		return 1, errors.New("give the project folder, once")
	}
	proj, err := vmcProjectDir(words[0])
	if err != nil {
		return 1, err
	}
	l, err := OpenVMC(proj, *dir)
	if err != nil {
		return 1, err
	}
	opts := VMCSnapOpts{Asked: VMCAsked{Words: *asked, Parts: vmcSplitList(*askedParts)}, Ratchet: *ratchet, Force: *force}
	if *blender != "" {
		if opts.Blender, err = filepath.Abs(*blender); err != nil {
			return 1, err
		}
	}
	switch {
	case *markup != "":
		view := *markupView
		if view == "" {
			view = l.Rig.Main
		}
		opts.Markups = map[string]string{view: vmcCLIFile(proj, *markup)}
	case *markupView != "":
		return 1, errors.New("--markup-view goes with --markup")
	}
	if *note != "" {
		if opts.Note, err = vmcReadNote(*note, proj, stdin); err != nil {
			return 1, err
		}
	}
	r, err := l.Snap(ctx, opts)
	if err != nil {
		vmcSayNotes(l, stderr)
		return 1, err
	}
	if !r.Fresh {
		vmcSayNotes(l, stderr) // a fresh round says them in its own notes
	}
	code := 0
	if len(r.Broken) > 0 {
		code = 3
		for _, b := range r.Broken {
			fmt.Fprintln(stderr, vmcBrokenWordsIn(l, r, b))
		}
	}
	if *asJSON {
		return code, vmcPrintJSON(stdout, vmcRoundJSON{r, r.Fresh})
	}
	fmt.Fprint(stdout, vmcRoundWords(l, r))
	return code, nil
}

// vmcRoundJSON is a round as --json prints it, with whether this command made it: "fresh" is false when a
// snap found nothing changed and nothing new asked and gave the last round back (the words say "Nothing
// changed since round N"; a tool reading the JSON has only this). The round's own JSON never holds it.
type vmcRoundJSON struct {
	VMCRound
	Fresh bool `json:"fresh"`
}

func vmcBriefCLI(ctx context.Context, args []string, stdout, stderr io.Writer) (int, error) {
	fs := vmcFlags("brief", stderr)
	dir := fs.String("dir", "", "the visual memory's folder (default <project>/.vmc; relative to the project)")
	formula := fs.String("formula", "", "whom the brief is for: qwen or claude (models that see), or words (no pictures)")
	tokens := fs.Int("tokens", 0, "the most the brief's pictures may take, in tokens (default 1500)")
	asJSON := fs.Bool("json", false, "print the brief as JSON")
	words, err := vmcParseArgs(fs, args)
	if err != nil {
		return 1, err
	}
	if len(words) != 1 {
		return 1, errors.New("give the project folder, once")
	}
	l, err := OpenVMC(words[0], *dir)
	if err != nil {
		return 1, err
	}
	var budget *VMCBudget
	if *formula != "" || *tokens != 0 {
		b := l.Budget()
		switch *formula {
		case "":
		case "qwen", "claude":
			b.Formula, b.Sees = *formula, true
		case "words":
			b.Formula, b.Sees = "words", false
		default:
			return 1, fmt.Errorf("the formula is qwen, claude or words, not %q", *formula)
		}
		if *tokens < 0 {
			return 1, errors.New("--tokens can't be below zero")
		}
		if *tokens > 0 {
			b.MaxTokens = *tokens
		}
		budget = &b
	}
	out, err := l.RebuildBrief(ctx, budget)
	vmcSayNotes(l, stderr)
	if err != nil {
		return 1, err
	}
	if *asJSON {
		return 0, vmcPrintJSON(stdout, out)
	}
	fmt.Fprint(stdout, out.Text)
	if !strings.HasSuffix(out.Text, "\n") {
		fmt.Fprintln(stdout)
	}
	if len(out.Pictures) > 0 {
		fmt.Fprintln(stdout, "\nPictures:")
		for _, p := range out.Pictures {
			fmt.Fprintln(stdout, "  "+p)
		}
	}
	return 0, nil
}

func vmcSettleCLI(ctx context.Context, args []string, stdout, stderr io.Writer, unsettle bool) (int, error) {
	name := "settle"
	if unsettle {
		name = "unsettle"
	}
	fs := vmcFlags(name, stderr)
	dir := fs.String("dir", "", "the visual memory's folder (default <project>/.vmc; relative to the project)")
	var key, why *string
	var want, tol *float64
	if !unsettle {
		key = fs.String("key", "", "settle a value instead: dims.x, box.max.z, loc.y, angle.z…")
		want = fs.Float64("want", 0, "the value it should have")
		tol = fs.Float64("tol", 0, "how far from it is still right")
		why = fs.String("why", "", "the person's words")
	}
	words, err := vmcParseArgs(fs, args)
	if err != nil {
		return 1, err
	}
	if len(words) != 2 {
		return 1, errors.New("give the project folder and the part")
	}
	l, err := OpenVMC(words[0], *dir)
	if err != nil {
		return 1, err
	}
	part := words[1]
	defer vmcSayNotes(l, stderr)
	if unsettle {
		if err := l.Unsettle(ctx, part); err != nil {
			return 1, err
		}
		fmt.Fprintf(stdout, "%s isn't settled any more.\n", part)
		return 0, nil
	}
	if err := l.SettleByHand(ctx, part, *key, *want, *tol, *why); err != nil {
		return 1, err
	}
	if *key != "" {
		fmt.Fprintf(stdout, "%s's %s is settled at %g, within %g.\n", part, *key, *want, *tol)
		// A value that doesn't hold now is settled broken (the person's number to meet): say so, or the next
		// snap's BROKEN line comes as a surprise.
		for _, se := range l.Settled.Settled {
			if se.Part == part && strings.EqualFold(se.Key, strings.TrimSpace(*key)) && se.State == "broken" {
				fmt.Fprintln(stdout, "It isn't within that now, so it counts as broken until it is.")
			}
		}
	} else {
		fmt.Fprintf(stdout, "%s is settled as it is now.\n", part)
	}
	return 0, nil
}

func vmcTargetCLI(ctx context.Context, args []string, stdout, stderr io.Writer) (int, error) {
	fs := vmcFlags("target", stderr)
	dir := fs.String("dir", "", "the visual memory's folder (default <project>/.vmc; relative to the project)")
	view := fs.String("view", "", "the view the picture is for")
	image := fs.String("image", "", "the picture the view should look like")
	outline := fs.String("outline", "", "a mask of the thing in it: white is the thing")
	note := fs.String("note", "", "a word on it (a blueprint's scale, say)")
	words, err := vmcParseArgs(fs, args)
	if err != nil {
		return 1, err
	}
	if len(words) != 1 {
		return 1, errors.New("give the project folder, once")
	}
	if *view == "" || *image == "" {
		return 1, errors.New("--view and --image are needed")
	}
	proj, err := vmcProjectDir(words[0])
	if err != nil {
		return 1, err
	}
	l, err := OpenVMC(proj, *dir)
	if err != nil {
		return 1, err
	}
	mask := ""
	if *outline != "" {
		mask = vmcCLIFile(proj, *outline)
	}
	err = l.AddTarget(ctx, *view, vmcCLIFile(proj, *image), mask, *note)
	vmcSayNotes(l, stderr)
	if err != nil {
		return 1, err
	}
	t, _ := l.TargetFor(*view)
	fmt.Fprintf(stdout, "The view %s has a target now: %s.\n", *view, l.TargetPath(t))
	return 0, nil
}

func vmcShowCLI(args []string, stdout, stderr io.Writer) (int, error) {
	fs := vmcFlags("show", stderr)
	dir := fs.String("dir", "", "the visual memory's folder (default <project>/.vmc; relative to the project)")
	round := fs.Int("round", -1, "the round to show (default: the last)")
	compare := fs.String("compare", "", "two rounds side by side: A B")
	out := fs.String("out", "", "the PNG to write")
	gridMap := fs.Bool("grid", false, "print the cube grid as maps, a layer a height")
	heat := fs.Bool("heat", false, "print how many rounds each cube of the grid changed in")
	words, err := vmcParseArgs(fs, vmcJoinCompare(args))
	if err != nil {
		return 1, err
	}
	if len(words) != 1 {
		return 1, errors.New("give the project folder, once")
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if given["round"] && *round < 0 {
		return 1, fmt.Errorf("--round takes a round's number, 0 or more, not %d (without --round, the last round is shown)", *round)
	}
	if *gridMap || *heat {
		if *out != "" || *compare != "" {
			return 1, errors.New("--grid and --heat print maps: they don't take --out or --compare")
		}
		if *gridMap && *heat {
			return 1, errors.New("give --grid or --heat, not both")
		}
		l, err := OpenVMC(words[0], *dir)
		if err != nil {
			return 1, err
		}
		vmcSayNotes(l, stderr)
		text, err := vmcShowGrid(l, *round, *heat)
		if err != nil {
			return 1, err
		}
		fmt.Fprint(stdout, breakTurnCodes(text))
		return 0, nil
	}
	if *out == "" {
		return 1, errors.New("--out is needed: the PNG to write (or --grid, --heat for the cube grid's maps)")
	}
	a, b := -1, -1
	if *compare != "" {
		x, y, ok := strings.Cut(*compare, ",")
		if a, err = strconv.Atoi(strings.TrimSpace(x)); err != nil || !ok {
			return 1, errors.New("--compare takes two rounds: A B")
		}
		if b, err = strconv.Atoi(strings.TrimSpace(y)); err != nil || a < 0 || b < 0 {
			return 1, errors.New("--compare takes two rounds: A B")
		}
	}
	l, err := OpenVMC(words[0], *dir)
	if err != nil {
		return 1, err
	}
	dst, err := filepath.Abs(*out)
	if err != nil {
		return 1, err
	}
	if st, err := os.Stat(dst); err == nil && st.IsDir() {
		return 1, fmt.Errorf("--out is a folder (%s): give the PNG file to write, such as %s", dst, filepath.Join(dst, "round.png"))
	}
	if st, err := os.Stat(filepath.Dir(dst)); err != nil || !st.IsDir() {
		return 1, fmt.Errorf("there's no folder %s to write %s in", filepath.Dir(dst), filepath.Base(dst))
	}
	// The visual memory's folder is Chimera's own: a picture written there could take the place of one of
	// its records (vmc.json, a round's view).
	where := dst
	if real, err := filepath.EvalSymlinks(filepath.Dir(dst)); err == nil {
		where = filepath.Join(real, filepath.Base(dst))
	}
	if vmcInside(l.Dir, where) {
		return 1, fmt.Errorf("--out can't be inside the visual memory's folder (%s): Chimera keeps that one", l.Dir)
	}
	vmcSayNotes(l, stderr)
	if err := vmcShow(l, *round, a, b, dst); err != nil {
		return 1, err
	}
	fmt.Fprintf(stdout, "Wrote %s.\n", dst)
	return 0, nil
}

// vmcJoinCompare turns "--compare A B" into "--compare=A,B", for the flag package.
func vmcJoinCompare(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if (a == "--compare" || a == "-compare") && i+2 < len(args) && vmcIsInt(args[i+1]) && vmcIsInt(args[i+2]) {
			out = append(out, "--compare="+args[i+1]+","+args[i+2])
			i += 2
			continue
		}
		out = append(out, a)
	}
	return out
}

func vmcIsInt(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil
}

// vmcSplitList is "A, B,,C" as [A B C].
func vmcSplitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// vmcCLISubject is --subject as a path in the project (with slashes): first as given relative to the
// project, then relative to where the command runs (an absolute path either way), checked by vmcSafeRel.
func vmcCLISubject(proj, subject string) (string, error) {
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return "", errors.New("--subject is needed: the file to keep a visual memory of")
	}
	var inProject error
	if !filepath.IsAbs(subject) {
		if _, err := vmcSafeRel(proj, subject); err == nil {
			return filepath.ToSlash(filepath.Clean(subject)), nil
		} else {
			inProject = err
		}
	}
	abs, err := filepath.Abs(subject)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(abs); err == nil {
		dir := filepath.Dir(abs)
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			dir = real // links on the way to it resolved; the file itself is vmcSafeRel's to judge
		}
		rel, err := filepath.Rel(proj, filepath.Join(dir, filepath.Base(abs)))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("%s isn't inside the project folder %s", subject, proj)
		}
		if _, err := vmcSafeRel(proj, rel); err != nil {
			return "", err
		}
		return filepath.ToSlash(rel), nil
	}
	if inProject != nil {
		return "", inProject
	}
	return "", fmt.Errorf("there's no %s", subject)
}

// vmcCLIFile is a file named on the command line that's read (a target, a markup, a note): an absolute
// path, else relative to where the command runs, else relative to the project.
func vmcCLIFile(proj, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	abs, err := filepath.Abs(p)
	if err == nil && fileExists(abs) {
		return abs
	}
	if inProj := filepath.Join(proj, p); fileExists(inProj) {
		return inProj
	}
	if err != nil {
		return p
	}
	return abs
}

// vmcReadNote reads the model's note: a file, or standard input for "-".
func vmcReadNote(p, proj string, stdin io.Reader) (string, error) {
	var r io.Reader
	if p == "-" {
		r = stdin
	} else {
		f, err := os.Open(vmcCLIFile(proj, p))
		if err != nil {
			return "", fmt.Errorf("couldn't read the note: %v", err)
		}
		defer f.Close()
		r = f
	}
	b, err := io.ReadAll(io.LimitReader(r, vmcNoteMax+1))
	if err != nil {
		return "", fmt.Errorf("couldn't read the note: %v", err)
	}
	if len(b) > vmcNoteMax {
		return "", fmt.Errorf("the note is over %d KB", vmcNoteMax>>10)
	}
	return strings.TrimSpace(string(b)), nil
}

// vmcParseTarget reads --target VIEW=PICTURE[,outline=MASK].
func vmcParseTarget(spec, proj string) (VMCTarget, error) {
	view, rest, ok := strings.Cut(spec, "=")
	view, rest = strings.TrimSpace(view), strings.TrimSpace(rest)
	if !ok || view == "" || rest == "" {
		return VMCTarget{}, fmt.Errorf("--target is VIEW=PICTURE[,outline=MASK], not %q", spec)
	}
	image, outline, _ := strings.Cut(rest, ",outline=")
	t := VMCTarget{View: view, Image: vmcCLIFile(proj, strings.TrimSpace(image))}
	if outline = strings.TrimSpace(outline); outline != "" {
		t.Outline = vmcCLIFile(proj, outline)
	}
	return t, nil
}

var (
	vmcSizeRe     = regexp.MustCompile(`@(\d{2,5})x(\d{2,5})$`)
	vmcViewportRe = regexp.MustCompile(`^(\d{2,5})x(\d{2,5})$`)
)

// vmcParseView reads a --view: a view's name (three-quarter, blender-front, blender-right, blender-top,
// desktop, phone, full, picture; another word is a camera in the .blend), camera=OBJECT,
// section=SELECTOR (numbered in the order given) or NAME=WIDTHxHEIGHT (a page's viewport), each with an
// optional @WIDTHxHEIGHT after it.
func vmcParseView(spec string, sections *int) (VMCView, error) {
	s := strings.TrimSpace(spec)
	w, h := 0, 0
	if m := vmcSizeRe.FindStringSubmatch(s); m != nil {
		w, _ = strconv.Atoi(m[1])
		h, _ = strconv.Atoi(m[2])
		s = strings.TrimSpace(strings.TrimSuffix(s, m[0]))
	}
	if rest, ok := strings.CutPrefix(s, "camera:"); ok && !strings.Contains(s, "=") {
		s = "camera=" + rest // "camera:CAM_014" is the same as "camera=CAM_014", a slip easily made
	}
	key, val, hasEq := strings.Cut(s, "=")
	key, val = strings.TrimSpace(key), strings.TrimSpace(val)
	var v VMCView
	switch {
	case s == "":
		return VMCView{}, errors.New("--view needs a view")
	case hasEq && key == "camera" && val != "":
		v = VMCView{Name: vmcPlainName(val), Kind: "camera", From: val}
	case hasEq && key == "section" && val != "":
		*sections++
		v = VMCView{Name: fmt.Sprintf("section-%d", *sections), Kind: "section", From: val}
	case hasEq && key != "" && vmcViewportRe.MatchString(val):
		m := vmcViewportRe.FindStringSubmatch(val)
		name := key
		if name == "viewport" {
			name = "viewport-" + val
		}
		v = VMCView{Name: vmcPlainName(name), Kind: "viewport"}
		v.Width, _ = strconv.Atoi(m[1])
		v.Height, _ = strconv.Atoi(m[2])
	case hasEq:
		return VMCView{}, fmt.Errorf("%q isn't a view (chimera vmc help says what is)", spec)
	default:
		switch s {
		case "three-quarter":
			v = VMCView{Name: s, Kind: "persp"}
		case "blender-front", "blender-right", "blender-top":
			v = VMCView{Name: s, Kind: "ortho"}
		case "desktop":
			v = VMCView{Name: s, Kind: "viewport", Width: 1440, Height: 900}
		case "phone":
			v = VMCView{Name: s, Kind: "viewport", Width: 390, Height: 844}
		case "full":
			v = VMCView{Name: s, Kind: "full"}
		case "picture":
			v = VMCView{Name: s, Kind: "picture"}
		default:
			v = VMCView{Name: vmcPlainName(s), Kind: "camera", From: s}
		}
	}
	if w > 0 && h > 0 {
		v.Width, v.Height = w, h
	}
	return v, nil
}

// vmcPrintJSON prints v as indented JSON.
func vmcPrintJSON(w io.Writer, v any) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := w.Write(b.Bytes())
	return err
}

// ---------- words for a person ----------

func vmcKindWords(kind string) string {
	switch kind {
	case "blend":
		return "a .blend"
	case "script":
		return "a Blender script"
	case "glb":
		return "a 3D model"
	case "page":
		return "a page"
	case "picture":
		return "a picture"
	}
	return kind
}

func vmcInitWords(l *VMCLedger, r VMCRound) string {
	r = vmcShownRound(r)
	var b strings.Builder
	fmt.Fprintf(&b, "Visual memory of %s (%s), round 0, in %s.\n", vmcShown(l.Rig.Subject), vmcKindWords(l.Rig.Kind), vmcShown(l.Dir))
	var views []string
	for _, v := range l.Rig.Views {
		if v.Width > 0 && v.Height > 0 {
			views = append(views, fmt.Sprintf("%s (%d × %d)", v.Name, v.Width, v.Height))
		} else {
			views = append(views, v.Name)
		}
	}
	fmt.Fprintf(&b, "Views: %s. Passes: %s. The brief leads with %s.\n", strings.Join(views, ", "), strings.Join(l.Rig.Passes, ", "), l.Rig.Main)
	if l.Rig.Blender != "" {
		v := l.Rig.BlenderVersion
		if v == "" {
			v = "version unknown"
		}
		fmt.Fprintf(&b, "Blender: %s (%s).\n", vmcShown(l.Rig.Blender), vmcShown(v))
	}
	for _, t := range l.Rig.Targets {
		fmt.Fprintf(&b, "Target for %s: %s.\n", t.View, t.Image)
	}
	if s := vmcScoreWords(r.Score); s != "" {
		fmt.Fprintf(&b, "Score: %s.\n", s)
	}
	for _, n := range r.Notes {
		fmt.Fprintf(&b, "Note: %s\n", n)
	}
	fmt.Fprintf(&b, "Brief: %s\n", vmcShown(l.BriefPath()))
	return breakTurnCodes(b.String())
}

func vmcRoundWords(l *VMCLedger, r VMCRound) string {
	raw := r
	r = vmcShownRound(r)
	subject := vmcShown(l.Rig.Subject)
	var b strings.Builder
	if !r.Fresh {
		fmt.Fprintf(&b, "Nothing changed since round %d and nothing new was asked, so no round was made (--force makes one).\n", r.N)
	} else {
		what := "nothing measured changed"
		regions := 0
		for _, rs := range r.Regions {
			regions += len(rs)
		}
		switch n := len(r.Changes); {
		case n == 1:
			what = "1 change"
		case n > 1:
			what = fmt.Sprintf("%d changes", n)
		case regions > 0 && l.Rig.Kind == "picture":
			what = "the picture changed in " + plural(regions, "place")
		case regions > 0:
			what = "no part's measurements changed, but the pictures did in " + plural(regions, "place")
		}
		fmt.Fprintf(&b, "Round %d of %s, compared with round %d: %s.\n", r.N, subject, r.Base, what)
		for _, c := range r.Changes {
			line := c.Part + ": " + c.Words
			if c.Words == "" {
				line = c.Part + ": " + c.Kind
			}
			if c.Asked {
				line += " (asked)"
			} else if c.With != "" {
				line += " (with the asked " + c.With + ")"
			}
			if c.Followed != "" && !strings.Contains(c.Words, c.Followed) {
				line += " (moved with " + c.Followed + ")"
			}
			fmt.Fprintf(&b, "  %s\n", line)
		}
	}
	for _, br := range raw.Broken {
		fmt.Fprintln(&b, vmcBrokenWordsIn(l, raw, br))
	}
	if r.Fresh {
		for _, line := range vmcCubesLines(l.Rig.Grid, r) {
			fmt.Fprintln(&b, line)
		}
		all, _ := l.AllRounds()
		shown := make([]VMCRound, len(all))
		for i, o := range all {
			shown[i] = vmcShownRound(o)
		}
		for _, line := range vmcBackForthLines(l.Rig.Grid, r, shown) {
			fmt.Fprintln(&b, line)
		}
		for _, line := range vmcBackForthAskedLines(l.Rig.Grid, r) {
			fmt.Fprintln(&b, line)
		}
	}
	if len(r.Settled) > 0 && !r.Rejected { // a round the ratchet put back settled nothing
		fmt.Fprintf(&b, "Settled now: %s.\n", strings.Join(r.Settled, ", "))
	}
	if r.Rejected {
		fmt.Fprintln(&b, "The ratchet didn't keep this round: the next one is compared with the last round kept.")
	}
	if s := vmcScoreWords(r.Score); s != "" {
		fmt.Fprintf(&b, "Score: %s.\n", s)
	}
	for _, n := range r.Notes {
		fmt.Fprintf(&b, "Note: %s\n", n)
	}
	fmt.Fprintf(&b, "Brief: %s\n", vmcShown(l.BriefPath()))
	if l.Dir != "" {
		fmt.Fprintf(&b, "The visual memory takes %s on disk.\n", humanBytes(l.Size()))
	}
	return breakTurnCodes(b.String())
}

// vmcShownBroken is a broken settlement with its names and words shown as vmcShown says.
func vmcShownBroken(b VMCBroken) VMCBroken {
	return vmcShownRound(VMCRound{Broken: []VMCBroken{b}}).Broken[0]
}

func vmcBrokenWords(b VMCBroken) string {
	b = vmcShownBroken(b)
	if b.Empty != "" {
		return breakTurnCodes(strings.SplitN(vmcEmptyBrokenLine(b, VMCRound{}), "\n", 2)[0])
	}
	change := b.Change
	if change == "" {
		change = "changed"
	}
	s := fmt.Sprintf("BROKEN: %s %s, unasked. It was settled in round %d", b.Part, change, b.Since)
	if b.Request != "" {
		s += fmt.Sprintf(" (%q)", b.Request)
	}
	s += "."
	if b.Back {
		s += " It's back toward the state the person rejected."
	}
	return breakTurnCodes(s)
}

// vmcBrokenWordsIn is a broken settlement as a snap says it, knowing the round: a break from an earlier round
// that still stands says since when (this round didn't change the part), and a part the request named (a
// settlement by hand, which a request doesn't free) isn't called unasked.
func vmcBrokenWordsIn(l *VMCLedger, r VMCRound, b VMCBroken) string {
	// Everything quoted shown as vmcShown says, all the same way, so the lookups below still match.
	r, b = vmcShownRound(r), vmcShownBroken(b)
	if b.Empty != "" {
		return breakTurnCodes(strings.SplitN(vmcEmptyBrokenLine(b, r), "\n", 2)[0])
	}
	change := b.Change
	if change == "" {
		change = "changed"
	}
	at := l.brokenWhereIn(r.N, b)
	change += at.paren() // where it was settled and where it is now (vmcBrokenWhere), as the brief says it
	brokenIn := 0
	for _, se := range vmcShownSettled(l.Settled.Settled) {
		if se.Part == b.Part && se.Since == b.Since && se.State == "broken" {
			brokenIn = se.BrokenIn
		}
	}
	own := slices.ContainsFunc(r.Changes, func(c VMCChange) bool { return c.Part == b.Part && c.Followed == "" })
	var s, then string
	switch {
	case own && b.Near != "":
		// Near a part the request asked about: a question, not an order (vmcBrokenLineFor).
		s = fmt.Sprintf("BROKEN? %s %s, and the request asked about %s, not about it. It was settled in round %d", b.Part, change, b.Near, b.Since)
		then = " If the asked change didn't need it, put it back."
	case brokenIn > 0 && brokenIn < r.N && !own:
		s = fmt.Sprintf("BROKEN since round %d: %s %s, and it isn't back yet. It was settled in round %d", brokenIn, b.Part, change, b.Since)
	case slices.Contains(r.Asked.Parts, b.Part):
		s = fmt.Sprintf("BROKEN: %s %s. The request named it, but it was settled by hand in round %d", b.Part, change, b.Since)
	case strings.TrimSpace(r.Asked.Words) != "" && len(r.Asked.Parts) == 0:
		// A request that names no part didn't ask about it, but "unasked" would say no one asked anything.
		s = fmt.Sprintf("BROKEN: %s %s, and the request didn't name it. It was settled in round %d", b.Part, change, b.Since)
	default:
		s = fmt.Sprintf("BROKEN: %s %s, unasked. It was settled in round %d", b.Part, change, b.Since) // as vmcBrokenWords says it
	}
	if b.Request != "" {
		s += fmt.Sprintf(" (%q)", b.Request)
	}
	s += "."
	if b.Back && at.rejected != "" {
		s += " It's back toward the state the person rejected (" + at.rejected + ")."
	} else if b.Back {
		s += " It's back toward the state the person rejected."
	}
	return breakTurnCodes(s + then)
}

// brokenWhereIn is where a part broken in round n was settled and where it is now (vmcBrokenWhere), when n is the
// newest round, whose settlements the ledger holds; nothing for an older round, or facts that can't be read.
func (l *VMCLedger) brokenWhereIn(n int, b VMCBroken) vmcWhere {
	if l == nil || l.Dir == "" || l.Settled.Round != n {
		return vmcWhere{}
	}
	facts, err := l.Facts(n)
	if err != nil || facts.Parts == nil {
		return vmcWhere{}
	}
	f := vmcShownFacts(facts)
	units := f.Units
	if units == "" {
		units = "m"
	}
	return vmcBrokenWhere(b, vmcShownSettled(l.Settled.Settled), vmcStParts(f.Parts), units, vmcSceneScale(f))
}

func vmcScoreWords(score map[string]float64) string {
	if len(score) == 0 {
		return ""
	}
	views := make([]string, 0, len(score))
	for v := range score {
		views = append(views, v)
	}
	sort.Strings(views)
	var parts []string
	for _, v := range views {
		parts = append(parts, fmt.Sprintf("%s %.2f", v, score[v]))
	}
	return strings.Join(parts, ", ")
}

// ---------- the cube grid (vmc_grid.go) ----------

func vmcKeepEmptyCLI(ctx context.Context, args []string, stdout, stderr io.Writer) (int, error) {
	fs := vmcFlags("keep-empty", stderr)
	dir := fs.String("dir", "", "the visual memory's folder (default <project>/.vmc; relative to the project)")
	name := fs.String("name", "", "the space's name, such as \"between the forks\"")
	box := fs.String("box", "", "x0,y0,z0,x1,y1,z1: the space's corners, in metres")
	between := fs.String("between", "", "A,B: the empty space between two parts")
	why := fs.String("why", "", "the person's words")
	words, err := vmcParseArgs(fs, args)
	if err != nil {
		return 1, err
	}
	if len(words) != 1 {
		return 1, errors.New("give the project folder, once")
	}
	var b *[2][3]float64
	if *box != "" {
		nums := strings.Split(*box, ",")
		if len(nums) != 6 {
			return 1, fmt.Errorf("--box is six numbers in metres, x0,y0,z0,x1,y1,z1, not %q", *box)
		}
		var corners [2][3]float64
		for i, s := range nums {
			v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
			if err != nil || !vmcFinite(v) {
				return 1, fmt.Errorf("--box is six numbers in metres, x0,y0,z0,x1,y1,z1: %q isn't one", strings.TrimSpace(s))
			}
			corners[i/3][i%3] = v
		}
		b = &corners
	}
	var parts []string
	if *between != "" {
		parts = vmcSplitList(*between)
		if len(parts) != 2 {
			return 1, fmt.Errorf("--between takes two parts, A,B, not %q", *between)
		}
	}
	l, err := OpenVMC(words[0], *dir)
	if err != nil {
		return 1, err
	}
	defer vmcSayNotes(l, stderr)
	if err := l.KeepEmpty(ctx, *name, b, parts, *why); err != nil {
		return 1, err
	}
	for _, se := range l.Settled.Settled {
		if se.Empty == nil || se.Part != vmcEmptyPrefix+strings.TrimSpace(*name) || l.Rig.Grid == nil {
			continue
		}
		e, g := *se.Empty, *l.Rig.Grid
		lo, hi, _ := g.cubesInside(e.Box)
		cubes := vmcEmptyCubes(g, e)
		fmt.Fprintf(stdout, "The space %q is kept empty from round %d: %s of %s m (%s). A round that fills it breaks it; unsettle empty:%s frees it.\n",
			vmcShown(e.Name), se.Since, plural(len(cubes), "cube"), vmcCubesMetres(g.Cube), g.spanWords(lo, hi), vmcShown(e.Name))
	}
	return 0, nil
}

// vmcShowGrid is chimera vmc show --grid (round's grid as layer maps; round -1: the newest) or --heat (how
// many of the kept rounds up to it each cube changed in).
func vmcShowGrid(l *VMCLedger, round int, heat bool) (string, error) {
	if l.Rig.Grid == nil {
		return "", errors.New("this visual memory has no cube grid (it was started with --grid off, or by an older Chimera, or isn't of a Blender subject)")
	}
	n := round
	if n < 0 {
		last, _, err := l.Last()
		if err != nil {
			return "", err
		}
		n = last
	} else if _, err := l.Round(n); err != nil {
		return "", fmt.Errorf("there's no round %d (rounds 0 to %d)", n, vmcLastRound(l))
	}
	if heat {
		h, all, err := l.vmcCubesHeat(n)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("How many of the rounds kept, up to round %d, changed each cube of the grid (each against the round kept before it).\n", n) + vmcCubesMapWords(all, h), nil
	}
	f, err := l.Facts(n)
	if err != nil {
		return "", err
	}
	c, err := vmcCubesOf(f)
	switch {
	case err != nil:
		return "", fmt.Errorf("round %d's cube grid wasn't measured: %v", n, err)
	case c == nil:
		return "", fmt.Errorf("round %d has no cube grid", n)
	}
	return fmt.Sprintf("Round %d's cube grid. %s\n", n, vmcCubesFrameWords(c.frame)) + vmcCubesMapWords(c, nil), nil
}

// vmcLastRound is the newest round's number (-1 for none).
func vmcLastRound(l *VMCLedger) int {
	n, _, err := l.Last()
	if err != nil {
		return -1
	}
	return n
}
