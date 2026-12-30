package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The page of a table from the web (hydra_table_page.html) in a hidden Chrome, as a chat shows it: in a sandbox, wide and on
// a phone. And that nothing a web page said can do more in it than be read.

func tablePageOf(t *testing.T) (*tableRun, string) {
	t.Helper()
	p := &tablePlan{message: parkMessage, Title: "Parks <of> the north", Row: "Each row is one national park.", One: "national park", Order: "Size", Belongs: []string{"it is a park"}}
	p.Columns = []*tableColumn{{Name: "Size", Kind: tableNumber, Unit: "km²", Counts: "all of it"}, {Name: "Founded", Kind: tableYear}, {Name: "Opened", Kind: tableDate}, {Name: "Lakes", Kind: tableYesNo}, {Name: "Known for", Kind: tableWords}, {Name: "In its own words", Kind: tableQuote}}
	p.tidy()
	r := &tableRun{p: p, began: time.Now(), n: map[string]int{}, who: map[string]int{"Desk": 3}}
	var in []*tableThing
	for i := range 30 {
		x := &tableThing{name: fmt.Sprintf("Park %02d", i+1), by: map[string]bool{}}
		words := fmt.Sprintf("It has %d km2 </script><script>window.broke = 1</script> of forest & moor.", 10*i+5)
		cell := func(v string, n float64) tableCell {
			return tableCell{Value: v, Num: n, Words: words, URL: "https://example.org/park?a=1&b=2", How: tableOnce}
		}
		x.cells = []tableCell{cell(plainFigure(float64(1000*i+5)), float64(1000*i+5)), cell(fmt.Sprint(1900+i), 0), cell(fmt.Sprintf("20%02d-03", i), 0), cell(map[bool]string{true: "Yes", false: "No"}[i%3 == 0], 0), cell("its trees", 0), cell("A very long and quiet valley where nothing much has ever happened to anybody. <b>So they say</b>.", 0)}
		if i == 4 {
			x.cells[0] = tableCell{Why: "The pages that were read don't say it."}
		}
		x.cells[1].Was, x.cells[1].How = "1,234 acres", tableTwice
		if i%2 == 1 && i > 20 {
			x.cells[0].More = "with its <b>lakes</b> and moor, as of 2025"
		}
		in = append(in, x)
	}
	page, err := r.page(in, []tableLeft{{`Elsewhere "x"`, "it isn't there <b>", "https://example.org/x"}, {"Nowhere", "no page", "javascript:alert(1)"}}, []string{"The largest has 29,005 km²."}, true)
	if err != nil {
		t.Fatal(err)
	}
	return r, page
}

func TestATablesPageInABrowser(t *testing.T) {
	_, page := tablePageOf(t)
	if strings.Contains(page, "</script><script>window") || strings.Contains(page, `href="javascript:`) || strings.Contains(page, "<b>") || strings.Contains(page, "Parks <of>") {
		t.Error("something a page said is part of this one")
	}
	if f := os.Getenv("CHIMERA_TABLE_PAGE"); f != "" { // another table's, to look at
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		page = string(b)
	}
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	rig, why := startPageRig(ctx, true)
	if rig == nil {
		t.Fatal(why)
	}
	defer rig.stop()
	js := func(what string) string {
		t.Helper()
		res, err := rig.cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": "(() => { const all = (s) => [...document.querySelectorAll(s)], one = (s) => document.querySelector(s), rows = () => all('#body tr').length, first = () => one('#body th').innerText, put = (e, v) => { e.value = v; e.dispatchEvent(new Event('input')); e.dispatchEvent(new Event('change')); }; " + what + " })()", "returnByValue": true})
		var v struct {
			Result struct {
				Value any `json:"value"`
			} `json:"result"`
			Exception *struct {
				Text      string `json:"text"`
				Exception struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		if err == nil {
			err = json.Unmarshal(res, &v)
		}
		if err != nil || v.Exception != nil {
			t.Fatalf("%s: %v %+v", what, err, v.Exception)
		}
		return fmt.Sprint(v.Result.Value)
	}
	shot := func(name string) {
		dir := os.Getenv("CHIMERA_TABLE_SHOTS")
		if dir == "" {
			return
		}
		res, err := rig.cc.call(ctx, "Page.captureScreenshot", map[string]any{"format": "png"})
		var v struct{ Data string }
		if err == nil && json.Unmarshal(res, &v) == nil {
			if b, err := base64.StdEncoding.DecodeString(v.Data); err == nil {
				_ = os.WriteFile(dir+"/"+name+".png", b, 0o644)
			}
		}
	}
	own := os.Getenv("CHIMERA_TABLE_PAGE") == ""
	for _, wide := range []int{1200, 390} {
		if _, err := rig.cc.call(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{"width": wide, "height": 844, "deviceScaleFactor": 1, "mobile": wide < 700}); err != nil {
			t.Fatal(err)
		}
		log, err := rig.show(ctx, page, "", "")
		if err != nil {
			t.Fatal(err)
		}
		shot(fmt.Sprint("table-", wide))
		over := js("return document.documentElement.scrollWidth - innerWidth")
		if over != "0" {
			t.Errorf("at %d pixels it's %s too wide", wide, over)
		}
		all := js("return rows()")
		if n := js("return JSON.parse(one('#data').textContent).rows.length"); all != n {
			t.Errorf("%s rows of %s", all, n)
		}
		if got := js("return first() + ' ' + one('#body tr').children.length"); own && got != "Park 30 7" { // the largest first, as the plan wants
			t.Errorf("at %d it begins with %s", wide, got)
		}
		// Every column sorts, both ways, and loses nothing.
		if got := js("let bad = []; const n = rows(); for (const i of one('#by').options) for (const k of [0, 1]) { put(one('#by'), i.value); one('#up').click(); if (rows() !== n) bad.push(i.text); } return bad.join()"); got != "" {
			t.Errorf("sorted by %s it has other rows", got)
		}
		// A cell opens the words and the page it was taken from, and closes again.
		if got := js("one('#body td button:not(.no)').click(); const p = one('#panel'); return [p.hidden, !!p.querySelector('blockquote').innerText, p.querySelector('a').target, p.querySelector('a').protocol].join()"); got != "false,true,_blank,https:" && got != "false,true,_blank,http:" {
			t.Errorf("a cell says %s", got)
		}
		shot(fmt.Sprint("cell-", wide))
		if got := js("document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })); return one('#panel').hidden"); got != "true" {
			t.Error("Escape doesn't close it")
		}
		if own {
			for _, x := range []struct{ do, want string }{
				{"put(one('#by'), 0); if (one('#up').innerText.includes('Down')) one('#up').click(); return first() + ' ' + all('#body th').pop().innerText", "Park 01 Park 05"}, // an empty cell last
				{"one('#up').click(); return first() + ' ' + all('#body th').pop().innerText", "Park 30 Park 05"},                                                                // whichever way
				{"put(one('#q'), 'TREES 1929'); return [rows(), one('#count').innerText].join()", "1,1 of 30 rows"},
				{"one('#clear').click(); return [rows(), one('#q').value, one('#clear').hidden].join()", "30,,true"},
				{"one('#bf').click(); const f = all('#filters .f')[0].querySelectorAll('input'); put(f[0], '20000'); put(f[1], '22005'); return [rows(), one('#bf').innerText].join()", "3,Filters (1)"},
				{"one('#clear').click(); const f = all('#filters .f')[2].querySelectorAll('input'); put(f[0], '2010'); put(f[1], '2012-03'); return rows()", "3"},
				{"one('#clear').click(); put(all('#filters .f')[3].querySelector('select'), 'Yes'); return rows()", "10"},
				{"one('#clear').click(); put(all('#filters .f')[0].querySelectorAll('input')[0], '99999999'); return [rows(), one('#none').hidden].join()", "0,false"},
				{"one('#clear').click(); one('#bc').click(); all('#cols input')[1].click(); return [one('#body tr').children.length, one('#body').innerText.includes('1905')].join()", "6,false"},
				{"all('#cols input')[1].click(); return one('#body tr').children.length", "7"},
				{"all('#body tr')[0].children[2].querySelector('button').click(); return one('#says').innerText.replace(/\\s+/g, ' ')", "Park 30: Founded 1929 It has 295 km2 </script><script>window.broke = 1</script> of forest & moor. It stands there as 1,234 acres. Chimera put it into the column's unit. https://example.org/park?a=1&b=2 Two computers read this, each by itself, and agree."},
				{"one('#shut').click(); one('#body th button').click(); return one('#says').innerText.trim().split('\\n')[0]", "Park 30"},
				{"one('#shut').click(); return [typeof window.broke, all('b').length, document.title, all('.left li').map((x) => x.textContent).join('/')].join()", "undefined,0,Parks <of> the north,Elsewhere \"x\": it isn't there <b>./Nowhere: no page."},
			} {
				if got := js(x.do); got != x.want {
					t.Errorf("at %d: %s\n got  %s\n want %s", wide, x.do, got, x.want)
				}
			}
		}
		if os.Getenv("CHIMERA_TABLE_SHOTS") != "" { // what stands under the table
			js("all('details').forEach((d) => { d.open = true; }); one('h2').scrollIntoView(); return 1")
			shot(fmt.Sprint("below-", wide))
		}
		log.mu.Lock()
		if len(log.exceptions)+len(log.errors)+len(log.failed) > 0 {
			t.Errorf("at %d: %v %v %v", wide, log.exceptions, log.errors, log.failed)
		}
		log.mu.Unlock()
	}
	// What a message lists itself stays in its order until somebody sorts it.
	r := &tableRun{own: true, p: &tablePlan{One: "park", order: 0, rank: -1, Columns: []*tableColumn{aColumn(tableNumber, "Size", "km²")}}, n: map[string]int{}, who: map[string]int{}, began: time.Now()}
	var in []*tableThing
	for i, name := range []string{"Zebra Park", "Alder Park", "Moor Park"} {
		x := aRow(name, aFigure(float64(10*i+5)))
		x.place = i + 1
		in = append([]*tableThing{x}, in...)
	}
	listed, err := r.page(in, nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rig.show(ctx, listed, "", ""); err != nil {
		t.Fatal(err)
	}
	names := "return all('#body th').map((x) => x.innerText.trim()).join() + ', ' + one('#by').selectedOptions[0].text"
	for _, x := range [][2]string{{names, "Zebra Park,Alder Park,Moor Park, In your order"}, {"one('#up').click(); " + names, "Moor Park,Alder Park,Zebra Park, In your order"}, {"one('#up').click(); put(one('#by'), -1); " + names, "Alder Park,Moor Park,Zebra Park, Sort by Park"}, {"put(one('#by'), -2); " + names, "Zebra Park,Alder Park,Moor Park, In your order"}} {
		if got := js(x[0]); got != x[1] {
			t.Errorf("%s\n got  %s\n want %s", x[0], got, x[1])
		}
	}
}

// A 0 is a figure like any other: without it the page would compare nothing with numbers, sort in a jumble, and leave those
// rows out of "at most 5".
func TestAZeroOnATablesPage(t *testing.T) {
	r := &tableRun{p: &tablePlan{One: "team", order: 0, rank: -1, Columns: []*tableColumn{aColumn(tableNumber, "Titles", "titles")}}, n: map[string]int{}, who: map[string]int{}, began: time.Now()}
	page, err := r.page([]*tableThing{aRow("Cedar", aFigure(5)), aRow("Elk", aFigure(0))}, nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []string{`{"v":"5","n":5`, `{"v":"0","n":0`} {
		if !strings.Contains(page, x) {
			t.Errorf("not in the page's data: %s", x)
		}
	}
}
