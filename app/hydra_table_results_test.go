package main

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
)

// From the plan to the table: a motor boat of which no page of its own says how it did has its results from the page of a sailing boat that sets
// it beside others, and one that was turned away for its day has its row.
func TestATableOfTwoKindsOfBoats(t *testing.T) {
	about := map[string]string{}
	for name, kind := range map[string]string{"Elk 5": "sailing", "Fern 2": "motor", "Moor 9": "sailing"} {
		about[name] = "A " + kind + " boat that came out in May 2026"
	}
	wikiKnows(t, about, nil)
	l, m := tableLead(t)
	p, bad := readTablePlan(boatPlan("Each row is one boat.", `"a sailing boat", "or a motor boat"`, "", boatsAlike), boatMessage)
	if len(bad) > 0 {
		t.Fatalf("%q", bad)
	}
	r := l.newTable(p)
	r.web.searched = tableSearchesMost
	var things []*tableThing
	for _, n := range []string{"Elk 5", "Fern 2", "Moor 9"} {
		one := &tableThing{names: []string{n}, by: map[string]bool{"model 0": true}, article: wikiPageURL(n)}
		p.settle(one)
		things = append(things, one)
	}
	pg, err := readTablePage(tableAnswer{url: "https://elk.example/5", kind: "text/html", body: []byte(`<html lang="en"><head><title>Elk 5</title></head><body><p>` + strings.Repeat("The Elk 5 is a sailing boat for two. ", 14) +
		`</p><table><tr><th>Test</th><th>Elk 5</th><th>Moor 9</th><th>Fern 2</th></tr><tr><td>HTX Sprint</td><td>61.5%</td><td>58.2%</td><td>70.1%</td></tr><tr><td>MRT-5</td><td>44</td><td>40</td><td>–</td></tr><tr><td>Speed</td><td>9</td><td>8</td><td>31</td></tr></table></body></html>`)})
	if err != nil {
		t.Fatal(err)
	}
	r.noteResults(things[0], []*tablePage{pg})
	things[0].facts = []tableLine{{pg.lines[len(pg.lines)-3], pg.url}, {pg.lines[len(pg.lines)-2], "https://elk.example/5?2"}}
	turned := false
	m.hook = func(_ context.Context, _ hydraLane, q hydraPrompt) (string, error, bool) {
		if strings.HasPrefix(q.Title, "Whether they're") {
			return "", errors.New("nobody knows"), true
		}
		name := strings.SplitN(q.Title, ",", 2)[0]
		if name == "Moor 9" && !turned {
			turned = true
			return "BELONGS: no, came out May 2026, after June 30, 2026", nil, true
		}
		if strings.Contains(q.Words, "Is there another reason") {
			return "BELONGS: no, it came out in May 2026", nil, true
		}
		out := []string{"BELONGS: yes"}
		for _, c := range regexp.MustCompile(`(?m)^(\d+)\. (Kind|HTX Sprint|Moor-Reed Test|Date) \(`).FindAllStringSubmatch(q.Words, -1) {
			a := "NOT THERE"
			for _, l := range askedLineRe.FindAllStringSubmatch(q.Words, -1) {
				is := map[string]string{"Kind": `A (sailing|motor) boat`, "HTX Sprint": `HTX Sprint.*` + name + `: ([\d.]+)`, "Moor-Reed Test": `MRT-5.*` + name + `: ([\d.]+)`, "Date": `(May 2026)`}[c[2]]
				if got := regexp.MustCompile(is).FindStringSubmatch(l[2]); got != nil {
					a = got[1] + " [" + l[1] + "]"
					break
				}
			}
			out = append(out, c[1]+": "+a)
		}
		return strings.Join(out, "\n"), nil, true
	}
	r.readAll(things)
	in, left := r.rows()
	got := map[string]string{}
	for _, x := range in {
		var cells []string
		for _, c := range x.cells {
			cells = append(cells, firstOf(c.Value, "–"))
		}
		got[x.name] = strings.Join(cells, " ")
	}
	for name, want := range map[string]string{"Elk 5": "sailing 61.5 44 2026-05", "Fern 2": "motor 70.1 – 2026-05", "Moor 9": "sailing 58.2 40 2026-05"} {
		if got[name] != want {
			t.Errorf("%s: %q; left out: %+v", name, got[name], left)
		}
	}
}
