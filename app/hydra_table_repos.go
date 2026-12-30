package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Where the rows of a table are AI models or software (hydra_table.go), the two places that keep a record of nearly every
// one of them: Hugging Face and GitHub, asked through the doors they have for programs. A record says in figures what a
// page seldom does: the day, the license, the size of each file, the stars. Other forms of one model (its files made
// smaller, a small change by somebody else) go with the one they were made from.

// tableRepo is a thing's place there.
type tableRepo struct {
	id, url string
	models  bool   // Hugging Face
	by      string // who put it there
	made    string // the day: 2026-12-03, "" where nobody knows it
	says    string // what's known of it, in a line
	lines   []string
}

// Tests stand in others.
var codeAPI, codeRaw = "https://api.github.com", "https://raw.githubusercontent.com"

type hubModel struct {
	ID          string    `json:"id"`
	Created     time.Time `json:"createdAt"`
	Likes       int       `json:"likes"`
	Downloads   int       `json:"downloads"`
	Kind        string    `json:"pipeline_tag"`
	Tags        []string  `json:"tags"`
	Safetensors struct {
		Total float64 `json:"total"`
		Bytes float64 `json:"totalFileSize"`
	} `json:"safetensors"`
	Gguf struct {
		Total   float64 `json:"total"`
		Context float64 `json:"context_length"`
	} `json:"gguf"`
	Base struct {
		Relation string `json:"relation"`
		Models   []struct {
			ID string `json:"id"`
		} `json:"models"`
	} `json:"baseModels"`
	Card struct {
		License     any    `json:"license"`
		LicenseName string `json:"license_name"`
	} `json:"cardData"`
	Files []struct {
		Name string  `json:"rfilename"`
		Size float64 `json:"size"`
	} `json:"siblings"`
}

type ghRepo struct {
	FullName string `json:"full_name"`
	Name     string `json:"name"`
	URL      string `json:"html_url"`
	About    string `json:"description"`
	Language string `json:"language"`
	Created  string `json:"created_at"`
	Pushed   string `json:"pushed_at"`
	Stars    int    `json:"stargazers_count"`
	Forks    int    `json:"forks_count"`
	Owner    struct {
		Login string `json:"login"`
	} `json:"owner"`
	License struct {
		Name string `json:"spdx_id"`
	} `json:"license"`
	Topics []string `json:"topics"`
}

func (w *tableWeb) json(ctx context.Context, link string, into any) bool {
	a, err := w.get(ctx, link, "application/json", 16<<20)
	return err == nil && json.Unmarshal(a.body, into) == nil
}

// since is the first day the message lets a row be from, "" for any.
func (p *tablePlan) since() string {
	for _, x := range p.Limits {
		if k := p.Columns[x.col].Kind; x.least != "" && (k == tableDate || k == tableYear) {
			if d := datesIn(x.least); len(d) > 0 {
				return d[0]
			}
		}
	}
	return ""
}

func (r *tableRun) findRepos(ctx context.Context) []tableFound {
	if r.p.Subject == "AI models" {
		return r.findModels(ctx)
	}
	return r.findCode(ctx)
}

const hfFields = "&expand[]=createdAt&expand[]=likes&expand[]=downloads&expand[]=pipeline_tag&expand[]=safetensors&expand[]=baseModels&expand[]=gguf"

// formRe is what a name ends in that only says in which form its files are.
var formRe = regexp.MustCompile(`(?i)[-_.](?:gguf|mlx|awq|gptq|onnx|exl[23]|nvfp4|fp4|fp8|fp16|bf16|int[48]|[348][-_.]?bits?|i?q\d\w*|safetensors|quantized|qat|hf)$`)

func coreName(id string) string {
	n := id[strings.LastIndexByte(id, '/')+1:]
	for formRe.MatchString(n) {
		n = formRe.ReplaceAllString(n, "")
	}
	return n
}

// day is when a model was put online. Everything that was there before Hugging Face kept the day has March 2, 2022 for it.
func (m hubModel) day() string {
	if d := m.Created.Format("2006-01-02"); d != "2022-03-02" {
		return d
	}
	return ""
}

// recordsOf finds the place at Hugging Face of the AI models that the message lists itself.
func (r *tableRun) recordsOf(things []*tableThing) {
	if r.p.Subject != "AI models" {
		return
	}
	ctx, stop := context.WithDeadline(r.l.ctx, r.until(.3))
	defer stop()
	for _, t := range things {
		var ms []hubModel
		q := r.web.searchFor(t.name)
		if q == "" || !r.web.json(ctx, hfBase+"/api/models?search="+url.QueryEscape(q)+"&sort=downloads&direction=-1&limit=20"+hfFields, &ms) {
			continue
		}
		if i := slices.IndexFunc(ms, func(m hubModel) bool { return m.formOf() == "" && r.p.key(coreName(m.ID)) == r.p.key(t.name) }); i >= 0 {
			t.repo = ms[i].found().repo
		}
	}
}

func (r *tableRun) findModels(ctx context.Context) (found []tableFound) {
	since := r.p.since()
	all := map[string]hubModel{}
	var order []string
	take := func(ms []hubModel) {
		for _, m := range ms {
			if _, had := all[m.ID]; !had && m.ID != "" && m.day() >= since {
				all[m.ID] = m
				order = append(order, m.ID)
			}
		}
	}
	for _, sort := range []string{"trendingScore", "likes", "downloads"} {
		var ms []hubModel
		if r.web.json(ctx, hfBase+"/api/models?sort="+sort+"&direction=-1&limit=500"+hfFields, &ms) {
			take(ms)
		}
	}
	forms := map[string]int{} // how many forms there are of one that isn't there itself
	for _, id := range order {
		if m := all[id]; m.formOf() != "" {
			if _, there := all[m.formOf()]; !there {
				forms[m.formOf()]++
			}
		}
	}
	var gone []string
	for id := range forms {
		gone = append(gone, id)
	}
	slices.SortFunc(gone, func(a, b string) int { return forms[b]*1000 - forms[a]*1000 + strings.Compare(a, b) })
	for _, id := range gone[:min(len(gone), 12)] {
		var m hubModel
		if r.web.json(ctx, hfBase+"/api/models/"+id+"?x=1"+hfFields, &m) {
			take([]hubModel{m})
		}
	}
	for _, id := range order {
		if m := all[id]; m.formOf() == "" {
			found = append(found, m.found())
		} else if _, there := all[m.formOf()]; there { // its forms say that people use it
			found = append(found, tableFound{name: coreName(m.formOf()), by: "form " + id})
		}
	}
	return found
}

// formOf is the model this one is only another form of, "" for one of its own.
func (m hubModel) formOf() string {
	if len(m.Base.Models) == 0 {
		return ""
	}
	base := m.Base.Models[0].ID
	maker := func(id string) string { a, _, _ := strings.Cut(id, "/"); return strings.ToLower(a) }
	if m.Base.Relation == "finetune" && maker(base) == maker(m.ID) && !strings.EqualFold(coreName(base), coreName(m.ID)) {
		return ""
	}
	return base
}

func (m hubModel) found() tableFound {
	by, _, _ := strings.Cut(m.ID, "/")
	x := &tableRepo{id: m.ID, url: hfBase + "/" + m.ID, models: true, by: by, made: m.day()}
	x.says = fmt.Sprintf("by %s, put online %s, %s, %s likes, %s downloads", by, firstOf(x.made, "before March 2022"), firstOf(m.Kind, "no kind given"), fmtNum(m.Likes), fmtNum(m.Downloads))
	if n := max(m.Safetensors.Total, m.Gguf.Total); n > 0 {
		x.says += ", " + bigCount(n) + " parameters"
	}
	x.says, _ = guardWebText(x.says)
	return tableFound{name: coreName(m.ID), by: "Hugging Face", repo: x}
}

func (r *tableRun) findCode(ctx context.Context) (found []tableFound) {
	since := r.p.since()
	seen := map[string]bool{}
	for _, q := range []string{r.p.One, strings.Join(docTokens(r.p.Title), " ")} {
		if q = r.web.searchFor(q); q == "" || seen[q] {
			continue
		}
		seen[q] = true
		if since != "" {
			q += " created:>=" + (since + "-01-01")[:max(len(since), 10)]
		}
		var ans struct {
			Items []ghRepo `json:"items"`
		}
		if !r.web.json(ctx, codeAPI+"/search/repositories?"+url.Values{"q": {q}, "sort": {"stars"}, "order": {"desc"}, "per_page": {"60"}}.Encode(), &ans) {
			continue
		}
		for _, x := range ans.Items {
			if !seen[x.FullName] {
				seen[x.FullName] = true
				found = append(found, x.found())
			}
		}
	}
	return found
}

func (x ghRepo) found() tableFound {
	g := &tableRepo{id: x.FullName, url: x.URL, by: x.Owner.Login, made: x.Created[:min(len(x.Created), 10)]}
	about, _ := guardWebText(shortLine(x.About, 200))
	g.says = fmt.Sprintf("%s. %s stars, by %s", about, fmtNum(x.Stars), x.Owner.Login)
	g.lines = []string{"Record at GitHub: " + x.FullName + ", put online by " + x.Owner.Login, "At GitHub since: " + dayWords(x.Created) + ", which needn't be the day it came out", "Last worked on: " + dayWords(x.Pushed),
		"Stars: " + fmtNum(x.Stars), "Forks: " + fmtNum(x.Forks), "Mostly written in: " + firstOf(x.Language, "no language given"), "About: " + about}
	if x.License.Name != "NOASSERTION" { // that's one GitHub has no name for, and its other pages say which it is
		g.lines = append(g.lines, "License: "+firstOf(x.License.Name, "none given"))
	}
	if len(x.Topics) > 0 {
		topics, _ := guardWebText(strings.Join(x.Topics, ", "))
		g.lines = append(g.lines, "Topics: "+topics)
	}
	return tableFound{name: x.Name, by: "GitHub", repo: g}
}

// dayWords is a day so that both ways of writing it are there: 2026-12-03 (December 3, 2026).
func dayWords(s string) string {
	t, err := time.Parse("2006-01-02", s[:min(len(s), 10)])
	if err != nil {
		return "no date given"
	}
	return t.Format("2006-01-02 (January 2, 2006)")
}

func bigCount(n float64) string {
	switch {
	case n >= 1e9:
		return strconv.FormatFloat(n/1e9, 'f', 1, 64) + " billion"
	case n >= 1e6:
		return strconv.FormatFloat(n/1e6, 'f', 0, 64) + " million"
	}
	return fmtNum(int(n))
}

func gigabytes(n float64) string {
	return strconv.FormatFloat(n/1e9, 'f', map[bool]int{true: 1, false: 2}[n >= 1e9], 64) + " GB"
}

var (
	quantRe    = regexp.MustCompile(`(?i)(?:UD-)?(?:i?q\d\w*|bf16|f16|f32|nvfp4)(?:[-_]\w+)?$`)
	formBitsRe = regexp.MustCompile(`(?i)(?:^|[-_.])i?q(\d)|(\d)[-_]?bit|(?:int|fp|bf)(\d+)`)
	partRe     = regexp.MustCompile(`(?i)-\d{5}-of-\d{5}|\.gguf$`)
	sideRe     = regexp.MustCompile(`(?i)mmproj|imatrix|draft|(?:^|[-_/])mtp`)
	quants     = []string{"q4_k_m", "ud-q4_k_xl", "ud-q4_k_m", "q4_k_s", "q4_0", "q8_0", "q6_k", "q5_k_m", "bf16", "f16"}
)

// formBits is how many bits a parameter has in a form, by its label: 4 in Q4_K_M; 0 when that isn't said.
func formBits(label string) float64 {
	m := formBitsRe.FindStringSubmatch(label)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(firstOf(m[1:]...))
	return float64(n)
}

func inBits(label string) string {
	if n := formBits(label); n > 0 {
		return fmt.Sprintf(" (%.0f bits)", n)
	}
	return ""
}

// fileLines is how big a model's files are in each of their forms. params is how many parameters they should hold, 0 when
// that isn't known: files much too small or big for that are only a part of it, or something else.
func (m hubModel) fileLines(params float64) (out []string) {
	forms, whole := map[string]float64{}, 0.
	for _, f := range m.Files {
		switch name := f.Name[strings.LastIndexByte(f.Name, '/')+1:]; {
		case strings.HasSuffix(name, ".safetensors"):
			whole += f.Size
		case strings.HasSuffix(name, ".gguf") && !sideRe.MatchString(f.Name):
			label := partRe.ReplaceAllString(partRe.ReplaceAllString(name, ""), "")
			forms[firstOf(quantRe.FindString(label), label)] += f.Size
		}
	}
	var ks []string
	for k := range forms {
		ks = append(ks, k)
	}
	place := func(k string) int {
		if i := slices.Index(quants, strings.ToLower(k)); i >= 0 {
			return i
		}
		return len(quants)
	}
	slices.SortFunc(ks, func(a, b string) int { return 1000*(place(a)-place(b)) + strings.Compare(a, b) })
	for _, k := range ks {
		if bits := formBits(k); params > 0 && bits > 0 && (forms[k] < .7*params*bits/8 || forms[k] > 1.5*params*(bits+2)/8) {
			continue
		}
		if len(out) < 7 {
			out = append(out, fmt.Sprintf("Files of %s in the form %s%s: %s", m.ID, k, inBits(k), gigabytes(forms[k])))
		}
	}
	if m.Safetensors.Bytes > 0 { // of one that's there in two forms not both of them
		out = append(out, fmt.Sprintf("Size of %s%s, by Hugging Face's own count: %s", m.ID, firstOf(inBits(coreForm(m.ID)), " as its makers put it online"), gigabytes(m.Safetensors.Bytes)))
	} else if whole > 0 {
		out = append(out, fmt.Sprintf("All files of %s%s: %s", m.ID, firstOf(inBits(coreForm(m.ID)), ", as its makers put them online"), gigabytes(whole)))
	}
	return out
}

func coreForm(id string) string { return strings.TrimPrefix(id, id[:strings.LastIndexByte(id, '/')+1]) }

// repoPages is what a thing's place there says, as pages for its reader.
func (w *tableWeb) repoPages(ctx context.Context, x *tableRepo) (pages []*tablePage) {
	defer tableNet("record ("+x.id+")", nil)
	put := func(title, link string, lines []string) {
		if len(lines) > 0 {
			p := &tablePage{url: link, title: title, lines: lines, form: pointForm}
			p.guard()
			pages = append(pages, p)
		}
	}
	if !x.models {
		put("Record at GitHub: "+x.id, x.url, x.lines)
		if a, err := w.get(ctx, codeRaw+"/"+x.id+"/HEAD/README.md", "text/plain", 1<<20); err == nil {
			put(x.id, x.url, markdownLines(string(a.body)))
		}
		return pages
	}
	var m hubModel
	if !w.json(ctx, hfBase+"/api/models/"+x.id+"?blobs=true", &m) {
		return nil
	}
	lines := []string{"Record at Hugging Face: " + x.id + ", put online by " + x.by, "Put online: " + dayWords(x.made)}
	if x.made == "" {
		lines[1] = "Put online: before Hugging Face kept the day"
	}
	kind := firstOf(m.Kind, "none given")
	if from, _, ok := strings.Cut(kind, "-to-"); ok {
		kind += " (takes in " + strings.ReplaceAll(from, "-", " and ") + ")"
	}
	lines = append(lines, "Kind of model: "+kind)
	if s, _ := m.Card.License.(string); s != "" || m.Card.LicenseName != "" {
		if s == "other" {
			s = "one of its makers' own"
		}
		lines = append(lines, "License: "+firstOf(m.Card.LicenseName, s))
	}
	if n := max(m.Safetensors.Total, m.Gguf.Total); n > 0 {
		lines = append(lines, fmt.Sprintf("Parameters counted in its files: %s (%s)", fmtNum(int(n)), bigCount(n)))
	}
	var cfg map[string]any
	if w.json(ctx, hfBase+"/"+x.id+"/resolve/main/config.json", &cfg) {
		if n := longestText(cfg); n > 0 {
			lines = append(lines, "Longest text by its settings (context length): "+fmtNum(int(n))+" tokens")
		}
	}
	lines = append(lines, m.fileLines(0)...)
	var small []hubModel
	if w.json(ctx, hfBase+"/api/models?filter="+url.QueryEscape("base_model:quantized:"+x.id)+"&sort=downloads&direction=-1&limit=12"+hfFields, &small) {
		small = slices.DeleteFunc(small, func(s hubModel) bool { return !strings.Contains(strings.ToLower(s.ID), "gguf") })
		for _, s := range small[:min(len(small), 3)] { // the most used one whose files can be all of it
			var g hubModel
			if w.json(ctx, hfBase+"/api/models/"+s.ID+"?blobs=true", &g) {
				if more := g.fileLines(max(m.Safetensors.Total, m.Gguf.Total)); len(more) > 0 {
					lines = append(lines, more...)
					break
				}
			}
		}
	}
	put("Record at Hugging Face: "+x.id, x.url, lines)
	if a, err := w.get(ctx, hfBase+"/"+x.id+"/resolve/main/README.md", "text/plain", 1<<20); err == nil {
		put(x.id, x.url, markdownLines(string(a.body)))
	}
	return pages
}

// longestText is how long a text a model can read by its settings, wherever in them that stands.
func longestText(cfg map[string]any) (most float64) {
	for k, v := range cfg {
		switch v := v.(type) {
		case map[string]any:
			most = max(most, longestText(v))
		case float64:
			if slices.Contains([]string{"max_position_embeddings", "n_positions", "max_seq_len", "seq_length", "max_sequence_length"}, k) && v > 100 && v < 1e9 {
				most = max(most, v)
			}
		}
	}
	return most
}

var (
	cardFrontRe = regexp.MustCompile(`(?s)\A---\n.*?\n---\n`)
	cardPicsRe  = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	cardLinksRe = regexp.MustCompile(`\[([^\][]*)\]\([^)]*\)`)
	cardRuleRe  = regexp.MustCompile(`^[\s|:-]+$`)
	cardMarksRe = regexp.MustCompile("\\*\\*|__|`")
	cardPointRe = regexp.MustCompile(`^\s*(?:>\s*)*(?:[-*+]\s+|\d+\.\s+)?`)
)

// markdownLines reads a page written in Markdown as lines, its tables' rows with their columns' names. Code isn't words.
func markdownLines(text string) (out []string) {
	text = cardFrontRe.ReplaceAllString(strings.ReplaceAll(strings.ToValidUTF8(text, ""), "\r", ""), "")
	text = webCommentRe.ReplaceAllString(text, " ")
	text = cardLinksRe.ReplaceAllString(cardPicsRe.ReplaceAllString(text, ""), "$1")
	code := false
	var head []string
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(plainTags(l))
		if strings.HasPrefix(l, "```") || strings.HasPrefix(l, "~~~") {
			code = !code
			continue
		}
		if code || l == "" {
			if !code {
				head = nil
			}
			continue
		}
		if strings.HasPrefix(l, "|") && strings.Count(l, "|") > 1 {
			cells := tableCells(l)
			if n := len(cells); n > 0 && strings.TrimSpace(cells[n-1]) == "" {
				cells = cells[:n-1]
			}
			if cardRuleRe.MatchString(l) {
				continue
			}
			var row []string
			for i, c := range cells {
				if c = tidyLine(cardMarksRe.ReplaceAllString(c, "")); c == "" {
					continue
				}
				if i < len(head) && head[i] != "" {
					c = head[i] + ": " + c
				}
				row = append(row, c)
			}
			if head == nil {
				for _, c := range cells {
					head = append(head, tidyLine(cardMarksRe.ReplaceAllString(c, "")))
				}
				continue
			}
			out = append(out, cutAtWord(strings.Join(row, " | "), tableRowMost))
			continue
		}
		head = nil
		if !strings.HasPrefix(l, "#") {
			l = cardPointRe.ReplaceAllString(l, "")
		}
		if l = tidyLine(cardMarksRe.ReplaceAllString(l, "")); len(l) > 2 {
			out = append(out, shortLines(l, tableLineMost)...)
		}
	}
	return out[:min(len(out), tableLinesMost)]
}

// plainTags is a line without its tags, and its entities read.
func plainTags(l string) string {
	if !strings.ContainsAny(l, "<&") {
		return l
	}
	return plainText(ddgAnyTagRe.ReplaceAllString(l, " "))
}
