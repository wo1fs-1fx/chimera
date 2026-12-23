package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// docsOllama is a stand-in Ollama with a chat model and an embedding model whose vectors
// give words of one meaning one place (digger and excavator, scoop and bucket), so a
// search by meaning can be told from a search by words. It keeps what it was asked.
type docsOllama struct {
	srv      *httptest.Server
	mu       sync.Mutex
	embedded []string // every text it turned into numbers
	chats    [][]ChatMessage
	reply    string
	noEmbed  bool   // no embedding model in its list
	small    bool   // a small chat model too, which sorts a search's candidates
	sorted   string // what that model answers when asked to sort
	sortAsks []string
}

var docsSame = map[string]string{"digger": "excavator", "excavators": "excavator", "scoop": "bucket", "buckets": "bucket",
	"big": "size", "wide": "size", "width": "size", "capacity": "size", "bake": "cook", "baking": "cook", "recipe": "cook", "oven": "cook"}

func docsVector(text string) []float32 {
	if i := strings.Index(text, "Query: "); i >= 0 {
		text = text[i+len("Query: "):]
	}
	v := make([]float32, 64)
	for _, w := range docTokens(text) {
		if s, ok := docsSame[w]; ok {
			w = s
		}
		h := fnv.New32a()
		h.Write([]byte(w))
		v[h.Sum32()%64]++
	}
	return v
}

func newDocsOllama(t *testing.T) *docsOllama {
	o := &docsOllama{reply: "ok"}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.1"}`))
		case "/api/tags":
			list := `{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"a","details":{"parameter_size":"14.8B"}}`
			o.mu.Lock()
			if o.small {
				list += `,{"name":"qwen3:4b-instruct-2507-q4_K_M","model":"qwen3:4b-instruct-2507-q4_K_M","size":2500000000,"digest":"s","details":{"parameter_size":"4.0B"}}`
			}
			if !o.noEmbed {
				list += `,{"name":"qwen3-embedding:0.6b","model":"qwen3-embedding:0.6b","size":639000000,"digest":"e","details":{"parameter_size":"596M"}}`
			}
			o.mu.Unlock()
			w.Write([]byte(`{"models":[` + list + `]}`))
		case "/api/show":
			var req struct{ Model string }
			json.NewDecoder(r.Body).Decode(&req)
			if strings.HasPrefix(req.Model, "qwen3-embedding") {
				w.Write([]byte(`{"capabilities":["embedding"],"model_info":{"general.architecture":"qwen3","qwen3.context_length":32768}}`))
				return
			}
			w.Write([]byte(`{"capabilities":["completion","thinking"],"model_info":{"general.architecture":"qwen3","qwen3.context_length":40960}}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/embed":
			var req struct {
				Input []string `json:"input"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			o.mu.Lock()
			o.embedded = append(o.embedded, req.Input...)
			o.mu.Unlock()
			var out [][]float32
			for _, s := range req.Input {
				out = append(out, docsVector(s))
			}
			json.NewEncoder(w).Encode(map[string]any{"embeddings": out})
		case "/api/chat":
			var req struct {
				Messages []ChatMessage `json:"messages"`
				Stream   *bool         `json:"stream"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			o.mu.Lock()
			reply := o.reply
			if req.Stream == nil || *req.Stream {
				o.chats = append(o.chats, req.Messages)
			}
			o.mu.Unlock()
			if req.Stream != nil && !*req.Stream {
				answer := "{}"
				o.mu.Lock()
				if len(req.Messages) == 2 && strings.HasPrefix(req.Messages[0].Content, "You sort search results.") {
					o.sortAsks = append(o.sortAsks, req.Messages[1].Content)
					answer = o.sorted
				}
				o.mu.Unlock()
				json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"role": "assistant", "content": answer}, "done": true})
				return
			}
			fmt.Fprintf(w, "%s\n", mustJSON(map[string]any{"message": map[string]string{"role": "assistant", "content": reply}, "done": true, "eval_count": 5, "eval_duration": 1000000000}))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *docsOllama) embeds() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.embedded)
}

func docsApp(t *testing.T, o *docsOllama) *App {
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	return a
}

func waitIndexed(t *testing.T, a *App) *DocJob {
	t.Helper()
	for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if _, job := a.docs.Collections(); job != nil && !job.Ended.IsZero() {
			return job
		}
	}
	t.Fatal("the indexing never ended")
	return nil
}

const kxDoc = "# Kubota KX033-4\n\nA compact excavator for tight sites.\n\n## Bucket\n\nThe standard bucket is 450 mm wide and holds 0.09 m³. Part number 6911-6603-0 fits the quick hitch.\n\n## Engine\n\nA 24.8 hp diesel, three cylinders, Stage V.\n"

// wordFileOf is a Word file with these paragraphs.
func wordFileOf(paragraphs ...string) string {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	f, _ := zw.Create("word/document.xml")
	fmt.Fprintf(f, `<w:document><w:body><w:p><w:r><w:t xml:space="preserve">%s</w:t></w:r></w:p></w:body></w:document>`, strings.Join(paragraphs, `</w:t></w:r></w:p><w:p><w:r><w:t xml:space="preserve">`))
	zw.Close()
	return b.String()
}

// Every word of a Word file is in a passage, once: a contract's clauses are often paragraphs in its headings' styles, and
// a heading may have next to nothing under it.
func TestDocsKeepAContractsClauses(t *testing.T) {
	styled := func(style, words string) string {
		return `<w:p><w:pPr><w:pStyle w:val="` + style + `"/></w:pPr><w:r><w:t>` + words + `</w:t></w:r></w:p>`
	}
	lets := "The Landlord lets to the Tenant the yard at 12 Orchard Lane, Springfield, with its shed and gate, for storing machines and for nothing else."
	doc := styled("Heading1", "Lease") + styled("Heading2", "Premises") + styled("Heading3", lets) + styled("Heading3", "The gate is kept locked at night.") +
		styled("Heading2", "Shopping") + styled("Normal", "Milk") + styled("Heading2", "Ending it") + styled("Normal", "Either party may end it with a month's notice in writing.") + styled("Heading1", "Signatures")
	at := filepath.Join(t.TempDir(), "lease.docx")
	if err := os.WriteFile(at, wordWith(t, doc, "", `<w:style w:type="paragraph" w:styleId="Heading3"><w:name w:val="heading 3"/></w:style>`, "", nil), 0o644); err != nil {
		t.Fatal(err)
	}
	pages, err := readDocFile(context.Background(), at, t.TempDir())
	if err != nil || len(pages) != 1 {
		t.Fatal(pages, err)
	}
	var got []string
	for _, p := range docPassages(at, "lease.docx", pages[0]) {
		got = append(got, fmt.Sprintf("%d+%d %s: %s", p.Line, p.Lines, p.Heading, p.Text))
	}
	want := []string{
		"3+1 Lease › Premises: " + lets,
		"4+1 Lease › Premises › The gate is kept locked at night.: The gate is kept locked at night.",
		"5+2 Lease › Shopping: Shopping\nMilk",
		"8+1 Lease › Ending it: Either party may end it with a month's notice in writing.",
		"9+1 Signatures: Signatures",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Markdown's headings stay headings, and a stray word stays out, as before.
	if ps := docPassages("/a.md", "a.md", docPage{Text: "# Lease\n\n## Shopping\n\nMilk\n\n## " + lets + "\n"}); len(ps) != 0 {
		t.Errorf("Markdown: %+v", ps)
	}
}

// Text and tables as older Windows programs save them are read, as read_file reads them. What isn't text stays out.
func TestDocsReadOlderLetters(t *testing.T) {
	dir := t.TempDir()
	for name, f := range map[string][2]string{
		"clients.csv": {"Name;City\r\nJos\xe9 M\xfcller;K\xf6ln\r\n", "Name;City\nJosé Müller;Köln\n"},
		"notes.txt":   {"\xff\xfeH\x00\xe9\x00\n\x00", "Hé\n"},
		"old.html":    {"<h1>Caf\xe9</h1><p>Open daily</p>", "# Café\n\nOpen daily"},
		"data.txt":    {"a\x00b\x01\x02\xff", ""},
	} {
		at := filepath.Join(dir, name)
		if err := os.WriteFile(at, []byte(f[0]), 0o644); err != nil {
			t.Fatal(err)
		}
		pages, err := readDocFile(context.Background(), at, dir)
		if f[1] == "" {
			if err == nil {
				t.Errorf("%s: read as %q", name, pages[0].Text)
			}
		} else if err != nil || pages[0].Text != f[1] {
			t.Errorf("%s: %+v, %v", name, pages, err)
		}
	}
}

// A document that names a font this Mac could download never brings up macOS's window that offers it: what reads one is
// in a fence that can't ask for it. (Looked at only: one that asked would put the window on this Mac's screen.)
func TestNoDocumentOffersAFont(t *testing.T) {
	const shut = `(global-name "com.apple.FontRegistry.FontRegistryUIAgent")`
	dir := t.TempDir()
	in := filepath.Join(dir, "in.rtf")
	cmd := textutilWords(context.Background(), dir, in)
	if a := cmd.Args; a[0] != "/usr/bin/sandbox-exec" || a[2] != macConvertProfile("/usr/bin/textutil", dir) || !strings.Contains(a[2], shut) {
		t.Errorf("Docs reads one with %q", a)
	}
	for what, profile := range map[string]string{"a script": macScriptProfile("/usr/bin/python3", dir), "a Head": macPluginSandboxProfile("/usr/bin/python3", nil, []string{dir}, nil, pluginNet{})} {
		if i := strings.Index(profile, shut); i < 0 || !strings.HasPrefix(profile[strings.LastIndex(profile[:i], "\n")+1:], "(deny mach-lookup ") {
			t.Errorf("%s: %s", what, profile)
		}
	}
	if runtime.GOOS != "darwin" {
		return
	}
	if err := os.WriteFile(in, []byte(`{\rtf1\ansi{\fonttbl{\f0 Helvetica;}}\f0 Dear Sam\par}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := cmd.Output(); err != nil || string(out) != "Dear Sam\n" {
		t.Errorf("read in the fence: %q, %v", out, err)
	}
}

// Files are read by their kind and cut into passages under their headings, with their lines.
func TestDocsReadAndCutIntoPassages(t *testing.T) {
	ps := docPassages("/x/kx.md", "docs/kx.md", docPage{Text: kxDoc})
	if len(ps) != 3 || ps[0].Heading != "Kubota KX033-4" || ps[1].Heading != "Kubota KX033-4 › Bucket" || !strings.Contains(ps[1].Text, "450 mm") ||
		ps[1].Line != 7 || ps[2].Heading != "Kubota KX033-4 › Engine" || ps[0].Name != "docs/kx.md" {
		t.Fatalf("Markdown: %+v", ps)
	}
	// reStructuredText titles (the Blender manual's), an overline included.
	rst := "*************\nArray Modifier\n*************\n\nThe Array modifier makes copies of the object, each offset from the one before.\n\nOptions\n=======\n\nCount\n   How many copies, the original included, as a whole number.\n"
	ps = docPassages("/m/array.rst", "array.rst", docPage{Text: rst})
	if len(ps) != 2 || ps[0].Heading != "Array Modifier" || ps[1].Heading != "Array Modifier › Options" || !strings.HasPrefix(ps[1].Text, "Count") {
		t.Fatalf("reStructuredText: %+v", ps)
	}
	// A long paragraph is cut at its sentences, never past the most a passage holds.
	long := strings.Repeat("The boom lifts the arm and the arm swings the bucket through its arc. ", 60)
	ps = docPassages("/l.txt", "l.txt", docPage{Text: long})
	if len(ps) < 3 {
		t.Fatalf("a long paragraph: %d passages", len(ps))
	}
	for _, p := range ps {
		if len(p.Text) > docPassageMax || !strings.HasSuffix(p.Text, ".") {
			t.Fatalf("a passage of %d characters, ending %q", len(p.Text), p.Text[len(p.Text)-10:])
		}
	}
	// A PDF's pages are their own passages, with their page.
	ps = docPassages("/p.pdf", "p.pdf", docPage{Page: 4, Text: "Hydraulic flow 64 l/min at the auxiliary circuit for breakers and augers."})
	if len(ps) != 1 || ps[0].Page != 4 {
		t.Fatalf("a page: %+v", ps)
	}
	// A web page's words, without its scripts and styles, its headings as headings.
	w := webText(`<html><head><style>b{color:red}</style><script>var x = "<h1>no</h1>";</script></head><body><h1>Rates</h1><p>Daily &amp; weekly &mdash; from <b>$180</b>.</p><!-- hidden --><ul><li>One</li><li>Two</li></ul></body></html>`)
	if w != "# Rates\n\nDaily & weekly — from $180 .\nOne\nTwo" {
		t.Fatalf("a web page: %q", w)
	}
	dir := t.TempDir()
	// A Word file, and text that isn't text.
	writeFiles(t, dir, map[string]string{"rates.docx": wordFileOf("Hire rates for the KX033", "Delivery is free within 20 miles."), "blob.txt": "abc\x00def", "pic.png": "x", "notes.weird": "x"})
	if pg, err := readDocFile(context.Background(), filepath.Join(dir, "rates.docx"), dir); err != nil || !strings.Contains(pg[0].Text, "Delivery is free within 20 miles.") {
		t.Fatalf("Word: %v %v", pg, err)
	}
	if _, err := readDocFile(context.Background(), filepath.Join(dir, "blob.txt"), dir); err == nil || err.Error() != "not text" {
		t.Fatalf("a binary .txt: %v", err)
	}
	if _, err := readDocFile(context.Background(), filepath.Join(dir, "notes.weird"), dir); err == nil {
		t.Fatal("an unknown kind was read")
	}
	if !docQuietSkip("pic.png") || docQuietSkip("notes.weird") {
		t.Fatal("which files are left out without a word")
	}
	// A PDF, page by page, through macOS's PDFKit.
	if runtime.GOOS != "darwin" {
		return
	}
	if _, err := exec.LookPath("swiftc"); err != nil {
		t.Log("no swiftc here: PDFs not checked")
		return
	}
	writeFiles(t, dir, map[string]string{"spec.pdf": string(twoPagePDF("The excavator digs on page one", "Auxiliary flow is on page two"))})
	pages, err := readDocFile(context.Background(), filepath.Join(dir, "spec.pdf"), dir)
	if err != nil || len(pages) != 2 || pages[0].Page != 1 || !strings.Contains(pages[0].Text, "digs on page one") || pages[1].Page != 2 || !strings.Contains(pages[1].Text, "page two") {
		t.Fatalf("a PDF: %+v %v", pages, err)
	}
}

// twoPagePDF is a small PDF with a line of text on each of two pages.
func twoPagePDF(one, two string) []byte {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 5 0 R /Resources << /Font << /F1 7 0 R >> >> >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 6 0 R /Resources << /Font << /F1 7 0 R >> >> >>",
	}
	for _, s := range []string{one, two} {
		st := "BT /F1 18 Tf 72 700 Td (" + s + ") Tj ET"
		objs = append(objs, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(st), st))
	}
	objs = append(objs, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	var offs []int
	for i, o := range objs {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, x)
	return b.Bytes()
}

// A collection is indexed in the background, its passages numbered by the embedding model,
// and searched by words and by meaning; indexing again reads only what changed; with no
// embedding model it searches by words; removing it deletes its index, not the documents.
func TestDocsIndexAndSearch(t *testing.T) {
	o := newDocsOllama(t)
	a := docsApp(t, o)
	home, _ := os.UserHomeDir()
	for _, bad := range [][]string{{"/"}, {home}, {"relative/path"}, {"/no/such/folder"}, {}} {
		if _, err := a.docs.Add("x", bad); err == nil {
			t.Errorf("%v was taken", bad)
		}
	}
	dir := filepath.Join(t.TempDir(), "Machines")
	writeFiles(t, dir, map[string]string{"kx033.md": kxDoc, "kitchen/bread.md": "# Bread\n\nBake the loaf in a hot oven for forty minutes, then let it cool on a rack before slicing.\n",
		"service/notes.txt": "Grease the digger's pins every ten hours of work, and check the track tension weekly.\n",
		".secret.md":        "# Hidden\n\nNever read this.\n", "photo.jpg": "x", "scene.blend": "x", "odd.xyz": "x"})
	c, err := a.docs.Add("", []string{dir})
	if err != nil || c.Name != "Machines" || !docIDRe.MatchString(c.ID) {
		t.Fatalf("added %+v %v", c, err)
	}
	if job := waitIndexed(t, a); job.Phase != "done" || job.Error != "" {
		t.Fatalf("the job: %+v", job)
	}
	c, _ = a.docs.Get(c.ID)
	if c.Files != 3 || c.Passages != 5 || c.Model != "qwen3-embedding:0.6b" || c.Dims != 64 || c.Skips != 1 || c.Skipped[0].Why != "not a kind of file Docs reads" || c.Note != "" {
		t.Fatalf("indexed %+v", c)
	}
	first := o.embeds()
	for _, s := range o.embedded {
		if strings.Contains(s, "Never read this") {
			t.Fatal("a hidden file was read")
		}
	}
	// Words: a part number; meaning: other words for the same things.
	hits, how, err := a.docs.Search(context.Background(), []string{c.ID}, "6911-6603-0", 3)
	if err != nil || how != "words and meaning" || len(hits) == 0 || hits[0].Heading != "Kubota KX033-4 › Bucket" || !hits[0].Words {
		t.Fatalf("a part number: %+v %s %v", hits, how, err)
	}
	hits, _, _ = a.docs.Search(context.Background(), []string{c.ID}, "how big is a scoop", 3)
	if len(hits) == 0 || hits[0].Heading != "Kubota KX033-4 › Bucket" || !hits[0].Meaning || hits[0].Words {
		t.Fatalf("by meaning: %+v", hits)
	}
	if p, err := a.docs.Passage(c.ID, hits[0].Index); err != nil || p.Text != hits[0].Text || !a.docs.known(p.Path) || a.docs.known(filepath.Join(dir, ".secret.md")) {
		t.Fatalf("a passage: %+v %v", p, err)
	}
	// Indexing again: nothing changed, nothing numbered again; one file changed, only its passages.
	if err := a.docs.Index(c.ID); err != nil {
		t.Fatal(err)
	}
	waitIndexed(t, a)
	if o.embeds() != first+2 { // the two searches' questions
		t.Fatalf("unchanged files were numbered again: %d, then %d", first, o.embeds())
	}
	time.Sleep(10 * time.Millisecond)
	writeFiles(t, dir, map[string]string{"service/notes.txt": "Grease the digger's pins every eight hours now.\n"})
	_ = a.docs.Index(c.ID)
	waitIndexed(t, a)
	if got := o.embeds(); got != first+3 || !strings.Contains(o.embedded[got-1], "eight hours") {
		t.Fatalf("a changed file: %d numbered, the last %q", o.embeds()-first-2, o.embedded[len(o.embedded)-1])
	}
	hits, _, _ = a.docs.Search(context.Background(), []string{c.ID}, "grease pins hours", 1)
	if len(hits) != 1 || !strings.Contains(hits[0].Text, "eight hours") {
		t.Fatalf("after the change: %+v", hits)
	}
	// A Word file read by an older Chimera is read anew, though it's the same file; the others aren't.
	writeFiles(t, dir, map[string]string{"rates.docx": wordFileOf("The digger's rate is 180 a day.")})
	_ = a.docs.Index(c.ID)
	waitIndexed(t, a)
	list := filepath.Join(a.dataDir, "docs", c.ID, "files.json")
	b, err := os.ReadFile(list)
	if err != nil || strings.Count(string(b), `"read":1`) != 1 {
		t.Fatalf("how it was read isn't kept: %v %s", err, b)
	}
	n := o.embeds()
	_ = a.docs.Index(c.ID)
	waitIndexed(t, a)
	if o.embeds() != n {
		t.Errorf("read again though nothing changed")
	}
	if err := os.WriteFile(list, []byte(strings.Replace(string(b), `,"read":1`, "", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = a.docs.Index(c.ID)
	waitIndexed(t, a)
	if o.embeds() != n+1 || !strings.Contains(o.embedded[n], "180 a day") {
		t.Errorf("one an older Chimera read: %d read anew", o.embeds()-n)
	}

	// While one is being indexed, another isn't started.
	a.docs.mu.Lock()
	a.docs.job.Ended = time.Time{}
	a.docs.mu.Unlock()
	if err := a.docs.Index(c.ID); err == nil || !strings.Contains(err.Error(), "is being indexed") {
		t.Fatalf("two at once: %v", err)
	}
	// Nor is one made, or given a folder, that wouldn't be read then: asked for again, it was there twice.
	if _, err := a.docs.Add("Garden", []string{filepath.Join(dir, "kitchen")}); err == nil || !strings.Contains(err.Error(), "Machines is being indexed") {
		t.Fatalf("one made meanwhile: %v", err)
	}
	if _, err := a.docs.Edit(c.ID, nil, []string{dir, filepath.Join(dir, "kitchen")}); err == nil || !strings.Contains(err.Error(), "is being indexed") {
		t.Fatalf("a folder added meanwhile: %v", err)
	}
	if cols, _ := a.docs.Collections(); len(cols) != 1 || len(cols[0].Sources) != 1 {
		t.Fatalf("what was refused was kept all the same: %+v", cols)
	}
	digger := "Diggers"
	if _, err := a.docs.Edit(c.ID, &digger, nil); err != nil {
		t.Fatalf("a new name can be given meanwhile: %v", err)
	}
	if err := a.docs.Index(c.ID); err == nil || !strings.HasPrefix(err.Error(), "Diggers is being indexed") {
		t.Fatalf("it goes by its new name: %v", err)
	}
	a.docs.mu.Lock()
	a.docs.job.Ended = time.Now()
	a.docs.mu.Unlock()
	// No embedding model: words only, said so.
	o.mu.Lock()
	o.noEmbed = true
	o.mu.Unlock()
	a.ollama.mu.Lock()
	a.ollama.lastTags = time.Time{} // it reads Ollama's list every 8 s
	a.ollama.mu.Unlock()
	a.ollama.check()
	w, err := a.docs.Add("Words", []string{filepath.Join(dir, "kx033.md")})
	if err != nil {
		t.Fatal(err)
	}
	waitIndexed(t, a)
	w, _ = a.docs.Get(w.ID)
	hits, how, _ = a.docs.Search(context.Background(), []string{w.ID}, "bucket width", 2)
	if w.Model != "" || w.Dims != 0 || !strings.HasPrefix(w.Note, "Searched by words only") || how != "words" || len(hits) == 0 || hits[0].Heading != "Kubota KX033-4 › Bucket" {
		t.Fatalf("words only: %+v %s %+v", w, how, hits)
	}
	// Removed: its index is gone, the documents stay.
	if err := a.docs.Remove(c.ID); err != nil {
		t.Fatal(err)
	}
	if fileExists(filepath.Join(a.docs.dir, c.ID)) || !fileExists(filepath.Join(dir, "kx033.md")) {
		t.Fatal("removing went wrong")
	}
	if _, _, err := a.docs.Search(context.Background(), []string{c.ID}, "bucket", 2); err == nil {
		t.Fatal("a removed collection was searched")
	}
}

// A chat with Docs on sends the passages found for each message, numbered, kept with it;
// Write again sends the same without searching; a reply's citations are kept, and one of a
// passage it wasn't given is pointed out.
// The passages replies cite, given 4: from their words only, never their code (a script's a[1];
// Dec 8, a game's dither matrix), in a fence (one left open runs to the end), inline code or a
// page written out without a fence, finished or not. The page reads them the same
// (TestThePageReadsCitationsFromWords).
var docCiteCases = []struct{ text, cited, unknown string }{
	{"See [2] and [1, 3].", "[2 1 3]", "[]"},
	{"Steps [2-4].", "[2 3 4]", "[]"},
	{"A [link](x) and [1](http://a).", "[]", "[]"},
	{"Per [12].", "[]", "[12]"},
	{"It starts at a[0], ends at a[12], and [0] is the first. It's 330 m tall[1], as the guide says[ 2].", "[1]", "[]"}, // an index in its own words
	{"Fixed, per [1].\n\n```js\nconst BAYER = [\n  [0, 8, 2, 10, 1, 9, 3, 11],\n];\nlet v = row[2] + col[3];\n```\nAnd [2].", "[1 2]", "[]"},
	{"Per [3]:\n\n~~~\nx = a[1]; y = b[9];\n~~~\n", "[3]", "[]"},
	{"Per [2]:\n\n````md\n```\nnot its end [4]\n```\n````\n", "[2]", "[]"},
	{"Cut off, per [4]:\n```js\nconst a = b[1];\nlet c = d[0];", "[4]", "[]"},
	{"Set `uBayer[16]` and `arr[1]` as [2] says.", "[2]", "[]"},
	{"As [1] says:\n<!DOCTYPE html>\n<html><script>p[2] = q[0];</script></html>\nThen [3].", "[1 3]", "[]"},
	{"As [1] says:\n<!doctype html>\n<html><script>p[2] = q[0];", "[1]", "[]"},
}

func TestDocsInAChat(t *testing.T) {
	o := newDocsOllama(t)
	a := docsApp(t, o)
	dir := filepath.Join(t.TempDir(), "Machines")
	writeFiles(t, dir, map[string]string{"kx033.md": kxDoc, "bread.md": "# Bread\n\nBake the loaf in a hot oven for forty minutes, then let it cool.\n"})
	c, _ := a.docs.Add("Machines", []string{dir})
	waitIndexed(t, a)
	ask := func(req chatReq) (*Session, SessionMessage) {
		t.Helper()
		req.Model, req.Here = "qwen3:14b", true
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		return s, s.Messages[len(s.Messages)-1]
	}
	lastSent := func() string {
		o.mu.Lock()
		defer o.mu.Unlock()
		m := o.chats[len(o.chats)-1]
		return m[len(m)-1].Content
	}
	o.reply = "The bucket is 450 mm wide [1]. It fits part 6911-6603-0 [1, 9]."
	s, r := ask(chatReq{Message: "How wide is the KX033's bucket?", Docs: []string{c.ID, "nope000000"}})
	u := s.Messages[0]
	sent := lastSent()
	if len(s.Docs) != 1 || s.Docs[0] != c.ID || len(u.DocHits) == 0 || u.DocHits[0].N != 1 || u.DocHits[0].Heading != "Kubota KX033-4 › Bucket" ||
		!strings.HasPrefix(u.DocsLine, `[Chimera: passages from the person's own documents ("Machines")`) || !strings.Contains(sent, "\n\n[1] Machines/kx033.md · Kubota KX033-4 › Bucket\n```\nThe standard bucket is 450 mm wide") ||
		!strings.HasPrefix(sent, "How wide is the KX033's bucket?\n\n"+u.TimeLine+"\n\n[Chimera: passages") || u.TimeLine == "" {
		t.Fatalf("the message went with %d passages: %s", len(u.DocHits), sent)
	}
	if fmt.Sprint(r.Cites) != "[1]" || !strings.Contains(r.Note, "It cited [9], which isn't one of the") {
		t.Fatalf("the reply's citations %v, note %q", r.Cites, r.Note)
	}
	// Write again: the same passages, no new search.
	n := o.embeds()
	o.reply = "450 mm [1]."
	gen, err := a.gens.Start(chatReq{SessionID: s.ID, Regenerate: true, Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	if o.embeds() != n || lastSent() != sent {
		t.Fatalf("Write again searched again (%d → %d) or sent something else", n, o.embeds())
	}
	s, _ = a.sessions.Get(s.ID)
	if r := s.Messages[1]; fmt.Sprint(r.Cites) != "[1]" || r.Note != "" {
		t.Fatalf("written again: %v %q", r.Cites, r.Note)
	}
	// Citations are read from its words, never its code (Dec 8: a game's dither matrix got "It
	// cited [0], [8], [10] …, which aren't among the 6 passages", and its numbers kept as cited).
	o.reply = "The bucket is 450 mm wide, per [1]; `widths[2]` holds it.\n\n```js\nconst BAYER = [\n  [0, 8, 2, 10, 1, 9, 3, 11],\n  [12, 4, 14, 6, 13, 5, 15, 7],\n];\nlet w = widths[2] + pins[0];\n```\n"
	gen, err = a.gens.Start(chatReq{SessionID: s.ID, Regenerate: true, Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ = a.sessions.Get(s.ID)
	if r := s.Messages[1]; fmt.Sprint(r.Cites) != "[1]" || r.Note != "" {
		t.Errorf("a reply with code: cited %v, note %q", r.Cites, r.Note)
	}
	// A follow-up: the earlier passages go along as they went, and it's searched for anew,
	// with the message before it (a short one).
	o.reply = "It's a 24.8 hp diesel [1]."
	s, _ = ask(chatReq{SessionID: s.ID, Message: "And its engine?"})
	o.mu.Lock()
	msgs := o.chats[len(o.chats)-1]
	q := o.embedded[len(o.embedded)-1]
	o.mu.Unlock()
	if len(msgs) < 3 || !strings.Contains(msgs[len(msgs)-3].Content, "[1] Machines/kx033.md · Kubota KX033-4 › Bucket") ||
		!strings.Contains(q, "How wide is the KX033's bucket?\nAnd its engine?") || s.Messages[2].DocHits[0].Heading != "Kubota KX033-4 › Engine" {
		t.Fatalf("the follow-up: asked %q, found %+v", q, s.Messages[2].DocHits)
	}
	// Switched off: nothing sent.
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	if code, b := notesCall(t, srv, "PATCH", "/api/sessions/"+s.ID, map[string]any{"docs": []string{}}); code != 200 {
		t.Fatalf("off: %d %s", code, b)
	}
	s, u = ask(chatReq{SessionID: s.ID, Message: "Thanks, how wide was it again?"})
	if len(s.Docs) != 0 || s.Messages[len(s.Messages)-2].DocsLine != "" || strings.Contains(lastSent(), "[Chimera: passages") {
		t.Fatal("a chat with Docs off was sent passages")
	}
	// Ticked since: the message written again goes with what's found for it.
	a.sessions.Edit(s.ID, func(x *Session) { x.Docs = []string{c.ID} })
	if gen, err = a.gens.Start(chatReq{SessionID: s.ID, Regenerate: true, Model: "qwen3:14b", Here: true}); err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	if s, _ = a.sessions.Get(s.ID); len(s.Messages[len(s.Messages)-2].DocHits) == 0 || !strings.Contains(lastSent(), "[Chimera: passages") {
		t.Fatal("Docs switched on, then written again: sent without passages")
	}
	// Citations read from replies.
	for _, cse := range docCiteCases {
		c, u := docCites(cse.text, 4)
		if fmt.Sprint(c) != cse.cited || fmt.Sprint(u) != cse.unknown {
			t.Errorf("%q: cited %v, unknown %v", cse.text, c, u)
		}
	}
	if docsCiteNote([]int{9, 12}, 6) != "It cited [9] and [12], which aren't among the 6 passages it was given." {
		t.Fatal(docsCiteNote([]int{9, 12}, 6))
	}
	// The budget follows the window.
	if docsBudget(8192) != 2048*3 || docsBudget(0) != 2400*3 || docsBudget(131072) != docsTokensMax*3 {
		t.Fatal("the budget")
	}
	big := []DocHit{{Text: strings.Repeat("a", 5000)}, {Text: "b"}}
	if got := fitHits(big, 1000); len(got) != 1 || len([]rune(got[0].Text)) != 1001 || got[0].N != 1 {
		t.Fatalf("fitted: %d", len(got))
	}
}

// The page reads a reply's citations from its words only, as docCites does, for "From your
// docs:" and the [1] chips (testdata/web_cites_test.js, with Node): its own cases, and the server's
// readings of docCiteCases, which it must read the same.
func TestThePageReadsCitationsFromWords(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	type reading struct {
		Text  string `json:"text"`
		N     int    `json:"n"`
		Cited []int  `json:"cited"`
	}
	var server []reading
	for _, c := range docCiteCases {
		cited, _ := docCites(c.text, 4)
		server = append(server, reading{c.text, 4, cited})
	}
	b, _ := json.Marshal(server)
	file := filepath.Join(t.TempDir(), "cites.json")
	if err := os.WriteFile(file, b, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, "testdata/web_cites_test.js", file).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// The routes: a collection made, listed, searched, a passage read, a file opened only when
// it's in one, renamed, removed.
func TestDocsRoutes(t *testing.T) {
	o := newDocsOllama(t)
	a := docsApp(t, o)
	dir := filepath.Join(t.TempDir(), "Manuals")
	writeFiles(t, dir, map[string]string{"kx033.md": kxDoc})
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	code, b := notesCall(t, srv, "POST", "/api/docs", map[string]any{"name": "Manuals", "sources": []string{dir}})
	var c DocCollection
	if code != 200 || json.Unmarshal(b, &c) != nil || c.ID == "" {
		t.Fatalf("made: %d %s", code, b)
	}
	waitIndexed(t, a)
	if code, b := notesCall(t, srv, "GET", "/api/docs", nil); code != 200 || !strings.Contains(string(b), `"passages":3`) || !strings.Contains(string(b), `"embed_model":"qwen3-embedding:0.6b"`) {
		t.Fatalf("listed: %d %s", code, b)
	}
	code, b = notesCall(t, srv, "POST", "/api/docs/search", map[string]any{"ids": []string{c.ID}, "query": "diesel engine power", "k": 2})
	var res struct {
		Hits []DocHit `json:"hits"`
		How  string   `json:"how"`
	}
	if code != 200 || json.Unmarshal(b, &res) != nil || len(res.Hits) == 0 || res.Hits[0].Heading != "Kubota KX033-4 › Engine" {
		t.Fatalf("searched: %d %s", code, b)
	}
	if code, b := notesCall(t, srv, "GET", fmt.Sprintf("/api/docs/%s/passages/%d", c.ID, res.Hits[0].Index), nil); code != 200 || !strings.Contains(string(b), "24.8 hp") {
		t.Fatalf("a passage: %d %s", code, b)
	}
	if code, _ := notesCall(t, srv, "POST", "/api/docs/open", map[string]any{"path": "/etc/hosts", "reveal": true}); code != 404 {
		t.Fatalf("a file in no collection was opened: %d", code)
	}
	if code, b := notesCall(t, srv, "PATCH", "/api/docs/"+c.ID, map[string]any{"name": "Kubota manuals"}); code != 200 || !strings.Contains(string(b), `"name":"Kubota manuals"`) {
		t.Fatalf("renamed: %d %s", code, b)
	}
	if code, _ := notesCall(t, srv, "POST", "/api/docs", map[string]any{"sources": []string{"/"}}); code != 400 {
		t.Fatal("the whole disk was taken")
	}
	if code, _ := notesCall(t, srv, "DELETE", "/api/docs/"+c.ID, nil); code != 200 {
		t.Fatal("removing")
	}
	if code, _ := notesCall(t, srv, "DELETE", "/api/docs/../../x", nil); code == 200 {
		t.Fatal("a path was taken for a collection")
	}
}

// A small chat model here sorts a search's best candidates: the ones it picks go first; an
// answer that isn't of use leaves the merged order.
func TestDocsSortedByASmallModel(t *testing.T) {
	o := newDocsOllama(t)
	o.small = true
	a := docsApp(t, o)
	dir := filepath.Join(t.TempDir(), "Machines")
	writeFiles(t, dir, map[string]string{"kx033.md": kxDoc})
	c, _ := a.docs.Add("Machines", []string{dir})
	waitIndexed(t, a)
	a.docs.rerankOn = false
	merged, how, _ := a.docs.Search(context.Background(), []string{c.ID}, "the bucket and the engine", 3)
	if len(merged) < 2 || how != "words and meaning" {
		t.Fatalf("merged: %+v %s", merged, how)
	}
	a.docs.rerankOn = true
	o.mu.Lock()
	o.sorted = `{"best": [2, 9]}`
	o.mu.Unlock()
	hits, how, _ := a.docs.SearchQueries(context.Background(), []string{c.ID}, []docQuery{{"And its engine?", 1}, {"How wide is the bucket?\nAnd its engine?", 0.5}}, 3)
	o.mu.Lock()
	asked := o.sortAsks
	o.mu.Unlock()
	if how != "words and meaning, sorted by qwen3:4b-instruct-2507-q4_K_M" || len(asked) != 1 || !strings.HasPrefix(asked[0], "Question: And its engine?\n(It follows an earlier question: How wide is the bucket?)\n\nPassages:\n\n[1] ") ||
		!hits[0].Picked || (len(hits) > 1 && hits[1].Picked) {
		t.Fatalf("sorted: %s, asked %q, %+v", how, asked, hits)
	}
	o.mu.Lock()
	o.sorted = `not json`
	o.mu.Unlock()
	again, how, _ := a.docs.Search(context.Background(), []string{c.ID}, "the bucket and the engine", 3)
	if how != "words and meaning" || again[0].Index != merged[0].Index || again[0].Picked {
		t.Fatalf("an answer of no use: %s %+v", how, again)
	}
}

// The Blender manual's markup: directives, labels and pictures' options out; roles, literals
// and emphasis as their words; a tip's words kept.
func TestReStructuredTextAsWords(t *testing.T) {
	in := ".. index:: Modeling Modifiers; Lattice Modifier\n.. _bpy.types.LatticeModifier:\n\nThe *Lattice* modifier deforms by a :doc:`Lattice </animation/lattice>` object, see :ref:`bpy.ops.object.parent_set`.\n\n.. tip::\n\n   Press :kbd:`Ctrl-P` and pick ``Lattice Deform``, under :menuselection:`Object --> Parent`.\n\n.. figure:: /images/lattice.png\n   :align: right\n   :width: 300px\n\n   The **Lattice** panel.\n\n:Mode: Object Mode\n"
	got := rstText(in)
	want := "\nThe Lattice modifier deforms by a Lattice object, see parent set.\n\n\n   Press Ctrl-P and pick Lattice Deform, under Object › Parent.\n\n\n   The Lattice panel.\n\n:Mode: Object Mode\n"
	if got != want {
		t.Fatalf("got %q", got)
	}
}
