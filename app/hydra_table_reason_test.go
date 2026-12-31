package main

import (
	"context"
	"strings"
	"testing"
)

// Reasons for turning a thing away that are none (hydra_table_reason.go).

// "Came out May 2026, after June 30, 2026": a day that lies within what was asked for turns nothing away, and neither does it that no page
// compares a thing. Before that is before, and another reason stands.
func TestAReasonThatIsNone(t *testing.T) {
	p, _ := readTablePlan(boatPlan("Each row is one boat.", `"a sailing boat", "or a motor boat"`, "", boatsAlike), boatMessage)
	if p == nil || len(p.Limits) != 1 {
		t.Fatalf("%+v", p)
	}
	for why, none := range map[string]string{
		"came out May 2026, after June 30, 2026":                   "May 2026 lies within",
		"came out March 2025, before the 2025-2026 range":          "March 2025 lies within",
		`Came out in 2025 or 2026" — May 2026 is in 2026`:          "May 2026 lies within",
		"launched on 2026-05-04 (updated Nov 2026), too new":       "2026-05-04 lies within",
		"erschienen im Mai 2026, nach dem 30. Juni 2026":           "Mai 2026 lies within",
		"no motor boat compared on any benchmark in these lines":   "nobody compares it",
		"results side by side are never given":                     "nobody compares it",
		"nobody there reports a benchmark score":                   "nobody compares it",
		"came out in 2025 but no side-by-side scores":              "2025 lies within",
		"no published score, and nothing says a counterpart":       "nobody compares it",
		`breaks "Benchmarks are published side by side`:            "",
		"came out December 3, 2024, not 2025 or 2026":              "",
		"came out before January 2025":                             "",
		"not released March 2025 to 2026":                          "",
		`Breaks "Came out in 2025 or 2026`:                         "",
		"it breaks the 2025 or 2026 condition":                     "",
		`Fails "Came out in 2025 or 2026" — released October 2024`: "",
		`Came out in 2025 or 2026" — it is of May 2024`:            "",
		`"three years ago" from 2026, so 2023`:                     "",
		"came out before March 2025 or no motor counterpart":       "",
		"came out October 2024, no counterpart on shared tests":    "",
		"a report of January 2025, not a boat":                     "",
		"it comes out in 2099":                                     "",
		"a canoe from May 2026":                                    "",
		"a canoe with no shared benchmark":                         "",
		"never sold; no side-by-side scores":                       "",
		"no page about it was found":                               "",
		"a rubber dinghy":                                          "",
		"":                                                         "",
	} {
		if got := p.noReason(why); (none == "") != (got == "") || !strings.Contains(got, none) {
			t.Errorf("%q: %q", why, got)
		}
	}
	// Where the message sets no days and compares nothing, a program has nothing to say.
	q, _ := readTablePlan(parkPlan, parkMessage)
	for _, why := range []string{"came out May 2026, after June 30, 2026", "no benchmark scores side by side"} {
		if got := q.noReason(why); got != "" {
			t.Errorf("%q: %q", why, got)
		}
	}
}

// Whoever turns a boat away for such a reason is told so and asked once more. When there's no other one, its row stays, and somebody else reads
// what the first one didn't.
func TestTurnedAwayForNothing(t *testing.T) {
	for _, x := range []struct {
		first, then string
		belongs     bool
		cells       string
		why, told   string
	}{
		{"came out May 2026, after June 30, 2026", "BELONGS: yes\n1: motor [1]\n2: 61.5 [2]\n3: NOT THERE\n4: May 2026 [1]", true, "motor 61.5  2026-05", "", "May 2026 lies within what was asked for (at least 2025-01-01 and at most 2026-12-31)."},
		{"came out May 2026, after June 30, 2026", `BELONGS: no, "Came out in 2025 or 2026" — May 2026 is in 2026.`, true, "   ", "", "It belongs when: a sailing boat, or a motor boat."},
		{"no benchmark sets it beside a sailing boat", "BELONGS: no, it's a model kit", false, "", "it's a model kit", "That's no reason here"},
		{"no benchmark sets it side by side", "I can't say.", true, "   ", "", "That's no reason here"},
		{"it's a model kit", "BELONGS: no, it's a model kit", false, "", "it's a model kit", "Does that reason break one of these conditions?"},
		{"came out October 2024", "BELONGS: no, came out October 2024", false, "", "came out October 2024", "Does that reason break one of these conditions?"},
	} {
		l, m := tableLead(t, hydraLane{device: "a", name: "Desk"})
		p, _ := readTablePlan(boatPlan("Each row is one boat.", `"a sailing boat", "or a motor boat"`, "", boatsAlike), boatMessage)
		r := l.newTable(p)
		one := &tableThing{names: []string{"Elk 5"}, by: map[string]bool{"model 0": true}, facts: []tableLine{{"Boat: Elk 5 | Came out: May 2026 | Kind: motor", "https://a.example/"}, {"Boat: Elk 5 | HTX Sprint: 61.5% | Speed: 9 knots", "https://b.example/"}}}
		p.settle(one)
		r.things = []*tableThing{one}
		// Those who only remember don't know it: that keeps nobody from putting right a reason that a program knows to be none.
		r.fits = map[*tableThing]*tableSuits{one: {all: 3}}
		back := ""
		asked := 0
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			if asked++; asked == 1 {
				return "BELONGS: no, " + x.first, nil, true
			} else if asked == 2 {
				back = q.Words
				return x.then, nil, true
			}
			return "NOT THERE", nil, true
		}
		told, err := r.readRow(context.Background(), l.lanes()[0], one, r.every(), "Elk 5")
		var cells []string
		for k := range p.Columns {
			if told.belongs {
				cells = append(cells, told.cells[k].Value)
			}
		}
		if err != nil || told.belongs != x.belongs || strings.Join(cells, " ") != x.cells || !x.belongs && told.why != x.why || !strings.Contains(back, x.told) {
			t.Errorf("%q, then %q: %v, belongs %v for %q, %q; it was told: %s", x.first, x.then, err, told.belongs, told.why, cells, back)
		}
	}
}
