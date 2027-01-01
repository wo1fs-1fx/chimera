package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"runtime/debug"
	"slices"
	"time"
)

// Hydra's way with a table of many things, looked up on the web (hydra_way.go): forty cameras with weight and price, the
// national parks of a country with size and year, open AI models with their license.
//
//	hydra_table_plan.go   what's in it: a model says which things its rows are and what each column holds, a program checks
//	hydra_table_compare.go where the message sets things against each other: the same tests for every row, both sides as rows
//	hydra_table_reason.go why a reason for turning a thing away is none
//	hydra_table_own.go    the things a message lists itself, and a long message made short
//	hydra_table_find.go   what there is: names from the models, from lists on Wikipedia and the web, put together
//	hydra_table_repos.go  and from Hugging Face and GitHub, where the rows are AI models or software
//	hydra_table_rows.go   a row each: whoever is free reads one thing's pages, a second one what's missing, a third decides
//	hydra_table_cells.go  what a program checks of every cell: hydra_table_figures.go reads a page's figures, in whatever
//	                      language it writes them, and hydra_table_units.go knows what they're measured in
//	hydra_table_events.go where the rows are events: what their readers hear besides, and one event under two names
//	hydra_table_anothers.go one figure for one column
//	hydra_table_places.go a latitude and a longitude, as pages write them
//	hydra_table_web.go    how the web is read: politely, hydra_table_lines.go a page as numbered lines
//	hydra_table_looks.go  a model goes over the finished figures, and says which to check first
//	hydra_table_says.go   the few sentences over it, hydra_table_out.go the page, the CSV and the reply
//
// A script did this first, in the night to Dec 29 2026: 110 open models, every cell with the words it was taken from, in
// 19 minutes by five computers, where one model alone made 60 rows in 27 without them.

func hydraTableWay() *hydraWay {
	return &hydraWay{id: "table", name: "A table",
		web:  true,
		when: `a table or list of many real things of one kind, a dozen or more, with several facts about each that have to be looked up on the web: forty cameras with price and weight, all national parks of a country with size and year, open AI models with their size and license. Not for a comparison of a few, and not for anything that's made up`,
		phases: func(*hydraLead) []RunPhase {
			return []RunPhase{{ID: "columns", Name: "What's in it", Of: 1}, {ID: "find", Name: "What there is"}, {ID: "rows", Name: "A row for each"}, {ID: "page", Name: "The table"}}
		},
		work: (*hydraLead).aTable}
}

// tableTime is how long a table may take: the fewer computers there are the longer, and longer with "Keep improving". What
// isn't done then stays out, and the reply says so.
func tableTime(places int, better bool) time.Duration {
	d := min(max(20*time.Minute+40*time.Minute/time.Duration(max(places, 1)), 24*time.Minute), 45*time.Minute)
	if better {
		d += d / 2
	}
	return d
}

// tableNet catches a panic in what reads the web's or a model's words: a page may hold what nobody thought of, and that
// mustn't end Chimera with every other reply in it. What it was at has failed then, and the log says where.
func tableNet(what string, err *error) {
	x := recover()
	if x == nil {
		return
	}
	log.Printf("hydra: a table's %s broke off: %v\n%s", what, x, debug.Stack())
	if err != nil {
		*err = fmt.Errorf("%s broke off", what)
	}
}

// tableShare is hydraShare with that net under every job.
func tableShare[T any](l *hydraLead, how hydraPool, jobs []hydraJob[T]) map[string]T {
	for i := range jobs {
		do, done := jobs[i].Do, jobs[i].Done
		jobs[i].Do = func(ctx context.Context, on hydraLane) (v T, err error) {
			defer tableNet("step", &err)
			return do(ctx, on)
		}
		if done != nil {
			jobs[i].Done = func(v T) {
				defer tableNet("step's end", nil)
				done(v)
			}
		}
	}
	if done := how.Done; done != nil {
		how.Done = func(key string) {
			defer tableNet("step's end", nil)
			done(key)
		}
	}
	return hydraShare(l, how, jobs)
}

func (l *hydraLead) aTable() (end hydraEnd) {
	var broke error
	defer func() {
		if broke != nil {
			end = hydraEnd{Why: "Something in the table broke off, and Chimera's log says where. Send the message again to begin anew."}
		}
	}()
	defer tableNet("run", &broke)
	return l.table()
}

func (l *hydraLead) table() hydraEnd {
	if !l.app.webOn() {
		return hydraEnd{Why: "Web search is switched off in Settings, and a table like this is looked up on the web."}
	}
	p, err := l.tablePlanned("")
	if err != nil {
		return hydraEnd{Why: "It couldn't be said what goes into the table: " + err.Error()}
	}
	l.named(p.Title)
	if l.waits != nil {
		l.waits.plans(p)
	}
	l.asMeant(p)
	r := l.newTable(p)
	things, err := r.find()
	if want := max(3, p.many/3); l.waits == nil && len(things) < want && !r.own && !errors.Is(err, errTableOffline) && !l.stopped() && time.Now().Before(r.until(.3)) {
		// Hardly anything belongs in it: more likely than not the message was taken wrong.
		log.Printf("hydra: only %d things for %q, so the plan is made once more", len(things), p.Row)
		if again, bad := l.tablePlanned(tableTooFew(p, things)); bad == nil {
			l.asMeant(again)
			o := l.newTable(again)
			o.began = r.began
			if more, _ := o.find(); len(more) > len(things) {
				l.named(again.Title)
				p, r, things, err = again, o, more, nil
			}
		}
	}
	l.phaseOver("find")
	if len(things) == 0 {
		return hydraEnd{Why: "There's no table: " + firstOf(whyOf(err), "nothing was found that belongs in it") + "."}
	}
	defer func() { _ = os.RemoveAll(r.shown.dir) }()
	if !l.stopped() {
		read := r.most(things)
		r.readAll(read)
		r.next(things[min(len(read), len(things)):])
		r.twins()
		r.looksOver()
	}
	l.phaseOver("rows")
	return r.finish()
}

func whyOf(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (l *hydraLead) newTable(p *tablePlan) *tableRun {
	r := &tableRun{l: l, p: p, web: l.web, began: time.Now(), time: tableTime(len(l.lanes()), l.req.Better), n: map[string]int{}, who: map[string]int{}}
	if r.web == nil {
		r.web = newTableWeb(l)
	}
	if l.waits != nil {
		r.time = l.waits.time()
	}
	return r
}

// tableTooFew tells whoever says once more what goes into a table what came of it the first time.
func tableTooFew(p *tablePlan, things []*tableThing) string {
	return "\nIt was planned once already, with \"" + p.Row + "\" as what a row is. The whole web was searched for that, and " + countOf(len(things), "thing", "things") +
		" came up. So the message most likely means something else, or something wider. Read it again word by word, and look at \"belongs\" and \"out\" as well: they may ask for more than the message does.\n"
}

// next reads about those that come next, where fewer than were asked for turned out to belong: the ten largest lakes came as nine. And about
// any of which a list has a better figure than the last row of the table: China Zun, 528 m, hadn't been looked up, and a tower of 476 m was
// the tenth tallest.
func (r *tableRun) next(more []*tableThing) {
	for range 2 { // what's read then may turn out not to belong either
		if r.p.many == 0 || r.own || r.l.stopped() || len(more) == 0 || time.Now().After(r.until(.6)) {
			return
		}
		r.twins() // two names of one aren't two rows
		in, _ := r.rows()
		if len(in) == 0 {
			return
		}
		var take []*tableThing
		if short := r.p.many - len(in); short > 0 {
			take = append(take, more[:min(len(more), 2*short+1)]...)
		}
		if last, ok := r.lastIn(in); ok {
			for _, t := range r.firstOnes(more) {
				if x, _ := r.ahead(t); (r.p.up && x < last || !r.p.up && x > last) && !slices.Contains(take, t) {
					take = append(take, t)
				}
			}
		}
		if take = take[:min(len(take), 12)]; len(take) == 0 {
			return
		}
		more = slices.DeleteFunc(slices.Clone(more), func(t *tableThing) bool { return slices.Contains(take, t) })
		r.mu.Lock()
		r.left = slices.DeleteFunc(r.left, func(x tableLeft) bool { // there's time for these after all
			return x.why == tableNoTime && slices.ContainsFunc(take, func(t *tableThing) bool { return t.name == x.name })
		})
		r.mu.Unlock()
		r.readAll(take)
	}
}

// lastIn is the figure of the last of so many rows, by what decides which come first.
func (r *tableRun) lastIn(in []*tableThing) (float64, bool) {
	if r.p.rank < 0 || r.p.Columns[r.p.rank].Kind != tableNumber && r.p.Columns[r.p.rank].Kind != tableYear {
		return 0, false
	}
	var all []float64
	for _, t := range in {
		if c := t.cells[r.p.rank]; !c.empty() {
			all = append(all, c.Num)
		}
	}
	if len(all) < r.p.many {
		return 0, false
	}
	slices.Sort(all)
	if !r.p.up {
		slices.Reverse(all)
	}
	return all[r.p.many-1], true
}

// most is as many of the things as there's time to read about: with a few to spare where a number was asked for.
func (r *tableRun) most(things []*tableThing) []*tableThing {
	n := min(tableThingsMax, int(time.Until(r.until(.85)).Seconds()/9)*max(len(r.l.lanes()), 1))
	if r.p.many > 0 {
		spare := max(r.p.many/3, 3)
		if r.p.rank >= 0 { // which come first is only known once their figures are
			spare = max(r.p.many/2, 5)
		}
		n = min(n, r.p.many+spare)
	}
	if len(things) <= n {
		return things
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, t := range things[n:] {
		if r.p.many == 0 || n+i < r.p.many { // else it's one more than were asked for
			r.left = append(r.left, tableLeft{t.name, tableNoTime, t.page()})
		}
	}
	return things[:n]
}

// finish writes the last version, with a few sentences on what the table shows.
func (r *tableRun) finish() hydraEnd {
	l := r.l
	if l.waits == nil { // a page is being written for the columns there are
		r.oneColumn()
	}
	r.oneEvent() // also where there was no time for twins
	in, out := r.rows()
	in = r.chosen(in, &out)
	if len(in) == 0 {
		if l.waits != nil { // an earlier version may have had some, and its page would go on showing them
			l.waits.brings(r, nil, out)
		}
		why := "of " + countOf(len(r.things), "thing", "things") + " that were looked up none could be shown to belong in it"
		switch {
		case !l.app.webOn():
			why = "web search was switched off in Settings while it was being made"
		case r.web.nobody():
			why = errTableOffline.Error()
		}
		return hydraEnd{Why: "There's no table: " + why + "."}
	}
	var says []string
	if !l.stopped() {
		l.phase("page", 0, r.p.Row+" "+countOf(len(in), "row", "rows")+".")
		if _, reply := r.bring(nil, false); reply != "" { // all rows are there while the sentences are being written
			r.replies(reply)
		}
		r.first = append(r.unranked(in, out), r.checkFirst(in)...)
		if l.waits == nil { // nobody would read them
			says = r.says(in)
		}
	}
	if l.waits != nil {
		r.first = append(r.first, r.mixedUp(in)...)
	}
	_, reply := r.bring(says, true)
	full, all := cellsOf(in)
	return hydraEnd{Text: reply, Says: r.p.Row + " " + countOf(len(in), "row", "rows") + ", " + countOf(full, "cell", "cells") + " of " + fmtNum(all) + " filled."}
}
