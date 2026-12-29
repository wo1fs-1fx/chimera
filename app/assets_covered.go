package main

// Things that are covered with a real material as they're made. An order says what a thing is made of: in its look ("a
// statue of white marble", assets_stuff.go), or in a word of its own ("material"). Then the 3D tool is asked for the bare
// shape, which takes it half as long, and the material is made beside it, by the tool that makes them with their relief and
// gloss (assets_surface.go): once for everything of that stuff, and kept on the shelf for the next time. Once both are there
// the one is laid on the other (assets_coat.go). Somebody, an animal, and whatever has a pattern or parts of another stuff
// keep the 3D tool's paint, unless that came as a patchwork (assets_quilt.go) and the thing is of one stuff all the same.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"slices"
	"strings"
	"time"
)

// coveredTriangles is the most triangles a covered thing keeps: its folds show in its shape alone.
var coveredTriangles = map[string]int{kindWeapon: 20000, kindVehicle: 30000, kindObject: 24000}

// aCover is a material that things of a run are covered with.
type aCover struct {
	stuff   itsStuff
	job     *assetJob // what makes it (nil: it was there)
	coat    coat
	ready   bool
	err     error
	waiting []*assetJob
}

// coverFor is the stuff a thing is covered with, and whether that's certain before it has been made: else it's what it
// gets when its paint is a patchwork. ok is false for one that nothing is known of, or that's painted in any case.
func coverFor(a assetAsk) (s itsStuff, sure, ok bool) {
	if budgetClass(a.Kind) != 1 {
		return s, false, false
	}
	own, named := stuffOfThing(a.Look)
	if a.Material != "" && !noStuffRe.MatchString(a.Material) && !severalIn(a.Material) {
		if s = stuffNamed(a.Material); s.kin == kinClear {
			return s, false, false
		}
		mixed := patternRe.MatchString(a.Material) || moreRe.MatchString(a.Material) || patternRe.MatchString(a.Look) || moreRe.MatchString(a.Look) || shinesRe.MatchString(a.Look)
		for _, f := range stuffsIn(a.Look) {
			mixed = mixed || f.kin != s.kin
		}
		return s, !mixed, true
	}
	if !named || livingThing(a) {
		return s, false, false
	}
	// A weapon has a grip and a vehicle its wheels, whatever its words name first.
	return own, own.all && a.Kind == kindObject, true
}

// pictured is how a thing that's to be covered is drawn: all of one stuff, since its drawing gives the shape its parts.
func (s itsStuff) pictured(look string) string {
	return strings.TrimRight(look, ". ") + ", every part of it made of the same " + s.words
}

// coverLocked has a thing wait for the material it's covered with, and has that made when it isn't there.
func (r *assetRun) coverLocked(j *assetJob, s itsStuff) {
	key := s.key()
	c := r.covers[key]
	if c == nil {
		c = &aCover{stuff: s}
		if r.covers == nil {
			r.covers = map[string]*aCover{}
		}
		r.covers[key] = c
		if r.coatKept != nil {
			if k, ok := r.coatKept(s); ok {
				c.coat, c.ready = k, true
			}
		}
		if !c.ready {
			c.job = &assetJob{idx: j.idx, cover: c, made: assetMade{assetAsk: assetAsk{Name: s.words, Kind: kindWall, Look: s.surfaceAsked(), Size: s.every}}}
			j.covered = c
			c.waiting = append(c.waiting, j)
			r.open++
			r.pushLocked(&assetStep{job: c.job, kind: "surface", avoid: map[string]bool{}})
			return
		}
	}
	if j.covered = c; !c.ready && c.err == nil && !slices.Contains(c.waiting, j) {
		c.waiting = append(c.waiting, j)
	}
}

// coverMadeLocked goes on with the things that waited for a material, once it's there or can't be had.
func (r *assetRun) coverMadeLocked(j *assetJob) {
	c := j.cover
	if j.err == nil {
		var ok bool
		if c.coat, ok = c.stuff.coat(j.made.Data, j.made.Also, j.made.every()); ok {
			c.ready = true
		} else {
			j.err = fmt.Errorf("the material came without its files")
		}
	}
	if c.err = j.err; c.err != nil {
		log.Printf("assets: no %s to cover things with: %v", c.stuff.words, c.err)
	}
	waiting := c.waiting
	c.waiting = nil
	for _, x := range waiting {
		r.maybeFinishLocked(x)
	}
}

// coatsNobodyWantsLocked drops what's being made for things that have failed since: the rest needn't wait for it.
func (r *assetRun) coatsNobodyWantsLocked() {
	for _, c := range r.covers {
		c.waiting = slices.DeleteFunc(c.waiting, func(j *assetJob) bool { return j.done })
		if c.job == nil || c.job.done || len(c.waiting) > 0 || c.job.made.Picture != nil { // (its files are there: that's kept)
			continue
		}
		c.err = context.Canceled
		c.job.done, c.job.err = true, context.Canceled
		delete(r.covers, c.stuff.key()) // another thing may still come to need it
		r.open--
		r.ready = slices.DeleteFunc(r.ready, func(s *assetStep) bool { return s.job == c.job })
		for _, s := range r.going {
			if s.job == c.job && s.stop != nil {
				s.stop()
			}
		}
	}
	r.overLocked()
}

// bareLocked says whether its shape alone is asked for: a material for it is there, or on its way.
func (j *assetJob) bareLocked() bool {
	return j.shell && (j.covered == nil || j.covered.err == nil)
}

// waitsForCoatLocked says whether a thing's finishing has to wait for the material it gets.
func (j *assetJob) waitsForCoatLocked() bool {
	return j.covered != nil && !j.covered.ready && j.covered.err == nil
}

// quiltLocked looks after a thing whose paint came as a patchwork: it gets the material its words name, or what somebody
// who saw its picture says it's of. true when it has to wait for that.
func (r *assetRun) quiltLocked(j *assetJob, seen itsStuff, ok bool) (waits bool) {
	j.quilt = true
	if s, _, named := coverFor(j.made.assetAsk); named {
		seen, ok = s, true
	} else if ok {
		seen.words = capRunes(seen.words, materialMax)
	}
	if !ok {
		return false
	}
	log.Printf("assets: the paint of %s came as a patchwork, so it gets %s", j.made.Name, seen.words)
	r.coverLocked(j, seen)
	return j.waitsForCoatLocked()
}

// ---------- the materials that are kept ----------

// inMaterial lays a thing from the shelf in the material it's asked for in, where that's kept; else its note says that it
// came as it was.
func (a *App) inMaterial(m assetMade, asked string) assetMade {
	s, sure, ok := coverFor(assetAsk{Kind: m.Kind, Look: m.Look, Material: asked})
	if asked == "" || !ok || !sure || s.covers(m.Of) || !strings.EqualFold(s.words, stuffNamed(asked).words) {
		return m
	}
	c, kept := a.shelfCoat(s)
	if kept {
		if on, facts, err := covered(m.Data, c, false); err == nil {
			m.Data, m.Of, m.Facts.Triangles = oneSided(on), s.words, facts.Triangles
			return m
		}
	}
	m.Warning = strings.TrimSpace(m.Warning + " it came from the shelf as it was: it couldn't be laid in " + s.words + " here. Ordered without its shelf id it's made anew, in that.")
	return m
}

// shelfCoat is a material on the shelf that was made to cover things of this stuff.
func (a *App) shelfCoat(s itsStuff) (coat, bool) {
	if a.shelf == nil {
		return coat{}, false
	}
	for _, it := range a.shelf.List() {
		if !isSurface(it.Kind) || it.Of == "" || !s.covers(it.Of) {
			continue
		}
		data, _, err := a.shelf.Use(it)
		if err != nil {
			continue
		}
		also, err := a.shelf.With(it)
		if err != nil {
			continue
		}
		every := assetMade{assetAsk: assetAsk{Size: it.Size}, Facts: it.Facts}.every()
		if c, ok := s.coat(data, also, every); ok {
			return c, true
		}
	}
	return coat{}, false
}

// hasCoats says whether any material to cover things with is kept here.
func (a *App) hasCoats() bool {
	return a.shelf != nil && slices.ContainsFunc(a.shelf.List(), func(it shelfItem) bool { return isSurface(it.Kind) && it.Of != "" })
}

// keepCoat puts a material that was made to cover things on the shelf.
func (a *App) keepCoat(s itsStuff, m assetMade) {
	if a.shelf == nil {
		return
	}
	m.Of = s.words
	if _, err := a.shelf.Add(m); err != nil {
		log.Printf("assets: %s isn't on the shelf: %v", m.Name, err)
	}
}

// coversFor gives a run the materials there are, has things cut out of their pictures where this computer can, and what a
// thing is made of looked at where its words don't say.
func (a *App) coversFor(run *assetRun, scope pluginScope) {
	run.coatKept, run.keepCoat = a.shelfCoat, a.keepCoat
	if canLift() {
		run.lift, run.things = liftThing, whatStandsOut
	}
	if a.canCheckCharacters(scope) {
		run.stuffSeen = func(ctx context.Context, cut []byte) (itsStuff, bool) { return a.stuffSeen(ctx, scope, cut) }
	}
}

// stuffSeen asks a model that sees what a thing in a picture is made of. ok is false when it's of several stuffs, when it
// has a pattern, or when nothing could look.
func (a *App) stuffSeen(ctx context.Context, scope pluginScope, cut []byte) (s itsStuff, ok bool) {
	q := pictureQuestion{system: assetLookPrompt, purpose: "Seeing what a thing is made of", keep: "1m", wait: 2 * time.Minute,
		ask:    "What is this object made of? If the whole of it is one bare material with no pattern, painting or writing on it, one_material is true, and material names it with its colour and age, such as \"weathered grey stone\" or \"dark rusty iron\". If it has parts of different materials, or it's a person or an animal, one_material is false.",
		schema: json.RawMessage(`{"type":"object","properties":{"one_material":{"type":"boolean"},"material":{"type":"string"}},"required":["one_material","material"]}`)}
	read := a.askOfPicture(ctx, scope, cut, q, func(reply, _ string) bool {
		var ans struct {
			One      *bool  `json:"one_material"`
			Material string `json:"material"`
		}
		if !extractJSON(reply, &ans) || ans.One == nil {
			return false
		}
		if s = stuffNamed(capRunes(ans.Material, materialMax)); *ans.One && s.name != "" && s.kin != kinClear {
			ok = true
		}
		return true
	})
	return s, read && ok
}

// ---------- what's said of it ----------

// coveredWords is how a covered thing's surface is told of.
func (m assetMade) coveredWords() string {
	if m.Of == "" || isSurface(m.Kind) {
		return ""
	}
	return " Its surface is real " + m.Of + ", with relief and gloss."
}

// everyFor is how many metres one picture of a surface covers, given to a tenth.
func everyFor(size, share float64) float64 {
	if share <= 0 {
		share = 1
	}
	return math.Round(size*share*10) / 10
}
