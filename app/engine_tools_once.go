package main

// One question for a call that touches several places (organize_files, convert_file): the call finds all its paths
// first and gathers what each needs a yes for, then the person is asked once, in the call's own words. Until they
// have said yes, what the looking showed (that a file isn't there, names like it) isn't told to the model.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// oneAsk gathers what a call's paths need a yes for.
type oneAsk struct {
	ts    *toolSet
	needs []Grant
}

// gather is wants.ask for a path that's asked about with the others.
func (o *oneAsk) gather(need Grant, _ Ask) (string, error) {
	o.add(need)
	return "", nil
}

func (o *oneAsk) add(g Grant) {
	if slices.ContainsFunc(o.needs, func(n Grant) bool { return n.covers(g) }) {
		return
	}
	o.needs = append(slices.DeleteFunc(o.needs, func(n Grant) bool { return g.covers(n) }), g)
}

// need adds what a change to a thing past the chat's folder needs a yes for: the folder it's in, or it alone where
// that's the home folder or a disk's top.
func (o *oneAsk) need(full, kind string) {
	what := filepath.Dir(full)
	if holdsHome(what) || diskTop(what) {
		what = full
		for up := filepath.Dir(what); up != filepath.Dir(up); up = filepath.Dir(up) { // of what isn't there yet, the first folder that would be made
			if _, err := os.Lstat(up); err == nil {
				break
			}
			what = up
		}
	}
	o.add(Grant{Kind: kind, What: what})
}

// allowed says whether a yes the person gave before is enough: in a chat that has read the web, one given there.
func (o *oneAsk) allowed(g Grant) bool {
	return o.ts.permits.allowedHere(g) || !o.ts.webRead() && o.ts.permits.allowed(g)
}

// unsaid are the needs no yes covers yet. The error is a no that was said in this reply already.
func (o *oneAsk) unsaid() (open []Grant, err error) {
	for _, g := range o.needs {
		if slices.ContainsFunc(o.ts.refused, func(no Grant) bool { return saidNoTo(no, g) }) {
			return nil, &noReach{errSaidNo.Error(), "you said no"}
		}
		if !o.allowed(g) {
			open = append(open, g)
		}
	}
	return open, nil
}

// put asks the question, unless yeses given before cover everything, and says how it was allowed. A yes for longer
// than once is offered when it's about one folder. each: it's asked every time, whatever was allowed.
func (o *oneAsk) put(ctx context.Context, a Ask, each bool) (how string, err error) {
	open, err := o.unsaid()
	if err != nil {
		return "", err
	}
	if len(open) == 0 && !each {
		return "allowed before", o.open(ctx)
	}
	need := Grant{What: shortLine(strings.Join(slices.Concat([]string{a.Title}, a.Lines, a.List), " "), 400)} // of no kind: asked each time
	if len(open) == 1 && !each {
		folder := open[0].What
		if st, e := os.Stat(folder); !holdsHome(filepath.Dir(folder)) || e == nil && st.IsDir() {
			need = open[0]
			q := o.ts.question(need, false, false, wants{})
			a.Chat, a.Always, need.Words = q.Chat, q.Always, upperFirst(q.Chat)
		}
	}
	if o.ts.webRead() {
		a.Lines = append(a.Lines, "This chat has read pages from the web, so it asks here again.")
	}
	if slices.ContainsFunc(o.needs, func(g Grant) bool { return macAsksToo(g.What) }) {
		a.Lines = append(a.Lines, "macOS may ask you as well, whether Chimera may open that folder.")
	}
	if how, err = o.ts.allow(ctx, need, a); err != nil {
		return how, err
	}
	return how, o.open(ctx)
}

// open opens the places the person has said yes to, before anything is done there: macOS asks about some of them
// itself, and the reply says what it waits for meanwhile.
func (o *oneAsk) open(ctx context.Context) error {
	if len(o.needs) > 0 {
		o.ts.sawPast()
	}
	for _, g := range o.needs {
		there := g.What
		for up := filepath.Dir(there); up != there; up = filepath.Dir(there) { // of what isn't there yet, the folder it goes in
			if _, err := os.Lstat(there); err == nil {
				break
			}
			there = up
		}
		if err := o.ts.opens(ctx, there); err != nil {
			return err
		}
	}
	return nil
}
