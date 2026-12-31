package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// A table that compares (hydra_table_compare.go): boats that sail and boats with a motor, by the tests that several of them have taken.

const boatMessage = "look up the small sailing boats that came out in 2025 and 2026 and compare them with motor boats of their size by the benchmarks that both kinds have taken"

// boatPlan is a plan for that message with those columns, conditions and what's kept out.
func boatPlan(row, belongs, out, columns string) string {
	return `{"title": "Boats", "row": "` + row + `", "one": "boat", "belongs": [` + belongs + `], "out": [` + out + `], "many": 0, "listed": [], "subject": "other",
 "columns": [` + columns + `], "limits": [{"column": "", "least": "2025-01-01", "most": "2026-12-31", "asked": "came out in 2025 and 2026"}], "first": {"column": "", "by": "most"},
 "order": "", "corners": ["small ones"], "lists": ["List of boats"], "searches": ["boats of 2026"]}`
}

const (
	// As it was on Dec 30 2026: another test in every row, and the one it's held against beside it.
	boatsMixed = `{"name": "Benchmark", "asked": "benchmarks", "kind": "words", "counts": "the name of the benchmark that both boats took", "look": ["benchmark"]},
 {"name": "Sailing Score", "asked": "benchmarks", "kind": "number", "unit": "points", "counts": "the score the boat has on it", "look": ["score"]},
 {"name": "Motor Boat", "asked": "motor boats of their size", "kind": "words", "counts": "the name of the motor boat it is compared to", "look": ["compared to"]},
 {"name": "Score", "asked": "benchmarks", "kind": "number", "unit": "points", "counts": "the score of the motor boat", "look": ["score"]}`
	// And as it's wanted. Nobody wrote whose words ask for the tests, since the message names none.
	boatsAlike = `{"name": "Kind", "asked": "", "kind": "one of", "counts": "sailing when it has a mast, motor when it has only an engine", "look": ["sail", "engine"], "of": ["sailing", "motor"]},
 {"name": "HTX Sprint", "asked": "", "kind": "number", "unit": "%", "counts": "its result in the HTX Sprint", "look": ["sprint", "score"]},
 {"name": "Moor-Reed Test", "asked": "their results", "kind": "number", "unit": "points", "counts": "its result in the Moor-Reed Test", "look": ["score", "MRT-5"]}`
)

// The question asks for the same tests in every row and for both sides as rows, and that the wish to compare is no condition.
func TestThePlansQuestionOnComparing(t *testing.T) {
	for _, want := range []string{
		"each of those is a column of its own, the same for every row: the four to six best known ones, which you pick, each called by its own name",
		"Never make a column that says which test a figure is of or whom a row is compared with",
		"things of both kinds are rows of this one table",
		`"belongs" does in one condition`,
		"one more column says which kind a row is",
		"That somebody wants things compared is no condition either",
	} {
		if !strings.Contains(tablePlanWords, want) {
			t.Errorf("it doesn't ask: %s", want)
		}
	}
}

// A plan with a column that has something else in every row goes back once, with the reason. Whoever stands by it is taken at his word, and of
// two plans the one without such a column counts, also with a slip in it.
func TestAColumnThatChangesFromRowToRow(t *testing.T) {
	side := `"a sailing boat", "or a motor boat"`
	for _, x := range []struct {
		name    string
		plans   []string
		asked   int
		columns string
	}{
		{"it's put right", []string{boatPlan("Each row is one boat.", side, "", boatsMixed), boatPlan("Each row is one boat.", side, "", boatsAlike)}, 2, "Kind, HTX Sprint, Moor-Reed Test, Date"},
		{"it's right from the start", []string{boatPlan("Each row is one boat.", side, "", boatsAlike)}, 1, "Kind, HTX Sprint, Moor-Reed Test, Date"},
		{"somebody stands by it", []string{boatPlan("Each row is one boat.", side, "", boatsMixed)}, 2, "Benchmark, Sailing Score, Motor Boat, Score, Date"},
		{"and then with a slip or two", []string{boatPlan("Each row is one boat.", side, "", boatsMixed), boatPlan("Each row is one Zephyrcraft boat.", side, "", boatsAlike+`, {"name": "Color", "asked": "", "kind": "words", "counts": "its color"}`)}, 3, "Kind, HTX Sprint, Moor-Reed Test, Date"},
	} {
		l, m := tableLead(t)
		l.goal = boatMessage
		var said []string
		m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
			said = append(said, q.Words)
			return x.plans[min(len(said), len(x.plans))-1], nil, true
		}
		p, err := l.tablePlanned("")
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, c := range p.Columns {
			names = append(names, c.Name)
		}
		if got := strings.Join(names, ", "); got != x.columns || len(said) != x.asked {
			t.Errorf("%s: asked %d times, with the columns %s", x.name, len(said), got)
		}
		if x.asked > 1 && (!strings.Contains(said[1], `the column "Benchmark" says which test a row's figure is of`) || !strings.Contains(said[1], `leave out "Score"`) || !strings.Contains(said[1], `the column "Motor Boat" says whom a row is held against. Make rows of those too`)) {
			t.Errorf("%s: it goes back with: %s", x.name, said[1])
		}
		if x.asked > 2 && strings.Contains(said[2], "says which test") {
			t.Errorf("%s: it's said twice: %s", x.name, said[2])
		}
	}
	// What each thing has of its own stays: the test that finds an illness, the town a brewery was set up in.
	for _, x := range []struct{ message, column string }{
		{"forty illnesses with the test that finds them", `{"name": "Test", "asked": "the test that finds them", "kind": "words", "counts": "the name of the test"}`},
		{"compare thirty illnesses by how long they last and the test that finds them", `{"name": "Test", "asked": "the test that finds them", "kind": "words", "counts": "the name of the test"}`},
		{"compare thirty breweries by town and beer", `{"name": "Town", "asked": "town", "kind": "words", "counts": "the name of the town it was set up in"}`},
		{"forty programs with their main competitor", `{"name": "Main competitor", "asked": "main competitor", "kind": "words", "counts": "the name of the one it is most compared to"}`},
		{"compare thirty boats and say which benchmark each is best at", `{"name": "Benchmark", "asked": "which benchmark", "kind": "words", "counts": "the name of the benchmark"}`},
		{"thirty boats with their benchmark scores", `{"name": "HTX score", "asked": "benchmark scores", "kind": "number", "unit": "points", "counts": "its result in the HTX Sprint"}`},
		{"thirty boats with their score", `{"name": "Score", "asked": "score", "kind": "number", "unit": "points", "counts": "its score in the HTX Sprint"}`},
	} {
		if p, _ := readTablePlan(boatPlan("Each row is one thing of the kind.", `"it's one"`, "", x.column), x.message); p == nil || len(p.mixed) > 0 {
			t.Errorf("%s: %+v", x.message, p)
		}
	}
	if p, _ := readTablePlan(boatPlan("Each row is one camera.", `"a camera"`, "", `{"name": "Shop", "asked": "three shops", "kind": "words", "counts": "the shop that has it"}, {"name": "Price", "asked": "prices", "kind": "number", "unit": "US dollars", "counts": "what it costs there"}`), "compare the prices of thirty cameras in three shops"); len(p.mixed) != 1 || !strings.Contains(p.mixed[0], `the column "Shop" says where a row's price is from`) {
		t.Errorf("prices from anywhere: %q", p.mixed)
	}
	if p, _ := readTablePlan(boatPlan("Each row is one boat.", `"a boat"`, "", `{"name": "Benchmark score", "asked": "benchmark scores", "kind": "number", "unit": "points", "counts": "the score it has"}`), "thirty boats with their benchmark scores"); len(p.mixed) != 1 || !strings.Contains(p.mixed[0], `of which test "Benchmark score" is`) {
		t.Errorf("a score of nobody knows what: %q", p.mixed)
	}
}

// The wish to compare is never a condition: what no page sets beside another belongs all the same. What the message does say stays.
func TestTheWishToCompareIsNoCondition(t *testing.T) {
	for _, x := range []struct{ message, belongs, out, row, stay, leave, is string }{
		{boatMessage, `"Came out in 2025 or 2026", "Has a motor counterpart that it is compared with", "Benchmarks for both are shown side by side"`, `"Sailing boats that share no benchmark with a motor boat", "Boats built before 2025"`,
			"Each row is one small sailing boat that has a motor counterpart on the same benchmarks", "Came out in 2025 or 2026", "Boats built before 2025", "Each row is one small sailing boat."},
		{boatMessage, `"a small sailing boat with published benchmark scores", "or a motor boat that it is compared with"`, `"comparison sites"`, "Each row is one boat, sailing or motor, with its scores on the same benchmarks", "a small sailing boat, or a motor boat that it is compared with", "comparison sites", "Each row is one boat, sailing or motor."},
		{boatMessage, `"a small sailing boat", "is sold in all three harbors", "has results in common with others"`, "", "Each row is one small sailing boat or one motor boat it's compared with", "a small sailing boat", "", "Each row is one small sailing boat or one motor boat it's compared with."},
		{boatMessage, `"a small sailing boat with published results, or a motor boat", "both have results somewhere", "its motor counterpart gets a row as well"`, "", "Each row is one boat", "a small sailing boat, or a motor boat; its motor counterpart gets a row as well", "", "Each row is one boat."},
		{"compare thirty hotels in Moorport with a rating of at least 4 stars", `"a hotel in Moorport", "has a rating of at least 4 stars"`, "", "Each row is one hotel in Moorport", "a hotel in Moorport; has a rating of at least 4 stars", "", "Each row is one hotel in Moorport."},
		{"compare thirty hotels in Moorport that have a Reed rating", `"a hotel in Moorport", "has a Reed rating"`, "", "Each row is one hotel in Moorport", "a hotel in Moorport; has a Reed rating", "", "Each row is one hotel in Moorport."},
		{"compare only boats that have a published benchmark", `"a boat", "has a published benchmark"`, `"boats without a benchmark"`, "Each row is one boat with a published benchmark", "a boat; has a published benchmark", "boats without a benchmark", "Each row is one boat."},
		{boatMessage, `"a small sailing boat of 2025 or 2026 with published benchmark scores"`, "", "Each row is one small sailing boat of 2025 or 2026 with published scores", "a small sailing boat of 2025 or 2026", "", "Each row is one small sailing boat of 2025 or 2026."},
		{"thirty books that were published in 2026 with their ratings", `"a book published in 2026"`, `"books without ratings"`, "Each row is one book published in 2026", "a book published in 2026", "books without ratings", "Each row is one book published in 2026."},
	} {
		p, _ := readTablePlan(boatPlan(x.row, x.belongs, x.out, boatsAlike), x.message)
		if got := strings.Join(p.Belongs, "; "); got != x.stay || strings.Join(p.Out, "; ") != x.leave || p.Row != x.is {
			t.Errorf("%s\nit belongs when %q, and doesn't: %q. %s", x.message, got, p.Out, p.Row)
		}
	}
}

// Nothing is a sailing boat and a motor boat, so two conditions that each let in one of them become one. It stays when somebody calls it added.
func TestEitherOfTwoKinds(t *testing.T) {
	for _, x := range []struct{ belongs, want string }{
		{`"a small sailing boat", "a motor boat", "it came out in 2025 or 2026"`, "a small sailing boat, or a motor boat; it came out in 2025 or 2026"},
		{`"came out in 2025 or 2026", "is a small sailing boat", "or is a motor boat of that size"`, "came out in 2025 or 2026; is a small sailing boat, or is a motor boat of that size"},
		{`"a boat, sailing or motor", "came out in 2025 or 2026"`, "a boat, sailing or motor; came out in 2025 or 2026"},
		{`"a small sailing boat", "it sails with two"`, "a small sailing boat; it sails with two"},
	} {
		p, _ := readTablePlan(boatPlan("Each row is one boat.", x.belongs, "", boatsAlike), boatMessage)
		if got := strings.Join(p.Belongs, "; "); got != x.want {
			t.Errorf("%s: it belongs when %q", x.belongs, got)
		}
	}
	// One that lets the other kind in stays, whoever calls it added: without it the first would turn them all away.
	p, _ := readTablePlan(boatPlan("Each row is one boat.", `"a boat with a mast", "or a boat with only an engine"`, "", boatsAlike), boatMessage)
	if p.asSaid([]map[int]string{{2: "SAID", 3: "ADDED"}, {2: "SAID", 3: "ADDED"}, {2: "SAID", 3: "ADDED"}}); strings.Join(p.Belongs, "; ") != "a boat with a mast; or a boat with only an engine" {
		t.Errorf("it belongs when %q", p.Belongs)
	}
	// Where nothing is set against anything both stay as they are.
	p, _ = readTablePlan(boatPlan("Each row is one boat.", `"a small sailing boat", "a motor boat"`, "", boatsAlike), "small sailing boats and motor boats that came out in 2025 and 2026 with their scores")
	if len(p.Belongs) != 2 {
		t.Errorf("%q", p.Belongs)
	}
}

// A test's column takes its results however a page writes them, with a percent sign and without, and none of another test.
func TestTheResultOfOneTest(t *testing.T) {
	p, bad := readTablePlan(boatPlan("Each row is one boat.", `"a sailing boat", "or a motor boat"`, "", boatsAlike), boatMessage)
	if len(bad) > 0 {
		t.Fatalf("%q", bad)
	}
	sprint, moor := p.Columns[1], p.Columns[2]
	if !slices.Equal(moor.tests, []string{"Moor-Reed Test", "MRT-5"}) && !slices.Equal(moor.tests, []string{"Moor-Reed", "MRT-5"}) || len(sprint.tests) != 1 {
		t.Errorf("%q, %q", sprint.tests, moor.tests)
	}
	elk, fern := &tableThing{names: []string{"Elk 5"}}, &tableThing{names: []string{"Fern 2"}}
	p.settle(elk)
	p.settle(fern)
	for _, x := range []struct {
		c                *tableColumn
		said, line, want string
	}{
		{sprint, "61.5", "Test: HTX Sprint | Elk 5: 61.5 | Fern 2: 70.1", "61.5"},
		{sprint, "61.5%", "Test: HTX-Sprint | Elk 5: 61.5% | Fern 2: 70.1%", "61.5"},
		{sprint, "61.5 %", "Test: HTXSprint (v2) | Elk 5: 61.5 | Fern 2: 70.1", "61.5"},
		{moor, "61.5", "Boat: Elk 5 | MRT-5: 61.5% | HTX Sprint: 70.1", "61.5"},
		{moor, "61.5", "Test: HTX Sprint | Elk 5: 61.5 | Fern 2: 70.1", ""},   // another test's
		{sprint, "70.1", "Test: HTX Sprint | Elk 5: 61.5 | Fern 2: 70.1", ""}, // another boat's
		{sprint, "61.5", "Elk 5 has a score of 61.5.", ""},                    // nobody says of what
	} {
		cell, why, _ := x.c.hold(tableSaid{value: x.said, at: []int{1}}, []tableLine{{x.line, "https://a.example/"}}, elk, []*tableThing{elk, fern})
		if cell.Value != x.want || (why == "") != (x.want != "") {
			t.Errorf("%s of %q: %q, for %q", x.c.Name, x.line, cell.Value, why)
		}
	}
	// A message about AI models may name the tests themselves, and "%" isn't everywhere there either.
	q, _ := readTablePlan(strings.Replace(boatPlan("Each row is one AI model.", `"an AI model"`, "", `{"name": "HTX-Sprint", "asked": "HTX-Sprint", "kind": "number", "unit": "%", "counts": "its result"}`), `"subject": "other"`, `"subject": "AI models"`, 1), "compare the open AI models of 2025 and 2026 on HTX-Sprint")
	if cell, why, _ := q.Columns[0].hold(tableSaid{value: "61.5", at: []int{1}}, []tableLine{{"Test: HTX Sprint | Elk 5: 61.5 | Fern 2: 70.1", "https://a.example/"}}, elk, []*tableThing{elk, fern}); cell.Value != "61.5" {
		t.Errorf("without a word for tests: %q, %s", cell.Value, why)
	}
	// Of a long page its line comes along, though many speak of scores.
	var lines []string
	for i := range 200 {
		lines = append(lines, fmt.Sprintf("Score in round %d: %d points, which is a good score for a boat of that size on such a day.", i, i))
	}
	lines[150] = "Test: HTX-Sprint | Elk 5: 61.5 | Fern 2: 70.1"
	if got := passage(lines, []*tableColumn{sprint, moor}, 3000, 4); !slices.Contains(got, lines[150]) {
		t.Errorf("%d lines, and not that one", len(got))
	}
}
