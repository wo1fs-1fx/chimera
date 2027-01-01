package main

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What a table from the web leaves (hydra_table.go): in the reply the table itself, up to forty rows of it, each with its
// source; and in the chat's folder a page with all of it, to sort, filter and search, where every value opens the words it
// was taken from, and a CSV. The page is one file and asks nobody for anything. A first version comes once twenty rows
// stand, and newer ones as it grows.

//go:embed hydra_table_page.html
var tablePageHTML string

const (
	tableRowsShown = 40 // in the reply
	tableFirst     = 20 // rows the first version has
)

// tableShown is what was shown of a table so far.
type tableShown struct {
	dir  string // where it's put together
	rows int    // the last version had
	at   time.Time
	last string // that version, to know whether anything changed
}

type tablePageData struct {
	One     string            `json:"one"`
	Columns []tablePageColumn `json:"columns"`
	Rows    []tablePageRow    `json:"rows"`
	Order   int               `json:"order"`
	Up      bool              `json:"up"`
}

type tablePageColumn struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Unit   string `json:"unit,omitempty"`
	Counts string `json:"counts,omitempty"`
}

type tablePageRow struct {
	Name  string          `json:"name"`
	URL   string          `json:"url"`
	What  string          `json:"what,omitempty"`
	Cells []tablePageCell `json:"cells"`
}

type tablePageCell struct {
	V   *string `json:"v"` // null for an empty one
	N   float64 `json:"n"` // also 0: a figure like any other
	W   string  `json:"w,omitempty"`
	U   string  `json:"u,omitempty"`
	Was string  `json:"was,omitempty"`
	M   string  `json:"m,omitempty"`
	How string  `json:"how,omitempty"`
	Why string  `json:"why,omitempty"`
}

// sorted is the rows in the table's own order: by the column the plan names, the largest figures first unless the message
// wants the smallest, else by name. Those without a value there come last.
func (r *tableRun) sorted(in []*tableThing) []*tableThing {
	in = slices.Clone(in)
	k := r.p.order
	if r.asListed() {
		slices.SortStableFunc(in, func(a, b *tableThing) int { return a.place - b.place })
		return in
	}
	slices.SortStableFunc(in, func(a, b *tableThing) int {
		if k >= 0 {
			x, y := a.cells[k], b.cells[k]
			if x.empty() != y.empty() {
				return map[bool]int{true: 1, false: -1}[x.empty()]
			}
			d := strings.Compare(foldName(x.Value), foldName(y.Value))
			if kind := r.p.Columns[k].Kind; kind == tableNumber || kind == tableYear {
				d = cmp.Compare(x.Num, y.Num)
			}
			if !r.p.up {
				d = -d
			}
			if d != 0 {
				return d
			}
		}
		return strings.Compare(foldName(a.name), foldName(b.name))
	})
	return in
}

const tableAsListed = -2 // the page's word for that order

// asListed is whether the rows keep the order in which the message lists them.
func (r *tableRun) asListed() bool { return r.own && r.p.rank < 0 }

// alike is what the pages say with every figure of a column, "" when they differ: then each says it itself.
func (r *tableRun) alike(in []*tableThing, k int) string {
	all, n := "", 0
	for _, t := range in {
		if c := t.cells[k]; !c.empty() {
			if n++; n > 1 && c.More != all {
				return ""
			}
			all = c.More
		}
	}
	return all
}

// nameHead is what the column with the names is called.
func (p *tablePlan) nameHead() string { return inCapitals(firstOf(p.One, "name")) }

// source is the page a row comes from: the one most of its cells do.
func (t *tableThing) source() string {
	n, best := map[string]int{}, ""
	for _, c := range t.cells {
		if !c.empty() {
			if n[c.URL]++; n[c.URL] > n[best] {
				best = c.URL
			}
		}
	}
	if t.article != "" && n[t.article] > 0 && 2*n[t.article] >= n[best] {
		return t.article
	}
	return firstOf(best, t.page())
}

// page is the table as a page of its own.
func (r *tableRun) page(in []*tableThing, out []tableLeft, says []string, final bool) (string, error) {
	p := r.p
	d := tablePageData{One: p.nameHead(), Order: p.order, Up: p.up}
	if r.asListed() { // as they come
		d.Order, d.Up = tableAsListed, true
		in = r.sorted(in)
	}
	for _, c := range p.Columns {
		d.Columns = append(d.Columns, tablePageColumn{c.Name, c.Kind, c.Unit, c.Counts})
	}
	for _, t := range in {
		row := tablePageRow{Name: t.name, URL: t.source(), What: t.what}
		for _, c := range t.cells {
			x := tablePageCell{Why: c.Why}
			if !c.empty() {
				v := c.Value
				x = tablePageCell{V: &v, N: c.Num, W: c.Words, U: c.URL, Was: c.Was, M: c.More, How: c.How}
			}
			row.Cells = append(row.Cells, x)
		}
		d.Rows = append(d.Rows, row)
	}
	data, err := json.Marshal(d) // with < as \u003c, so nothing in it ends the script
	if err != nil {
		return "", err
	}
	var b strings.Builder
	section := func(title string, lines ...string) {
		if len(lines) > 0 {
			b.WriteString("<h2>" + html.EscapeString(title) + "</h2>\n")
			for _, l := range lines {
				b.WriteString("<p>" + html.EscapeString(l) + "</p>\n")
			}
		}
	}
	if !final {
		section("Still growing", "More is being read at this moment, and a newer version takes this one's place.")
	}
	if final {
		section("Check these first", r.first...)
	}
	section("What stands out", says...)
	rules := []string{}
	if len(p.Belongs) > 0 {
		rules = append(rules, "It belongs when: "+strings.Join(p.Belongs, "; ")+".")
	}
	if len(p.Out) > 0 {
		rules = append(rules, "It doesn't: "+strings.Join(p.Out, "; ")+".")
	}
	for _, x := range p.Limits {
		rules = append(rules, fmt.Sprintf("%s: %s, as the message says (%s).", p.Columns[x.col].Name, limitWords(x), firstOf(x.Asked, "its own words")))
	}
	section("What belongs in it", rules...)
	if len(out) > 0 {
		fmt.Fprintf(&b, "<h2>Left out</h2>\n<details><summary>%s looked at and not in the table, each with why</summary><ul class=\"left\">\n", countOf(len(out), "thing", "things"))
		for _, x := range out {
			name := html.EscapeString(x.name)
			if strings.HasPrefix(x.url, "http") {
				name = `<a href="` + html.EscapeString(x.url) + `" target="_blank" rel="noopener noreferrer">` + name + "</a>"
			}
			b.WriteString("<li>" + name + ": " + html.EscapeString(strings.TrimSuffix(x.why, ".")) + ".</li>\n")
		}
		b.WriteString("</ul></details>\n")
	}
	section("How it was made", r.made(in)...)
	return strings.NewReplacer("{{title}}", html.EscapeString(p.Title), "{{lead}}", html.EscapeString(p.Row+" Looked up on "+time.Now().Format("January 2, 2006")+"."), "{{below}}", b.String(), "{{data}}", string(data)).Replace(tablePageHTML), nil
}

func limitWords(x *tableLimit) string {
	var s []string
	if x.least != "" {
		s = append(s, "at least "+x.least)
	}
	if x.most != "" {
		s = append(s, "at most "+x.most)
	}
	return andList(s)
}

// cellsOf is how many cells of some rows are filled, and how many there are.
func cellsOf(in []*tableThing) (full, all int) {
	for _, t := range in {
		for _, c := range t.cells {
			if all++; !c.empty() {
				full++
			}
		}
	}
	return full, all
}

// thin is what's said first of a table of which less than half is there. What only shows that a thing belongs, its day or which side it's on,
// stands in every row, or the row wouldn't be there: that counts for nothing.
func (r *tableRun) thin(in []*tableThing) string {
	full, all := 0, 0
	for k, c := range r.p.Columns {
		if slices.ContainsFunc(r.p.Limits, func(x *tableLimit) bool { return x.col == k }) && strings.TrimSpace(c.Asked) == "" || c.Kind == tableOne && r.p.compares() && r.p.names(c.Of) {
			continue
		}
		for _, t := range in {
			if all++; !t.cells[k].empty() {
				full++
			}
		}
	}
	if 2*full >= all {
		return ""
	}
	return fmt.Sprintf("Less than half of what you asked for could be found: %s of %s. For the rest, no page that was read says it.", fmtNum(full), countOf(all, "cell", "cells"))
}

// made is how a table came about, as a program counted it.
func (r *tableRun) made(in []*tableThing) (out []string) {
	full, all := cellsOf(in)
	r.mu.Lock()
	defer r.mu.Unlock()
	var who []string
	for name := range r.who {
		who = append(who, name)
	}
	slices.SortFunc(who, func(a, b string) int { return 1000*(r.who[b]-r.who[a]) + strings.Compare(a, b) })
	for i, name := range who {
		who[i] = name + " " + fmtNum(r.who[name])
	}
	if len(who) > 0 {
		out = append(out, fmt.Sprintf("By models on your own computers, in %s. Answers each gave: %s.", aboutLong(time.Since(r.began)), strings.Join(who, ", ")))
	}
	if n := r.n["names found"]; n > 0 {
		out = append(out, fmt.Sprintf("%s came up, %s once all forms of one were put together. %d looked as if they might belong and were looked up, %d are in the table.", countOf(n, "name", "names"), countOf(r.n["things"], "thing", "things"), len(r.things), len(in)))
	}
	s := fmt.Sprintf("%d of %s are filled.", full, countOf(all, "cell", "cells"))
	if n := r.n["cells sent back"]; n > 0 {
		s += fmt.Sprintf(" %s didn't hold against their page at first, and %d of those were put right.", countOf(n, "answer", "answers"), r.n["cells put right"])
	}
	if a, d := r.n["cells two read alike"], r.n["cells two read differently"]; a+d > 0 {
		same := fmt.Sprintf(" %d times", a)
		if d == 0 {
			same = ""
		} else if a == 1 {
			same = " once"
		}
		s += fmt.Sprintf(" %s read by two computers, which said the same%s.", countOf(a+d, "cell was", "cells were"), same)
	}
	if n := r.n["cells read again"]; n > 0 {
		s += fmt.Sprintf(" %s read again in another unit, since a model had %s in mind that way.", countOf(n, "figure was", "figures were"), map[bool]string{true: "it", false: "them"}[n == 1])
	}
	out = append(out, s)
	if r.web != nil && r.web.noSearch != "" {
		out = append(out, "DuckDuckGo asked for a pause on the way, so from then on nothing was searched for there.")
	}
	return append(out, "A program saw to it that each value stands in the words it came with, and took those from the page itself. It can't tell whether a page is right.")
}

// aboutLong is how long something took, in words.
func aboutLong(d time.Duration) string {
	if d < 90*time.Second {
		return countOf(max(int(d.Seconds()), 1), "second", "seconds")
	}
	return countOf(int(d.Round(time.Minute)/time.Minute), "minute", "minutes")
}

// csv is the table as a spreadsheet reads it.
func (r *tableRun) csv(in []*tableThing) []byte {
	var b bytes.Buffer
	b.WriteString("\ufeff") // so that Excel reads its letters right
	w := csv.NewWriter(&b)
	head := []string{r.p.nameHead()}
	for _, c := range r.p.Columns {
		head = append(head, c.head())
	}
	more := slices.ContainsFunc(in, func(t *tableThing) bool {
		return slices.ContainsFunc(t.cells, func(c tableCell) bool { return c.More != "" })
	})
	if head = append(head, r.p.linkHead()); more {
		head = append(head, "Notes")
	}
	_ = w.Write(head)
	for _, t := range r.sorted(in) {
		row := []string{plainCell(t.name)}
		var notes []string
		for k, c := range t.cells {
			if c.More != "" {
				notes = append(notes, r.p.Columns[k].Name+": "+c.More)
			}
			switch {
			case c.empty():
				row = append(row, "")
			case r.p.Columns[k].Kind == tableNumber:
				row = append(row, strconv.FormatFloat(c.Num, 'f', -1, 64))
			default:
				row = append(row, plainCell(c.Value))
			}
		}
		if row = append(row, t.source()); more {
			row = append(row, plainCell(strings.Join(notes, "; ")))
		}
		_ = w.Write(row)
	}
	w.Flush()
	return b.Bytes()
}

// plainCell is words from the web as a spreadsheet mustn't take them for a formula.
func plainCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

var tableMarks = strings.NewReplacer("[", "(", "]", ")", "`", "'", "**", "", "*", "×", "~~", "~")

// markdown is the table as it stands in the reply.
func (r *tableRun) markdown(in []*tableThing) string {
	head, rule := []string{r.p.nameHead()}, []string{"---"}
	for _, c := range r.p.Columns {
		head = append(head, tableMarks.Replace(c.head()))
		rule = append(rule, map[bool]string{true: "---:", false: "---"}[c.Kind == tableNumber || c.Kind == tableYear])
	}
	out := []string{tableRow(append(head, r.p.linkHead())), "| " + strings.Join(append(rule, "---"), " | ") + " |"}
	for _, t := range r.sorted(in)[:min(len(in), tableRowsShown)] {
		row := []string{tableMarks.Replace(t.name)}
		for k, c := range t.cells {
			s := shortLine(firstOf(c.Value, "–"), 180)
			if c.More != "" && r.alike(in, k) == "" {
				s += " (" + c.More + ")"
			}
			row = append(row, tableMarks.Replace(s))
		}
		from := ""
		if u := t.source(); u != "" {
			from = "[" + webHost(u) + "](" + strings.NewReplacer(")", "%29", "(", "%28").Replace(u) + ")"
		}
		out = append(out, tableRow(append(row, from)))
	}
	return strings.Join(out, "\n")
}

// reply is the reply's words: what stands out, the table, and what isn't there.
func (r *tableRun) reply(in []*tableThing, out []tableLeft, says []string, final bool) string {
	var parts []string
	thin := ""
	if final {
		if thin = r.thin(in); thin != "" {
			says = append([]string{thin}, says...)
		}
	}
	if len(says) > 0 {
		parts = append(parts, strings.Join(says, " "))
	}
	parts = append(parts, r.markdown(in))
	var notes []string
	if final {
		for _, s := range r.first {
			notes = append(notes, "**"+strings.Replace(tableMarks.Replace(s), ": ", ":** ", 1))
		}
	}
	if n := len(in) - tableRowsShown; n > 0 {
		notes = append(notes, fmt.Sprintf("And %d more are on the page.", n))
	}
	for k, c := range r.p.Columns {
		if s := r.alike(in, k); s != "" {
			notes = append(notes, fmt.Sprintf("%s, as the pages have it: %s.", c.Name, strings.TrimSuffix(tableMarks.Replace(s), ".")))
		}
	}
	if full, all := cellsOf(in); final && full < all && thin == "" {
		notes = append(notes, fmt.Sprintf("%s empty: no page that was read says it.", countOf(all-full, "cell is", "cells are")))
	}
	some := func(names []string) string { // the first of many
		if n := len(names); n > 6 {
			names = append(slices.Clone(names[:5]), fmt.Sprintf("%d others", n-5))
		}
		return andList(names)
	}
	var late, never, gone, bare []string
	why := ""
	for _, x := range out {
		name := tableMarks.Replace(x.name)
		switch {
		case x.why == tableNoTime:
			late = append(late, name)
		case strings.HasPrefix(x.why, tableUnlooked):
			never, why = append(never, name), strings.TrimPrefix(strings.TrimPrefix(x.why, tableUnlooked), ": ")
		case r.own:
			gone = append(gone, name+" ("+tableMarks.Replace(shortLine(x.why, 90))+")")
		}
	}
	for _, t := range in {
		if r.own && !slices.ContainsFunc(t.cells, func(c tableCell) bool { return !c.empty() }) {
			bare = append(bare, tableMarks.Replace(t.name))
		}
	}
	if final {
		if len(bare) > 0 {
			notes = append(notes, "Nothing could be found about "+some(bare)+".")
		}
		if len(gone) > 0 {
			notes = append(notes, "Of those you listed these aren't in it: "+some(gone)+".")
		}
		if len(late) > 0 {
			notes = append(notes, map[bool]string{true: "It was stopped before these were looked up: ", false: "There was no time left to look these up: "}[r.l.stopped()]+some(late)+".")
		}
		if len(never) > 0 {
			notes = append(notes, "These were never searched for, since "+why+": "+some(never)+".")
		}
		if r.p.many > len(in) && !r.l.stopped() {
			if len(late)+len(never) > 0 {
				notes = append(notes, fmt.Sprintf("You asked for %d, and %s in the table.", r.p.many, countOf(len(in), "is", "are")))
			} else {
				notes = append(notes, fmt.Sprintf("You asked for %d, and that's how many could be shown to belong.", r.p.many))
			}
		}
		notes = append(notes, "The page has all of it, to sort, filter and search. Pick a value there to see the words it was taken from.")
	} else {
		notes = append(notes, "It grows while the rest is being looked up.")
	}
	return strings.Join(append(parts, strings.Join(notes, " ")), "\n\n")
}

// bring puts the table as it stands into the chat's folder and shows it under the block. It gives how many rows it has.
func (r *tableRun) bring(says []string, final bool) (rows int, reply string) {
	in, out := r.rows()
	in = r.chosen(in, &out)
	if len(in) == 0 {
		return 0, ""
	}
	if r.l.waits != nil {
		r.l.waits.brings(r, in, out)
	}
	page, err := r.page(in, out, says, final)
	if err != nil {
		log.Printf("hydra: a table couldn't be written: %v", err)
		return 0, ""
	}
	if r.shown.dir == "" {
		if r.shown.dir, err = os.MkdirTemp("", "chimera-table-*"); err != nil {
			log.Printf("hydra: a table couldn't be written: %v", err)
			return 0, ""
		}
	}
	name := folderNameFrom(r.p.Title)
	reply = r.reply(in, out, says, final)
	if err = os.WriteFile(filepath.Join(r.shown.dir, name+".html"), []byte(page), 0o644); err == nil {
		err = os.WriteFile(filepath.Join(r.shown.dir, name+".csv"), r.csv(in), 0o644)
	}
	if err != nil {
		log.Printf("hydra: a table couldn't be written: %v", err)
		return len(in), reply
	}
	r.l.brings(r.shown.dir, name+".html", name+".csv")
	r.shown.rows, r.shown.at = len(in), time.Now()
	return len(in), reply
}

// chosen is as many rows as were asked for: those that come first by their figures where the message wants the largest or
// the oldest, else those that were picked first, and any that say next to nothing last.
func (r *tableRun) chosen(in []*tableThing, out *[]tableLeft) []*tableThing {
	if r.p.many == 0 || len(in) <= r.p.many {
		return in
	}
	if k := r.p.rank; k >= 0 {
		in = r.sorted(in)
		for _, t := range in[r.p.many:] {
			why := r.p.Columns[k].unranked()
			if !t.cells[k].empty() {
				why = fmt.Sprintf("%s: %s, and %d others come before it", r.p.Columns[k].Name, r.p.Columns[k].withUnit(t.cells[k].Value), r.p.many)
			}
			*out = append(*out, tableLeft{t.name, why, t.page()})
		}
		return in[:r.p.many]
	}
	bare := func(t *tableThing) int {
		n := 0
		for _, c := range t.cells {
			if !c.empty() {
				n++
			}
		}
		return map[bool]int{true: 1, false: 0}[2*n < len(t.cells)]
	}
	in = slices.Clone(in)
	slices.SortStableFunc(in, func(a, b *tableThing) int { return bare(a) - bare(b) })
	for _, t := range in[r.p.many:] {
		*out = append(*out, tableLeft{t.name, fmt.Sprintf("it belongs too, but %d were asked for, and others were picked before it", r.p.many), t.page()})
	}
	return in[:r.p.many]
}

// showing shows the table once enough of it stands, and again as it grows.
func (r *tableRun) showing(over <-chan struct{}) {
	look := time.NewTicker(hydraLook)
	defer look.Stop()
	for {
		select {
		case <-over:
			return
		case <-r.l.ctx.Done():
			return
		case <-look.C:
		}
		in, _ := r.rows()
		r.mu.Lock()
		first, was, at := min(tableFirst, max(len(r.things)/2, 5)), r.shown.rows, r.shown.at
		r.mu.Unlock()
		if n := len(in); was == 0 && n >= first || was > 0 && n >= was+max(was/4, 3) && time.Since(at) > tableAnew {
			if _, reply := r.bring(nil, false); reply != "" {
				r.replies(reply)
			}
		}
	}
}

// tableAnew is how long a version stands at least (a test's own).
var tableAnew = 40 * time.Second

// replies puts words under the block while the run goes on.
func (r *tableRun) replies(text string) {
	_ = r.l.app.changeRun(r.l.run, func(run *LongRun, m *SessionMessage) error {
		if run.State != "working" {
			return errRunOver
		}
		m.Content = text
		return nil
	})
}
