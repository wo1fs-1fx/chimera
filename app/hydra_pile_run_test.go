package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// pileOllama stands in for the Ollama of a computer that does its share of a pile of pileMails.
type pileOllama struct {
	app    *App // the computer it's on
	mu     sync.Mutex
	srv    *httptest.Server
	asked  []pileAsked
	says   func(a pileAsked) string        // what it answers; "" for what a good model would
	begins func(a pileAsked) string        // what it writes before it waits
	waits  func(a pileAsked) chan struct{} // before it answers (nil: at once)
	off    int                             // answers that were called off while it waited
}

// pileAsked is what one was asked.
type pileAsked struct {
	kind   string // question, list, part, back, more, plan, work or combine
	model  string
	think  string
	window int
	room   int
	msgs   []ChatMessage
	things []int // a part's things by their numbers, or those that are wanted again
}

func (a pileAsked) String() string { return strings.TrimSpace(fmt.Sprintf("%s %v", a.kind, a.things)) }

var (
	partNamesRe = regexp.MustCompile(`Your part is \d+ of the \d+ [\p{L} ]+: ([\d, a-z]+?)\. Do`)
	backNamesRe = regexp.MustCompile(`again: ([\d, a-z]+?), whole`)
)

// thingsNamed reads "17 to 24" and "3, 5 and 9".
func thingsNamed(s string) (out []int) {
	if from, to, ok := strings.Cut(s, " to "); ok {
		a, _ := strconv.Atoi(from)
		b, _ := strconv.Atoi(to)
		for ; a <= b; a++ {
			out = append(out, a)
		}
		return out
	}
	for _, w := range regexp.MustCompile(`\d+`).FindAllString(s, -1) {
		n, _ := strconv.Atoi(w)
		out = append(out, n)
	}
	return out
}

func mailsOf(ns []int, more ...string) string {
	var all []string
	for _, n := range ns {
		all = append(all, mail(n, more...))
	}
	return "```json\n[" + strings.Join(all, ",\n") + "]\n```"
}

func newPileOllama(t *testing.T, models ...string) *pileOllama {
	o := &pileOllama{}
	if len(models) == 0 {
		models = []string{hereModel("mid:14b", "14B", 9)}
	}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.21"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[` + strings.Join(models, ",") + `]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion","thinking"],"model_info":{"qwen3.context_length":131072}}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/chat":
			o.answer(w, r)
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *pileOllama) answer(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req struct {
		Model    string        `json:"model"`
		Messages []ChatMessage `json:"messages"`
		Think    any           `json:"think"`
		Options  struct {
			NumCtx     int `json:"num_ctx"`
			NumPredict int `json:"num_predict"`
		} `json:"options"`
	}
	json.Unmarshal(body, &req)
	a := pileAsked{kind: "work", model: req.Model, think: strings.TrimPrefix(fmt.Sprint(req.Think), "<nil>"), window: req.Options.NumCtx, room: req.Options.NumPredict, msgs: req.Messages}
	reply, last := "A piece.", req.Messages[len(req.Messages)-1].Content
	switch system := req.Messages[0].Content; {
	case system == pilePrompt:
		a.kind, reply = "question", pileYes
	case strings.HasPrefix(system, "You write the list that several writers"):
		a.kind = "list"
	case strings.HasPrefix(system, pilePartPrompt) && len(req.Messages) == 2:
		a.kind = "part"
		if m := partNamesRe.FindStringSubmatch(last); m != nil {
			a.things = thingsNamed(m[1])
		}
		reply = mailsOf(a.things)
	case strings.HasPrefix(system, pilePartPrompt):
		a.kind = "back"
		if m := backNamesRe.FindStringSubmatch(last); m != nil {
			a.things = thingsNamed(m[1])
		}
		reply = mailsOf(a.things)
	case strings.HasPrefix(system, "Somebody had the same job done"): // the last look (hydra_pile_looks.go)
		a.kind, reply = "look", "1: YES\n2: YES"
	case strings.HasPrefix(system, "Several computers have answered"):
		a.kind, reply = "more", "All in all: fine."
	case strings.HasPrefix(system, hydraPlannerPrompt):
		a.kind, reply = "plan", `{"title":"Mails","kind":"writing","summary":"Answers.","steps":[{"id":"s1","title":"One","kind":"writing","instructions":"Answer mail one."},{"id":"s2","title":"Two","kind":"writing","instructions":"Answer mail two."}]}`
	case strings.HasPrefix(system, "You are Hydra's final editor"):
		a.kind, reply = "combine", "All of it."
	}
	o.mu.Lock()
	o.asked = append(o.asked, a)
	says, waits, begins := o.says, o.waits, o.begins
	o.mu.Unlock()
	if says != nil {
		if s := says(a); s != "" {
			reply = s
		}
	}
	say := func(s string, done bool) {
		m := map[string]any{"model": "mid:14b", "message": map[string]string{"role": "assistant", "content": s}}
		if done {
			m["done"], m["done_reason"], m["eval_count"], m["eval_duration"], m["prompt_eval_count"] = true, "stop", 9, 1e8, 50
			if cut, ok := strings.CutSuffix(s, "<cut>"); ok {
				m["message"], m["done_reason"], m["eval_count"] = map[string]string{"role": "assistant", "content": cut}, "length", a.room
			}
		}
		b, _ := json.Marshal(m)
		w.Write(append(b, '\n'))
		w.(http.Flusher).Flush()
	}
	if begins != nil {
		if s := begins(a); s != "" {
			say(s, false)
			reply = strings.TrimPrefix(reply, s)
		}
	}
	if waits != nil {
		if c := waits(a); c != nil {
			select {
			case <-c:
			case <-r.Context().Done():
				o.mu.Lock()
				o.off++
				o.mu.Unlock()
				return
			case <-time.After(20 * time.Second):
			}
		}
	}
	if reply == "<nothing>" {
		reply = ""
	}
	if reply == "<broken>" {
		w.Write([]byte(`{"error":"the model runner stopped"}` + "\n"))
		return
	}
	say(reply, true)
}

// was is what it was asked, in short; kinds picks some of it.
func (o *pileOllama) was(kinds ...string) (out []pileAsked) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, a := range o.asked {
		if len(kinds) == 0 || slices.Contains(kinds, a.kind) {
			out = append(out, a)
		}
	}
	return out
}

// after is a wait of so long.
func after(d time.Duration) chan struct{} {
	c := make(chan struct{})
	time.AfterFunc(d, func() { close(c) })
	return c
}

// pileNet is a network whose computers are called so, all with the same model, which they lend. The first one asks.
func pileNet(t *testing.T, names ...string) (h *Hub, asker *App, by map[string]*pileOllama) {
	t.Helper()
	quiet := filepath.Join(t.TempDir(), "sys.json")
	if err := os.WriteFile(quiet, []byte(`{"os":"macOS","arch":"arm64","chip":"Apple M3 Ultra","ram_gb":96,"cores":28,"load":{"gpu":3,"cpu":3,"mem":30}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHIMERA_SYSINFO", quiet)
	quickPile(t)
	h = helperTestHub(t)
	routes := h.routes()
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if pileRefuses != nil && strings.HasSuffix(r.URL.Path, "/steps") {
			b, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(b))
			if pileRefuses(string(b)) {
				w.WriteHeader(409)
				w.Write([]byte(`{"error":"No device is lending a model right now."}`))
				return
			}
		}
		routes.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { hub.CloseClientConnections(); hub.Close() })
	by = map[string]*pileOllama{}
	for _, name := range names {
		by[name] = newPileOllama(t, pileModels[name]...)
		a := hereJoin(t, h, hub.URL, strings.ToLower(name), name, &hereOllama{srv: by[name].srv}, 0)
		if by[name].app = a; asker == nil {
			asker = a
		}
	}
	others := 0
	for _, name := range names[1:] {
		others += max(1, len(pileModels[name]))
	}
	hereUntil(t, "all of them lend, and the one that asks knows", func() bool {
		signal1(asker.node.beatNow)
		h.mu.Lock()
		waiting := len(h.waiters) // each asks for work, which it does a second after it has joined at the latest
		h.mu.Unlock()
		return waiting == len(names) && len(asker.node.othersModels()) == others && asker.places(false) == len(names)
	})
	return h, asker, by
}

// pileModels is what a computer of pileNet has, where it isn't mid:14b.
var pileModels map[string][]string

// pileRefuses has the hub take no step whose request it says so of.
var pileRefuses func(body string) bool

// quickPile has a pile look and wait as a test can wait for.
func quickPile(t *testing.T) {
	look, second, worth, again, back, waits, stale := pileLook, pileSecond, pileWorth, pileAgainIn, pileBackIn, pileWaits, pileStale
	pileLook, pileSecond, pileWorth, pileAgainIn, pileBackIn = 20*time.Millisecond, 100*time.Millisecond, 100*time.Millisecond, 10*time.Millisecond, 500*time.Millisecond
	t.Cleanup(func() {
		pileLook, pileSecond, pileWorth, pileAgainIn, pileBackIn, pileWaits, pileStale = look, second, worth, again, back, waits, stale
	})
}

// pileTask starts a long task on a.
func pileTask(t *testing.T, a *App, goal string) *taskRun {
	t.Helper()
	s := a.sessions.New()
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	run, err := a.tasks.Start(taskReq{SessionID: s.ID, Goal: goal})
	if err != nil {
		t.Fatal(err)
	}
	return run
}

// pileEnds waits for the end of a's task, with its chat saved: a test that ends before that takes the folder away from
// under it.
func pileEnds(t *testing.T, a *App, run *taskRun) TaskRecord {
	t.Helper()
	rec := hereEnds(t, run)
	replyOf(t, a, run)
	return rec
}

// replyOf is the reply as it stands in its chat.
func replyOf(t *testing.T, a *App, run *taskRun) (m SessionMessage) {
	t.Helper()
	hereUntil(t, "the reply is in its chat", func() bool {
		s, err := a.sessions.Get(run.sessionID)
		if err != nil || len(s.Messages) == 0 {
			return false
		}
		m = s.Messages[len(s.Messages)-1]
		return m.Status != "pending"
	})
	return m
}

// theMails is the numbers of the mails a result answers, as they stand in it.
func theMails(t *testing.T, text string) (ns []int) {
	t.Helper()
	var list []struct {
		Mail  int
		Order string
	}
	body := strings.TrimSuffix(strings.TrimPrefix(text[max(0, strings.Index(text, "```json")):], "```json\n"), "\n```")
	if i := strings.Index(body, "\n```"); i >= 0 {
		body = body[:i]
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatalf("%v:\n%s", err, text)
	}
	for _, m := range list {
		if m.Order != fmt.Sprintf("A-%03d", m.Mail) {
			t.Errorf("mail %d has %q", m.Mail, m.Order)
		}
		ns = append(ns, m.Mail)
	}
	return ns
}

func upTo(n int) (out []int) {
	for i := 1; i <= n; i++ {
		out = append(out, i)
	}
	return out
}

// A pile's parts go to whoever is free, all three computers have some, and a program puts the answers in a row: nobody
// plans, and nobody writes all of it out again.
func TestAPileIsDealtOutToAllComputers(t *testing.T) {
	_, a, by := pileNet(t, "Studio", "Laptop", "Attic")
	for _, o := range by {
		o.waits = func(q pileAsked) chan struct{} { return after(150 * time.Millisecond) } // so that all of them have their share
	}
	run := pileTask(t, a, pileMails(24))
	rec := pileEnds(t, a, run)
	if rec.Phase != "done" || rec.Pile == nil || rec.Pile.Count != 24 || rec.Pile.Many != "mails" || rec.Title != "Customer mails" || len(rec.Steps) != 8 || len(rec.Pile.Back) != 0 ||
		rec.Summary != "The same job for every mail, so it's cut into 8 parts. Whoever is free takes the next one." {
		t.Fatalf("%s %q, %d steps, %+v", rec.Phase, rec.Error, len(rec.Steps), rec.Pile)
	}
	m := replyOf(t, a, run)
	if ns := theMails(t, m.Content); !slices.Equal(ns, upTo(24)) || m.Status != "" || m.Note != "" || m.Model != "mid:14b" {
		t.Errorf("the reply has the mails %v, its status is %q, its note %q, its model %q", ns, m.Status, m.Note, m.Model)
	}
	did, all := map[string]int{}, []pileAsked{}
	for k, s := range rec.Steps {
		did[s.Device]++
		if s.Status != "done" || s.Things != 3 || s.Title != fmt.Sprintf("Mails %d to %d", 3*k+1, 3*k+3) || len(theMails(t, s.Output)) != 3 || s.Tokens == 0 {
			t.Errorf("part %d: %+v", k+1, s)
		}
	}
	for name, o := range by {
		if did[name] == 0 || did[name] != len(o.was("part")) {
			t.Errorf("%s was asked for %d parts, and the card has %v", name, len(o.was("part")), did)
		}
		all = append(all, o.was()...)
	}
	for _, q := range all {
		if q.kind != "question" && q.kind != "part" {
			t.Errorf("somebody was asked for a %s", q.kind)
		}
		if q.kind == "part" && q.think != "low" || q.kind == "question" && q.think != "false" || q.window != 32768 {
			t.Errorf("a %s with thinking %q in a window of %d", q.kind, q.think, q.window)
		}
	}
	if rec.Tokens != 9*9 {
		t.Errorf("%d tokens, for a question and 8 parts of 9 each", rec.Tokens)
	}
}

// What a program finds wrong goes back to its model: the same computer, the same conversation, and only the answers
// that are wrong. The card says so, and what came right isn't written again.
func TestWhatsWrongGoesBackToItsModel(t *testing.T) {
	_, a, by := pileNet(t, "Studio", "Laptop")
	for _, o := range by {
		o.waits = func(q pileAsked) chan struct{} { return after(30 * time.Millisecond) }
		o.says = func(q pileAsked) string {
			if q.kind == "part" && slices.Contains(q.things, 5) { // it leaves one out, and one goes wrong
				rest := slices.DeleteFunc(slices.Clone(q.things), func(n int) bool { return n == 5 })
				return mailsOf(rest, `"mail": 6, "order": "A-006", "case": "return"`, `"mail": 6, "order": "A-006", "case": "refund"`)
			}
			return ""
		}
	}
	run := pileTask(t, a, pileMails(12))
	rec := pileEnds(t, a, run)
	if ns := theMails(t, replyOf(t, a, run).Content); !slices.Equal(ns, upTo(12)) {
		t.Fatalf("the reply has the mails %v", ns)
	}
	var back []pileAsked
	who := ""
	for name, o := range by {
		if b := o.was("back"); len(b) > 0 {
			back, who = append(back, b...), name
		}
	}
	if len(back) != 1 || !slices.Equal(back[0].things, []int{5, 6}) || len(back[0].msgs) != 4 || back[0].think != "false" {
		t.Fatalf("went back: %v", back)
	}
	part := back[0].msgs[1].Content
	if back[0].msgs[2].Role != "assistant" || !strings.Contains(back[0].msgs[2].Content, `"case": "refund"`) || !strings.Contains(part, "Your part is") {
		t.Errorf("it isn't the same conversation: %+v", back[0].msgs[2])
	}
	step := rec.Steps[slices.IndexFunc(rec.Steps, func(s hydraStep) bool { return s.Back > 0 })]
	if step.Device != who || step.Back != 1 {
		t.Errorf("the part was %s's, and it went back to %s", step.Device, who)
	}
	if b := rec.Pile.Back; len(b) != 1 || !b[0].Mended || b[0].Open || b[0].Device != who || b[0].Step != step.ID || !strings.HasPrefix(b[0].What, `Mail 5 is missing. Mail 6: "case" is "refund"`) {
		t.Errorf("the card says %+v", b)
	}
}

// The rules may stand in an earlier message of the chat ("now answer these by them"). Whoever does a part sees it to its
// end, as the one who found it a pile did, and what it says is tested on the answers like what the request says.
func TestTheRulesMayStandEarlierInTheChat(t *testing.T) {
	_, a, by := pileNet(t, "Studio", "Laptop")
	signed := []string{`: yes."`, `: yes. Tern & Fell"`}
	for _, o := range by {
		o.waits = func(q pileAsked) chan struct{} { return after(30 * time.Millisecond) }
		o.says = func(q pileAsked) string {
			switch q.kind {
			case "part", "back":
				return strings.Replace(mailsOf(q.things, signed...), "About A-006: yes. Tern & Fell", map[string]string{"part": "About A-006: yes.", "back": "About A-006: yes. Tern & Fell"}[q.kind], 1)
			}
			return ""
		}
	}
	s := a.sessions.New()
	rules := "Our rules. " + lots(1, 150, "We are kind to customer @ who writes to us. ") + "Every reply ends with “Tern & Fell”."
	s.Messages = []SessionMessage{{Role: "user", Content: "Long ago."}, {Role: "assistant", Content: "Yes?"}, {Role: "user", Content: rules},
		{Role: "assistant", Content: "I'll keep to them. " + strings.Repeat("Promised. ", 900) + "The end."}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	run, err := a.tasks.Start(taskReq{SessionID: s.ID, Goal: pileMails(12)})
	if err != nil {
		t.Fatal(err)
	}
	rec := pileEnds(t, a, run)
	if ns := theMails(t, replyOf(t, a, run).Content); !slices.Equal(ns, upTo(12)) {
		t.Fatalf("%s: the reply has the mails %v", rec.Phase, ns)
	}
	parts := 0
	for _, o := range by {
		for _, q := range o.was("question", "part") {
			said := q.msgs[1].Content
			if i := strings.Index(said, "[user]\nLong ago.\n\n[assistant]\nYes?\n\n[user]\n"+rules+"\n\n[assistant]\nI'll keep to them."); i < 0 || strings.Index(said, "\nThe task:\nAnswer these") < i {
				t.Errorf("a %s doesn't have what was said before:\n%s", q.kind, middleOut(said, 600, 600))
			}
			if n := strings.Count(said, "Promised. "); n < 200 || n > 260 || !strings.Contains(said, "The end.") {
				t.Errorf("a %s has %d of 900 promises", q.kind, n)
			}
			if q.kind == "part" {
				parts++
			}
		}
	}
	if b := rec.Pile.Back; parts < 2 || len(b) != 1 || !b[0].Mended || !strings.Contains(b[0].What, "Mail 6: \"reply\"") || !strings.Contains(b[0].What, "Tern & Fell") {
		t.Errorf("%d parts, and went back: %+v", parts, b)
	}
}

// A rule that the models stand by breaking isn't one: after a few answers that came back as they were nobody is sent
// anything back for it, and the answers are taken as they are.
func TestNobodyIsSentBackForWhatStandsAsItWas(t *testing.T) {
	_, a, by := pileNet(t, "Studio", "Laptop")
	for _, o := range by {
		o.waits = func(q pileAsked) chan struct{} { return after(30 * time.Millisecond) }
		o.says = func(q pileAsked) string {
			if q.kind == "part" || q.kind == "back" {
				return mailsOf(q.things, `"case": "return"`, `"case": "goodwill"`)
			}
			return ""
		}
	}
	run := pileTask(t, a, pileMails(40))
	rec := pileEnds(t, a, run)
	if ns := theMails(t, replyOf(t, a, run).Content); !slices.Equal(ns, upTo(40)) {
		t.Fatalf("the reply has the mails %v", ns)
	}
	if n := len(rec.Pile.Back); n == 0 || n > 3 || len(rec.Steps) != 5 {
		t.Errorf("%d of %d parts went back", n, len(rec.Steps))
	}
}

// Once no part waits, a computer with nothing to do also does the one that another takes much longer over, and the
// first whole answer counts. The slow one is called off, and nobody waits for it.
func TestAQuickComputerDoesASlowOnesPartToo(t *testing.T) {
	_, a, by := pileNet(t, "Studio", "Laptop", "Attic")
	never, calledOff := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(never) })
	go func() { // the last part is done only once the slow one has heard that nobody waits for it any more
		for end := time.Now().Add(18 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			by["Attic"].mu.Lock()
			off := by["Attic"].off
			by["Attic"].mu.Unlock()
			if off > 0 {
				break
			}
		}
		close(calledOff)
	}()
	for name, o := range by {
		o.waits = func(q pileAsked) chan struct{} {
			switch {
			case q.kind != "part":
			case name == "Attic":
				return never
			case slices.Contains(q.things, 24):
				return calledOff
			case slices.ContainsFunc(by["Attic"].was("part"), func(o pileAsked) bool { return slices.Equal(o.things, q.things) }):
				return after(400 * time.Millisecond) // the slow one's part too: long enough for the card to be seen saying so
			}
			return after(30 * time.Millisecond)
		}
	}
	began := time.Now()
	run := pileTask(t, a, pileMails(24))
	also := false
	hereUntil(t, "the task is over", func() bool {
		run.mu.Lock()
		defer run.mu.Unlock()
		for _, s := range run.rec.Steps {
			also = also || s.Device == "Attic" && s.Also != "" && s.Also != "Attic"
		}
		return run.finished
	})
	rec := pileEnds(t, a, run)
	if ns := theMails(t, replyOf(t, a, run).Content); !slices.Equal(ns, upTo(24)) || rec.Phase != "done" {
		t.Fatalf("%s: the reply has the mails %v", rec.Phase, ns)
	}
	if took := time.Since(began); took > 15*time.Second {
		t.Errorf("it waited %s for the slow one", took)
	}
	if !also {
		t.Error("the card never said that another computer was at the slow one's part too")
	}
	for _, s := range rec.Steps {
		if s.Device == "Attic" || s.Status != "done" || s.Also != "" {
			t.Errorf("%s was done by %s (%s), too: %q", s.Title, s.Device, s.Status, s.Also)
		}
	}
	hereUntil(t, "the slow one was called off", func() bool {
		by["Attic"].mu.Lock()
		defer by["Attic"].mu.Unlock()
		return by["Attic"].off == 1
	})
}

// A computer that says no when it's to do a slow one's part too is asked again after a while, not at once and without end.
func TestASecondGoThatNobodyTakesIsntTriedWithoutEnd(t *testing.T) {
	var mu sync.Mutex
	refused := 0
	pileRefuses = func(body string) bool {
		mu.Lock()
		defer mu.Unlock()
		if strings.Contains(body, `"except":["`) {
			refused++
			return true
		}
		return false
	}
	t.Cleanup(func() { pileRefuses = nil })
	_, a, by := pileNet(t, "Studio", "Laptop")
	for name, o := range by {
		o.waits = func(q pileAsked) chan struct{} {
			if name == "Laptop" && q.kind == "part" {
				return after(1500 * time.Millisecond)
			}
			return after(20 * time.Millisecond)
		}
	}
	run := pileTask(t, a, pileMails(12))
	if rec := pileEnds(t, a, run); rec.Phase != "done" || rec.Pile.Done != 12 {
		t.Fatalf("%s %q, %d done", rec.Phase, rec.Error, rec.Pile.Done)
	}
	mu.Lock()
	defer mu.Unlock()
	if refused < 1 || refused > 20 { // a second and a half, a tenth of a second apart
		t.Errorf("it was tried %d times", refused)
	}
}

// A computer whose answers are no use doesn't get the same part again: another one does it. What nobody gets done is
// left out, and the reply says which it is.
func TestAPartThatComesToNothingGoesToAnotherComputer(t *testing.T) {
	_, a, by := pileNet(t, "Studio", "Laptop")
	by["Laptop"].says = func(q pileAsked) string {
		return map[string]string{"part": "I'd rather not.", "back": "Still no."}[q.kind]
	}
	by["Studio"].waits = func(q pileAsked) chan struct{} { return after(40 * time.Millisecond) } // so that the other has its share
	by["Studio"].says = func(q pileAsked) string {
		if slices.Contains(q.things, 7) {
			return mailsOf(slices.DeleteFunc(slices.Clone(q.things), func(n int) bool { return n == 7 })) + "\n" // never the 7th
		}
		return ""
	}
	run := pileTask(t, a, pileMails(12))
	rec := pileEnds(t, a, run)
	m := replyOf(t, a, run)
	want := slices.DeleteFunc(upTo(12), func(n int) bool { return n == 7 })
	if ns := theMails(t, m.Content); !slices.Equal(ns, want) || rec.Phase != "done" {
		t.Fatalf("%s: the reply has the mails %v", rec.Phase, ns)
	}
	if m.Note != "1 of the 12 mails has no answer: 7. The tries at it came to nothing." {
		t.Errorf("the note is %q", m.Note)
	}
	if len(by["Laptop"].was("part")) == 0 {
		t.Error("the one with no use was never asked, so this shows nothing")
	}
	tries := 0
	for _, o := range by {
		for _, q := range o.was("part") {
			if slices.Contains(q.things, 7) {
				tries++
			}
		}
	}
	if tries != pileGoes {
		t.Errorf("mail 7 was begun %d times", tries)
	}
	seen := map[int]int{}
	for _, q := range by["Laptop"].was("part") {
		for _, n := range q.things {
			if seen[n]++; seen[n] > 1 {
				t.Errorf("mail %d went to the same computer again", n)
			}
		}
	}
	for _, s := range rec.Steps {
		if (s.Status == "failed") != strings.Contains(s.Error, "Mail 7 came back without an answer") {
			t.Errorf("%s: %s %q", s.Title, s.Status, s.Error)
		}
	}
}

// A part that came to nothing on one computer is another one's to do. But when that other one is somebody else's for an
// hour, or has it and stands still, the first one doesn't sit by: it gets it once more, and the pile ends.
func TestAPileDoesntHangOnAComputerSomebodyElseHolds(t *testing.T) {
	for _, held := range []bool{true, false} {
		t.Run(fmt.Sprintf("somebody else holds it: %v", held), func(t *testing.T) {
			_, a, by := pileNet(t, "Studio", "Laptop")
			pileWaits, pileStale = 400*time.Millisecond, 400*time.Millisecond
			never := make(chan struct{})
			t.Cleanup(func() { close(never) })
			by["Laptop"].waits = func(q pileAsked) chan struct{} {
				if q.kind == "question" {
					return nil
				}
				return never
			}
			if held {
				c, err := a.node.client()
				if err == nil {
					_, err = c.Submit(t.Context(), submitReq{Target: "laptop", Messages: []ChatMessage{{Role: "user", Content: "something else"}}})
				}
				if err != nil {
					t.Fatal(err)
				}
				hereUntil(t, "it's at the other work", func() bool { return len(by["Laptop"].was("work")) == 1 })
			}
			var mu sync.Mutex
			first := map[int]bool{}
			by["Studio"].waits = func(q pileAsked) chan struct{} { return after(20 * time.Millisecond) }
			by["Studio"].says = func(q pileAsked) string { // of no use the first time, and right the second
				mu.Lock()
				defer mu.Unlock()
				if q.kind == "back" || q.kind == "part" && !first[q.things[0]] {
					first[q.things[0]] = true
					return "I'd rather not."
				}
				return ""
			}
			rec := pileEnds(t, a, pileTask(t, a, pileMails(12)))
			if rec.Phase != "done" || rec.Pile.Done != 12 {
				t.Errorf("%s %q, %d done", rec.Phase, rec.Error, rec.Pile.Done)
			}
			if n := len(by["Laptop"].was("part")); held && n > 0 || !held && n == 0 {
				t.Errorf("the other one was asked for %d parts", n)
			}
		})
	}
}

// When exactly a part goes back to where it came to nothing: that computer is free, and nobody else takes it or gets it
// done. And of the parts that wait, those come after all others.
func TestWhenAPartGoesBackToWhereItFailed(t *testing.T) {
	_, a, _ := pileNet(t, "Studio", "Laptop")
	ago := func(d time.Duration) time.Time { return time.Now().Add(-d) }
	at := func(device string, since time.Time) *pileGo {
		return &pileGo{device: device, asked: since, since: since}
	}
	waiting := func(since time.Time) *pileGo { return &pileGo{asked: since} }
	for name, c := range map[string]struct {
		part, other   *pileGo
		back, stopped bool
	}{
		"nobody takes it":                              {waiting(ago(time.Hour)), nil, true, true},
		"it has only just begun to wait":               {waiting(ago(time.Second)), nil, false, false},
		"the other one is at another part":             {waiting(ago(time.Hour)), at("laptop", ago(time.Second)), false, false},
		"the other one stands still at another part":   {waiting(ago(time.Hour)), at("laptop", ago(time.Hour)), true, true},
		"the other one has it":                         {at("laptop", ago(time.Second)), nil, false, false},
		"the other one has it and stands still":        {at("laptop", ago(time.Hour)), nil, true, false},
		"nobody takes it, and it failed where work is": {waiting(ago(time.Hour)), at("studio", ago(time.Second)), false, false},
	} {
		stopped := false
		c.part.stop = func() { stopped = true }
		r := &pileRun{t: a.tasks, parts: []*pilePart{{not: []string{"studio"}, goes: []*pileGo{c.part}}, {step: 1}}}
		if c.other != nil {
			r.parts[1].goes = []*pileGo{c.other}
		}
		if r.forgive(); (r.parts[0].not == nil) != c.back || stopped != c.stopped {
			t.Errorf("%s: it may go back: %v, it's called off: %v", name, r.parts[0].not == nil, stopped)
		}
	}
	r := &pileRun{t: a.tasks, parts: []*pilePart{{not: []string{"studio"}}, {step: 1, not: []string{"studio", "laptop"}}, {step: 2}, {step: 3}}}
	var order []int
	for g := r.next(t.Context()); g != nil; g = r.next(t.Context()) {
		order = append(order, g.part.step)
	}
	if !slices.Equal(order, []int{2, 3, 0, 1}) {
		t.Errorf("the parts are begun in the order %v", order)
	}
}

// Stop keeps what's done: the answers that are there, and a line that says how many.
func TestAPileThatsStoppedKeepsWhatsDone(t *testing.T) {
	_, a, by := pileNet(t, "Studio", "Laptop")
	never := make(chan struct{})
	t.Cleanup(func() { close(never) })
	for _, o := range by {
		o.waits = func(q pileAsked) chan struct{} {
			if q.kind == "part" && q.things[0] > 6 {
				return never
			}
			return nil
		}
	}
	run := pileTask(t, a, pileMails(12))
	hereUntil(t, "two parts are done, and two are under way", func() bool {
		run.mu.Lock()
		defer run.mu.Unlock()
		done, at := 0, 0
		for _, s := range run.rec.Steps {
			if s.Status == "done" {
				done += s.Things
			} else if s.Status == "running" {
				at++
			}
		}
		return done == 6 && at == 2
	})
	if s, err := a.sessions.Get(run.sessionID); err != nil || !slices.Equal(theMails(t, s.Messages[1].Content), upTo(6)) {
		t.Errorf("the chat doesn't have what's done so far (%v)", err)
	}
	if err := a.tasks.Cancel(run.id); err != nil {
		t.Fatal(err)
	}
	rec := pileEnds(t, a, run)
	m := replyOf(t, a, run)
	if rec.Phase != "cancelled" || m.Status != "cancelled" || m.Note != "Stopped: 6 of the 12 mails are here." || !slices.Equal(theMails(t, m.Content), upTo(6)) {
		t.Errorf("%s %s %q:\n%s", rec.Phase, m.Status, m.Note, m.Content)
	}
	for _, s := range rec.Steps {
		if s.Status != "done" && (s.Status != "failed" || s.Error != "cancelled") {
			t.Errorf("%s is %s %q", s.Title, s.Status, s.Error)
		}
	}
}

// What a request wants about all of them together is written after them by one model, which gets what the program has
// counted and writes none of them again. What it's to write stands last, or it goes on with the answers it has just read;
// one that has written nothing else is asked once more.
func TestWhatsWantedAboutAllComesAfterThem(t *testing.T) {
	_, a, by := pileNet(t, "Studio", "Laptop")
	var mu sync.Mutex
	tries := 0
	for _, o := range by {
		o.says = func(q pileAsked) string {
			switch q.kind {
			case "question":
				return strings.Replace(pileYes, `"also": ""`, `"also": "a line with how much money goes back in all"`, 1)
			case "more":
				mu.Lock()
				defer mu.Unlock()
				if tries++; tries == 1 {
					return "Here they are:\n\n" + mailsOf(upTo(12))
				}
				return mailsOf(upTo(12)) + "\n\nAll in all: fine."
			}
			return ""
		}
	}
	run := pileTask(t, a, pileMails(12)+"\nEnd with a line: how much money goes back in all.")
	pileEnds(t, a, run)
	m := replyOf(t, a, run)
	if !slices.Equal(theMails(t, m.Content), upTo(12)) || strings.Count(m.Content, `"mail": 7,`) != 1 || !strings.HasSuffix(m.Content, "\n```\n\nAll in all: fine.") {
		t.Errorf("the reply is\n%s", m.Content)
	}
	more := append(by["Studio"].was("more"), by["Laptop"].was("more")...)
	if len(more) != 2 {
		t.Fatalf("its model was asked %d times", len(more))
	}
	for _, q := range more {
		if !strings.Contains(q.msgs[0].Content, "a line with how much money goes back in all") || !strings.Contains(q.msgs[1].Content, "- refund: 12 of them above 0, 1,164 all together, the most 97 (Mail 1).") {
			t.Errorf("its model was asked %+v", q.msgs)
		}
	}
	const wish = "Write only what's still missing, to stand after them: a line with how much money goes back in all"
	if ends := func(s string) bool {
		return strings.HasSuffix(more[0].msgs[1].Content, s) || strings.HasSuffix(more[1].msgs[1].Content, s)
	}; !ends(wish) || !ends(wish+pileMoreAgain) {
		t.Errorf("the wish doesn't stand last, or nobody says what was wrong:\n%s", more[1].msgs[1].Content)
	}
}

// Things that a request gives only a number for get a list first, and every part has all of it, so that no two are alike.
func TestAPileOfThingsToMakeUpHasAListFirst(t *testing.T) {
	_, a, by := pileNet(t, "Studio", "Laptop")
	var mu sync.Mutex
	lists := 0
	for _, o := range by {
		o.says = func(q pileAsked) string {
			switch q.kind {
			case "question":
				return `{"pile": true, "list": "new", "title": "Night market", "one": "shop", "many": "shops", "answer": "a paragraph about the shop", "form": "text", "words": 120}`
			case "list":
				mu.Lock()
				defer mu.Unlock()
				if lists++; lists == 1 {
					return lots(1, 13, "@. **Shop N@**: sells @ kinds of lamps\n") // one too many
				}
				return "Here you are:\n" + lots(1, 12, "@. **Shop N@**: sells @ kinds of lamps\n")
			}
			var b strings.Builder
			for _, n := range q.things {
				fmt.Fprintf(&b, "[[%d]]\nThe lamps glow, all %d of them.\nCome in.\n\n", n, n)
			}
			return b.String()
		}
	}
	run := pileTask(t, a, "Write 12 shops for a night market, a paragraph each.")
	rec := pileEnds(t, a, run)
	m := replyOf(t, a, run)
	if rec.Phase != "done" || rec.Pile == nil || !rec.Pile.Made || rec.Pile.Count != 12 || strings.Count(m.Content, "### Shop N") != 12 || !strings.HasPrefix(m.Content, "### Shop N1\n\nThe lamps glow, all 1 of them.\nCome in.\n\n### Shop N2\n\n") {
		t.Fatalf("%s %q\n%s", rec.Phase, rec.Error, m.Content)
	}
	if lists != 2 {
		t.Errorf("a list with one too many was taken: %d were asked for", lists)
	}
	for _, o := range by {
		for _, q := range o.was("list") { // what's to be written now stands last: the request's own words are an order for the shops
			if !strings.HasPrefix(q.msgs[1].Content, "Write 12 shops") || !strings.HasSuffix(q.msgs[1].Content, "Write only the list they work from, 12 lines in all, numbered from 1 to 12. Each is a line of 10 to 25 words: a short name, a colon, and what makes this one different.") {
				t.Errorf("the list is asked for with\n%s", q.msgs[1].Content)
			}
		}
		for _, q := range o.was("question") { // that they must differ is no reason for no, and the model hears so
			if ask := q.msgs[1].Content; !strings.Contains(ask, "The request asks for 12 shops. If each of them is a thing of its own that has to be made up, a list of what each one will be is written first and everybody gets it") {
				t.Errorf("the question is\n%s", ask)
			}
		}
		for _, q := range o.was("part") {
			if ask := q.msgs[1].Content; !strings.Contains(ask, "All 12 shops, so that no two come out alike:\n1. **Shop N1**: sells 1 kinds of lamps\n") || !strings.Contains(ask, "12. **Shop N12**") || !strings.HasSuffix(ask, "a paragraph about the shop") {
				t.Errorf("a part is asked\n%s", ask)
			}
		}
	}
}

// Nobody knows before how long a program gets. When the first ones are cut off, the next get the room these would have
// taken: with the same room again none of them would ever be whole. Nobody is asked for a bigger window than usual, and
// where only one of them fits into that at a time, they come one by one.
func TestWhatIsCutOffGetsMoreRoom(t *testing.T) {
	for long, most := range map[int]int{14_000: 9, 28_000: 12} { // tokens each, where they're thought to have 510
		_, a, by := pileNet(t, "Studio")
		by["Studio"].says = func(q pileAsked) string {
			if q.kind == "question" {
				return `{"pile": true, "list": "A", "one": "game", "many": "games", "form": "code", "words": 80}`
			}
			var b strings.Builder
			for k, n := range q.things {
				fmt.Fprintf(&b, "[[%d]]\n```js\nfunction game%d() {\n%s", n, n, strings.Repeat("  a = 1;\n", long/3))
				if (k+1)*long > q.room {
					return b.String() + "<cut>"
				}
				b.WriteString("}\n```\n")
			}
			return b.String()
		}
		run := pileTask(t, a, "Write a small game in JavaScript for each of these, as function game<number>():\n"+lots(1, 8, "@. a game with @ balls\n"))
		rec := pileEnds(t, a, run)
		m := replyOf(t, a, run)
		if rec.Phase != "done" || rec.Pile == nil || rec.Pile.Done != 8 || m.Note != "" {
			t.Errorf("%d tokens each: %s, %+v, %q", long, rec.Phase, rec.Pile, m.Note)
		}
		for n := 1; n <= 8; n++ {
			if strings.Count(m.Content, fmt.Sprintf("function game%d() {\n", n)) != 1 {
				t.Errorf("%d tokens each: game %d isn't there once", long, n)
			}
		}
		asked := by["Studio"].was("part", "back")
		for _, q := range asked {
			if q.window > 32768 || q.room > 30_000 {
				t.Errorf("%s had room for %d tokens in a window of %d", q, q.room, q.window)
			}
		}
		if len(asked) > most {
			t.Errorf("%d tokens each: it took %d tries: %v", long, len(asked), asked)
		}
	}
}

// What answers take is learned from those that came whole, or from one that was cut off in the middle.
func TestTheRoomForAnswers(t *testing.T) {
	words := madePile(t, "Shorten each.\n\n"+lots(1, 40, "@. A long line, number @\n"), `{"pile": true, "list": "A", "one": "line", "many": "lines", "form": "text", "words": 90}`)
	code := madePile(t, "Write a function for each.\n\n"+lots(1, 40, "@. add @\n"), `{"pile": true, "list": "A", "one": "function", "many": "functions", "form": "code", "words": 90}`)
	ask := []ChatMessage{{Role: "user", Content: strings.Repeat("word ", 1000)}} // about 1700 tokens
	whole := func(n int) map[int]pileAnswer {
		got := map[int]pileAnswer{100: {text: "broken", broken: []string{"off"}}}
		for i := range n {
			got[i] = pileAnswer{text: "fine"}
		}
		return got
	}
	for _, c := range []struct {
		name     string
		p        *pile
		things   int
		ev       genEvent
		got      map[int]pileAnswer
		from, to int
	}{
		{"texts, nothing known", words, 30, genEvent{}, nil, 9160, 9160},
		{"programs, nothing known", code, 4, genEvent{}, nil, 15240, 15240},
		{"many programs, nothing known", code, 8, genEvent{}, nil, 16000, 16000},
		{"texts as long as thought", words, 30, genEvent{Tokens: 4000, DoneReason: "stop"}, whole(30), 9160, 9160},
		{"texts four times as long", words, 10, genEvent{Tokens: 16000, DoneReason: "stop"}, whole(30), 8995, 8995},
		{"the first of them was too long", words, 4, genEvent{Tokens: 3000, DoneReason: "length"}, whole(0), 28000, 29000},
		{"nothing came, and not for its length", words, 4, genEvent{Tokens: 3000, DoneReason: "stop"}, whole(0), 4096, 4096},
		{"more than a window holds", code, 8, genEvent{Tokens: 12000, DoneReason: "length"}, whole(2), 27000, 29000},
	} {
		r := &pileRun{p: c.p, need: 9000}
		if c.got != nil {
			r.lasted(c.ev, c.got)
		}
		room, need, fits := r.roomLocked(ask, c.things, false)
		if room < c.from || room > c.to || need > pileWindow || need < 9000 || !fits {
			t.Errorf("%s: room for %d, want %d to %d, in a window for %d", c.name, room, c.from, c.to, need)
		}
		if _, after, _ := r.roomLocked(ask[:0], 1, false); after != need { // or the model is loaded anew for each part
			t.Errorf("%s: after a window for %d the next asks for one for %d", c.name, need, after)
		}
	}
	r := &pileRun{p: words, need: 50_000, long: 20_000} // the request itself needs more than usual
	if room, need, fits := r.roomLocked(ask, 4, false); room < 40_000 || need != 50_000 || !fits {
		t.Errorf("in a window that's big already there's room for %d, and it asks for %d", room, need)
	}
	r = &pileRun{p: words, need: 9000} // so much has been said that nothing more fits into the usual one
	if _, need, fits := r.roomLocked([]ChatMessage{{Role: "user", Content: strings.Repeat("word ", 20_000)}}, 1, false); fits || need < 32_000 || r.need != 9000 {
		t.Errorf("after a long conversation it fits: %v, in a window for %d, and the others ask for %d", fits, need, r.need)
	}
}

// In looping mode a pile's programs are run, as the usual way runs its result there. One that stops, or has a test that
// doesn't hold, goes back to its model with the line. What still stops at the end is named under the reply.
func TestAPilesProgramsAreRunInLoopingMode(t *testing.T) {
	py := findPython()
	if runtime.GOOS != "darwin" || !checkSandboxOK() || py == "" {
		t.Skip("needs macOS's sandbox and a Python")
	}
	for _, loop := range []bool{true, false} {
		t.Run(fmt.Sprintf("until it's done: %v", loop), func(t *testing.T) {
			quickPile(t)
			o := newPileOllama(t)
			a := NewApp(t.TempDir(), 0, 0, o.srv.URL)
			t.Cleanup(a.engines.StopAll)
			a.updateConfig(func(c *Config) { c.CheckResults = true })
			a.tools.mu.Lock()
			a.tools.ext["python"] = ToolInfo{ID: "python", Have: true, Path: py, Version: "Python 3.13"}
			a.tools.mu.Unlock()
			a.sysMu.Lock()
			a.sys = SysInfo{OS: "macOS", Arch: "arm64", Chip: "Apple M3 Ultra", RAMGB: 96, Cores: 28}
			a.sysMu.Unlock()
			a.ollama.check()
			o.says = func(q pileAsked) string {
				if q.kind == "question" {
					return `{"why": "each is a function of its own", "pile": true, "list": "A", "title": "Nine functions", "one": "function", "many": "functions", "answer": "a function and its tests", "form": "code", "words": 40}`
				}
				var b strings.Builder
				for _, n := range q.things {
					sum := n + 1
					switch {
					case n == 4 && q.kind == "part": // it's mended when its model hears of it
						sum = 99
					case n == 7: // never, though it writes another one each time
						sum = 99 - len(slices.DeleteFunc(o.was("back"), func(b pileAsked) bool { return !slices.Contains(b.things, 7) }))
					}
					fmt.Fprintf(&b, "[[%d]]\n```python\ndef add_%d(x):\n    \"\"\"Adds %d.\"\"\"\n    y = %d\n    z = x + y\n    return z\n\nassert add_%d(0) == %d\nassert add_%d(1) == %d\n```\n", n, n, n, n, n, n, n, sum)
				}
				return b.String()
			}
			s := a.sessions.New()
			if err := a.sessions.Save(s); err != nil {
				t.Fatal(err)
			}
			run, err := a.tasks.Start(taskReq{SessionID: s.ID, Loop: loop, Goal: "Write each of these in Python with two asserts:\n" + lots(1, 9, "@. a function that adds @\n")})
			if err != nil {
				t.Fatal(err)
			}
			rec := pileEnds(t, a, run)
			m := replyOf(t, a, run)
			var said []string
			for _, b := range rec.Pile.Back {
				said = append(said, b.What)
			}
			all := strings.Join(said, "\n")
			if rec.Phase != "done" || rec.Pile.Done != 9 || strings.Count(m.Content, "def add_") != 9 {
				t.Fatalf("%s %q, %d done\n%s", rec.Phase, rec.Error, rec.Pile.Done, m.Content)
			}
			if !loop {
				if all != "" || m.Note != "" || !strings.Contains(m.Content, "assert add_4(1) == 99") {
					t.Errorf("without it something was run: %s %s", all, m.Note)
				}
				return
			}
			if !strings.Contains(all, `Function 4 stops at line 8 of its code when it's run in Python 3.13, "assert add_4(1) == 99": AssertionError.`) || strings.Contains(m.Content, "assert add_4(1) == 99") || !strings.Contains(m.Content, "assert add_4(1) == 5") {
				t.Errorf("the fourth: %s\n%s", all, m.Content)
			}
			if m.Note != `Function 7 still stops at line 8 of its code when it's run in Python 3.13, "assert add_7(1) == 95": AssertionError.` || len(rec.Pile.Back) != 1+pileMendsLoop || rec.Pile.Back[pileMendsLoop].Mended {
				t.Errorf("the note is %q, and went back: %+v", m.Note, rec.Pile.Back)
			}
			for _, n := range []int{1, 2, 3, 5, 6, 8, 9} {
				if strings.Contains(all, fmt.Sprintf("Function %d ", n)) {
					t.Errorf("function %d was sent back though it runs: %s", n, all)
				}
			}
		})
	}
}

// Things to make up that only have to differ from each other are a pile, though a model says no to them at first: the list
// sees to that, and told so it looks once more. Any other reason stands, and so does a second no.
func TestThatTheyHaveToDifferIsNoReason(t *testing.T) {
	const goal = "Write 12 shops for a night market, a paragraph each. No two may sell the same."
	no := func(why string) string { return fmt.Sprintf(`{"why": %q, "pile": false}`, why) }
	const yes = `{"why": "each is a shop of its own", "pile": true, "list": "new", "title": "Night market", "one": "shop", "many": "shops", "answer": "a paragraph", "form": "text", "words": 120}`
	for name, c := range map[string]struct {
		goal, first, again string
		asks               int
		pile               bool
	}{
		"they have to differ":            {goal, no("no two may sell the same, so uniqueness needs all of them"), yes, 2, true},
		"and they are one thing as well": {goal, no("the stalls have to differ"), no("they are parts of one street"), 2, false},
		"they are parts of one thing":    {goal, no("the shops are parts of one page"), yes, 1, false},
		"they stand in the request":      {"Write 12 slogans for these, no word twice in all of them:\n" + lots(1, 12, "@. shop S@\n"), no("no word may be repeated"), yes, 1, false},
		"nobody can read the second":     {goal, no("they must not repeat"), "Hm.", 2, false},
	} {
		asked := []submitReq{}
		lists := listsIn(c.goal)
		n, said := countAsked(c.goal)
		req := taskReq{Goal: c.goal}
		p, why, err := pileOf(req, lists, n, said, pileQuestion(req, lists, said), func(q submitReq) (string, error) {
			asked = append(asked, q)
			return []string{c.first, c.again}[len(asked)-1], nil
		})
		if err != nil || (p != nil) != c.pile || len(asked) != c.asks || p == nil && why == "" {
			t.Errorf("%s: a pile: %v (%s), asked %d times, %v", name, p != nil, why, len(asked), err)
		}
		if len(asked) == 2 {
			again := asked[1]
			if len(again.Messages) != 4 || again.Messages[2].Content != c.first || !strings.Contains(again.Messages[3].Content, "what each of the 12 shops is, no two alike") || again.Options["temperature"] != 0 || len(asked[0].Messages) != 2 {
				t.Errorf("%s: the second time it's asked %+v", name, again.Messages[2:])
			}
		}
	}
	if _, _, err := pileOf(taskReq{Goal: goal}, nil, 12, "12 shops", submitReq{}, func(submitReq) (string, error) { return "", errors.New("the computer is gone") }); err == nil {
		t.Error("nobody hears that the question came to nothing")
	}
}

// A request that a model finds no pile, or answers with something nobody can read, goes the way of every long task, and
// so does one without a list, which nobody is asked about: with the same words as ever.
func TestWhatIsNoPileGoesAsBefore(t *testing.T) {
	for name, c := range map[string]struct {
		goal, says string
		questions  int
	}{
		"no list":            {"Answer these mails." + strings.Repeat(" The rules are the rules.", 60), "", 0},
		"the model says no":  {pileMails(12), `{"why": "they belong together", "pile": false}`, 1},
		"nobody can read it": {pileMails(12), "Dear customer, about mail 1", 2},
	} {
		t.Run(name, func(t *testing.T) {
			_, a, by := pileNet(t, "Studio", "Laptop")
			for _, o := range by {
				o.says = func(q pileAsked) string {
					if q.kind == "question" {
						return c.says
					}
					return ""
				}
			}
			run := pileTask(t, a, c.goal)
			rec := pileEnds(t, a, run)
			if m := replyOf(t, a, run); rec.Phase != "done" || rec.Pile != nil || m.Content != "All of it." || rec.Title != "Mails" {
				t.Errorf("%s %+v %q", rec.Phase, rec.Pile, m.Content)
			}
			var questions, plans, work int
			for _, o := range by {
				questions += len(o.was("question"))
				work += len(o.was("work"))
				for _, q := range o.was("plan") {
					plans++
					goal := strings.TrimSpace(c.goal)
					want := planRequest(taskReq{Goal: goal}, 1, "", "", nil)
					if want.PreferModel == "" {
						want = planByAnother(want, goal)
					}
					if !slices.EqualFunc(q.msgs, want.Messages, func(a, b ChatMessage) bool { return a.Role == b.Role && a.Content == b.Content }) {
						t.Errorf("the planner was asked with other words than ever:\n%s", q.msgs[1].Content)
					}
				}
			}
			if questions != c.questions || plans != 1 || work != 2 {
				t.Errorf("%d questions, %d plans, %d steps", questions, plans, work)
			}
		})
	}
}

// One computer in no network does a pile too, part by part.
func TestAPileOnOneComputerAlone(t *testing.T) {
	quickPile(t)
	o := newPileOllama(t, hereModel("slow:60b", "60B", 40), hereModel("mid:30b", "30B", 18), hereModel("quick:9b", "9B", 6))
	a := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	t.Cleanup(a.engines.StopAll)
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", Arch: "arm64", Chip: "Apple M3 Ultra", RAMGB: 96, Cores: 28}
	a.sysMu.Unlock()
	for model, toks := range map[string]int{"slow:60b": 12, "mid:30b": 50, "quick:9b": 150} {
		a.perf.Record(model, ChatStats{EvalCount: 10 * toks, EvalDuration: 10e9})
	}
	a.ollama.check()
	run := pileTask(t, a, pileMails(20))
	rec := pileEnds(t, a, run)
	if m := replyOf(t, a, run); rec.Phase != "done" || !slices.Equal(theMails(t, m.Content), upTo(20)) || !rec.Steps[0].Local {
		t.Errorf("%s %q\n%s", rec.Phase, rec.Error, m.Content)
	}
	if n := len(o.was("part")); n != len(rec.Steps) || n < 2 || rec.Summary != fmt.Sprintf("The same job for every mail, so it's done in %d parts, one after the other.", n) {
		t.Errorf("%d parts were asked for, of %d: %q", n, len(rec.Steps), rec.Summary)
	}
	for _, q := range o.was() {
		if q.model != "mid:30b" { // neither the slowest, nor a small one beside it
			t.Errorf("a %s went to %s", q.kind, q.model)
		}
	}
}

// Once the last part is done, nobody writes into the chat what was there a moment before: the end waits for whoever is
// just writing, and who comes later doesn't. Else the finished reply could lack a part, and nothing would say so.
func TestNothingOlderIsSavedAfterTheEnd(t *testing.T) {
	quickPile(t)
	a := NewApp(t.TempDir(), 0, 0, newPileOllama(t).srv.URL)
	t.Cleanup(a.engines.StopAll)
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", Arch: "arm64", Chip: "Apple M3 Ultra", RAMGB: 96, Cores: 28}
	a.sysMu.Unlock()
	a.ollama.check()
	run := pileTask(t, a, pileMails(12))
	pileEnds(t, a, run)
	whole := replyOf(t, a, run).Content
	run.mu.Lock()
	run.saved = "[an older state]"
	run.mu.Unlock()
	r := &pileRun{t: a.tasks, run: run}
	r.saving.Lock() // somebody is writing
	over := make(chan struct{})
	go func() {
		r.work(t.Context()) // no part is left
		close(over)
	}()
	select {
	case <-over:
		t.Error("the end didn't wait for who was writing")
	case <-time.After(150 * time.Millisecond):
	}
	r.saving.Unlock()
	<-over
	r.keep()
	if now := replyOf(t, a, run).Content; now != whole || len(theMails(t, now)) != 12 {
		t.Errorf("after the end the chat has\n%s", now)
	}
	r.shut = false
	if r.keep(); replyOf(t, a, run).Content != "[an older state]" {
		t.Error("while the task goes on it isn't kept, so this shows nothing")
	}
}

// A computer whose own model the network doesn't get takes parts too, with that one, and what's wrong with its answers
// goes back to it here. When it lends one that's about as quick and as big, the parts go to that: no second big model is
// loaded for them.
func TestTheAskingComputersShareOfAPile(t *testing.T) {
	for _, lent := range []bool{false, true} {
		t.Run(fmt.Sprintf("lends one as good: %v", lent), func(t *testing.T) {
			quiet := filepath.Join(t.TempDir(), "sys.json")
			if err := os.WriteFile(quiet, []byte(`{"os":"macOS","arch":"arm64","chip":"Apple M3 Ultra","ram_gb":96,"cores":28,"load":{"gpu":3,"cpu":3,"mem":30}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("CHIMERA_SYSINFO", quiet)
			quickPile(t)
			h := helperTestHub(t)
			hub := httptest.NewServer(h.routes())
			t.Cleanup(func() { hub.CloseClientConnections(); hub.Close() })
			models := []string{hereModel("big:40b", "40B", 40), hereModel("hydra:1.0", "4B", 3)}
			if lent {
				models = append(models, hereModel("same:38b", "38B", 18))
			}
			own, others := newPileOllama(t, models...), newPileOllama(t)
			a := hereJoin(t, h, hub.URL, "s", "Studio", &hereOllama{srv: own.srv}, 20)
			a.perf.Record("same:38b", ChatStats{EvalCount: 600, EvalDuration: 10e9})
			a.ollama.check()
			hereJoin(t, h, hub.URL, "w", "Worker", &hereOllama{srv: others.srv}, 0)
			hereUntil(t, "both ask for work, and it's known what they lend", func() bool {
				signal1(a.node.beatNow)
				h.mu.Lock()
				defer h.mu.Unlock()
				return len(h.waiters) == 2 && len(a.node.othersModels()) == 1 && len(h.st.Devices["s"].models) == len(models)-1
			})
			for _, o := range []*pileOllama{own, others} {
				o.waits = func(q pileAsked) chan struct{} { return after(200 * time.Millisecond) } // so that both have some
				o.says = func(q pileAsked) string {
					if o == own && q.kind == "part" { // it forgets the last one, each time
						return mailsOf(q.things[:len(q.things)-1])
					}
					return ""
				}
			}
			rec := pileEnds(t, a, pileTask(t, a, pileMails(16)))
			if rec.Phase != "done" || rec.Pile.Done != 16 {
				t.Fatalf("%s %q, %d done", rec.Phase, rec.Error, rec.Pile.Done)
			}
			want := map[bool]string{false: "big:40b", true: "same:38b"}[lent]
			parts, backs := own.was("part"), own.was("back")
			if len(parts) == 0 || len(backs) != len(parts) || len(others.was("part")) == 0 {
				t.Errorf("here %d parts and %d of them sent back, there %d", len(parts), len(backs), len(others.was("part")))
			}
			for _, q := range append(parts, backs...) {
				if q.model != want {
					t.Errorf("a %s ran on %s, not %s", q.kind, q.model, want)
				}
			}
			for _, s := range rec.Steps {
				if s.Device == "Studio" && (s.Model != want || s.Local == lent) {
					t.Errorf("%s was done with %s, here: %v", s.Title, s.Model, s.Local)
				}
			}
		})
	}
}

// Answers that are to go back to a computer that somebody else has by then don't wait for it: whoever is free gets the
// whole conversation, and so it is with one that has stopped lending.
func TestWhatsWrongGoesElsewhereWhenItsComputerIsTaken(t *testing.T) {
	for _, gone := range []bool{false, true} {
		t.Run(fmt.Sprintf("it stopped lending: %v", gone), func(t *testing.T) {
			_, a, by := pileNet(t, "Studio", "Laptop")
			pileSecond = time.Hour // or the other one does the whole part too, meanwhile
			never := make(chan struct{})
			t.Cleanup(func() { close(never) })
			var once sync.Once
			by["Laptop"].waits = func(q pileAsked) chan struct{} {
				if q.kind == "work" {
					return never
				}
				return after(20 * time.Millisecond)
			}
			by["Laptop"].says = func(q pileAsked) string {
				if q.kind != "part" {
					return ""
				}
				once.Do(func() { // before its answer is there, somebody else wants that computer, or its person has it back
					if gone {
						by["Laptop"].app.node.Disconnect("finish")
						return
					}
					c, err := a.node.client()
					if err == nil {
						_, err = c.Submit(t.Context(), submitReq{Target: "laptop", Messages: []ChatMessage{{Role: "user", Content: "something else"}}})
					}
					if err != nil {
						t.Error(err)
					}
				})
				return mailsOf(q.things[1:]) // the first one is missing
			}
			by["Studio"].waits = func(q pileAsked) chan struct{} { return after(20 * time.Millisecond) }
			rec := pileEnds(t, a, pileTask(t, a, pileMails(12)))
			if rec.Phase != "done" || rec.Pile.Done != 12 {
				t.Fatalf("%s %q, %d done", rec.Phase, rec.Error, rec.Pile.Done)
			}
			back := by["Studio"].was("back")
			if len(back) == 0 && gone { // on a busy computer it's gone before its answer is here: then all of the part goes elsewhere
				lost := by["Laptop"].was("part")[0].things
				if !slices.ContainsFunc(by["Studio"].was("part"), func(q pileAsked) bool { return slices.Equal(q.things, lost) }) {
					t.Errorf("nobody else was asked for %v", lost)
				}
			} else if len(back) == 0 && len(by["Laptop"].was("back")) > 0 { // nor does it always hear of the other work before it gets its own answers back
				t.Log("it had them back before the other work came")
			} else if len(back) == 0 || len(back[0].msgs) != 4 || len(back[0].things) != 1 {
				t.Errorf("the other computer was asked %v", back)
			}
		})
	}
}

// The hub gives a part to whoever would be done with it soonest, also to the one that has done the last three. A computer
// does it with its small model only when it has no bigger one, one that's left out gets it from nobody, and how long it
// took isn't taken for the time of a whole step.
func TestTheHubsChoiceForAPart(t *testing.T) {
	h, asker := fleetHub(t)
	h.st.Devices["fx2"].models = append(h.st.Devices["fx2"].models, ModelInfo{Name: "quick:9b", ParamsB: 9, Fits: "comfortable", TokS: 400})
	h.st.WorkerSecs = map[string]float64{workerKey("fx3", hereticM.Name): 40, workerKey("fx2", gptossM.Name): 60, workerKey("fx4", qwen359M.Name): 131}
	was := fmt.Sprint(h.st.WorkerSecs)
	body := func(more string) string {
		return `{"messages":[{"role":"user","content":"a part"}],"prefer":"part","need_ctx":3000,"task_id":"t1"` + more + `}`
	}
	give := func(more string) *hubStep {
		for _, id := range []string{"fx2", "fx3", "fx4"} {
			if h.waiters[id] == nil {
				h.waiters[id] = &waiter{deviceID: id, ch: make(chan *hubStep, 1)}
			}
		}
		st, rr := submitStep(t, h, asker, body(more))
		if rr.Code != 200 || st.Assigned == "" {
			t.Fatalf("submit: %d %s", rr.Code, rr.Body)
		}
		return st
	}
	for range 4 {
		st := give("")
		if st.Assigned != "fx3" || st.RunModel != hereticM.Name {
			t.Fatalf("a part went to %s on %s", st.RunModel, st.Assigned)
		}
		h.mu.Lock()
		st.Text.WriteString("ten answers")
		st.AssignedAt = time.Now().Add(-20 * time.Second)
		h.finishLocked(st, h.st.Devices["fx3"], "done", "")
		h.mu.Unlock()
	}
	if got := fmt.Sprint(h.st.WorkerSecs); got != was {
		t.Errorf("the hub learned from parts: %s, was %s", got, was)
	}
	if st := give(`,"except":["fx3","fx4"]`); st.Assigned != "fx2" || st.RunModel != qwen30M.Name && st.RunModel != gptossM.Name {
		t.Errorf("with FX3 and FX4 left out it went to %s on %s", st.RunModel, st.Assigned)
	}
	if _, rr := submitStep(t, h, asker, body(`,"except":["fx2","fx3","fx4"]`)); rr.Code != 409 {
		t.Errorf("a part nobody may have was taken: %d %s", rr.Code, rr.Body)
	}
}

// Beside a far bigger model elsewhere both of a computer's are small. The bigger one does the part there, unless it takes far longer.
func TestTheBiggerOfTwoUnlessItsFarSlower(t *testing.T) {
	h, _ := fleetHub(t)
	chat := func(name string, size, toks float64) ModelInfo {
		return ModelInfo{Name: name, ParamsB: size, Fits: "comfortable", TokS: toks, CtxMax: 32768, Caps: []string{"completion"}, Loaded: true}
	}
	h.st.Devices["fx3"].models = []ModelInfo{chat("huge:56b", 56, 36)}
	d, st := h.st.Devices["fx2"], &hubStep{Prefer: "part", NeedCtx: 3000}
	for speed, bigger := range map[float64]bool{30: true, 6: false} {
		d.models = []ModelInfo{chat("little:9b", 9, 40), chat("mid:14b", 14, speed)}
		if h.partScoreLocked(st, d, d.models[1]) > h.partScoreLocked(st, d, d.models[0]) != bigger {
			t.Errorf("at %v tokens a second the bigger one does it: %v", speed, !bigger)
		}
	}
}

// The card draws a pile's record as Chimera writes it (testdata/web_pile_test.js, web/pile.js).
func TestAPilesCard(t *testing.T) {
	at := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	step := func(k int, title, status, device string) hydraStep {
		return hydraStep{ID: fmt.Sprintf("s%d", k), Title: title, Status: status, Device: device, Model: "mid:14b", Things: 4, Started: at.Add(time.Duration(k) * time.Second)}
	}
	rec := TaskRecord{Goal: "Answer them.", Phase: "working", Started: at, hydraPlan: hydraPlan{Title: "Customer mails", Steps: []hydraStep{
		step(1, "Mails 1 to 4", "done", "Studio"), step(2, "Mails 5 to 8", "done", "Laptop"), step(3, "Mails 9 to 12", "running", "Attic"),
		step(4, "Mails 13 to 16", "running", "Studio"), {ID: "s5", Title: "Mails 17 to 20", Status: "waiting"}, step(6, "Mails 21 to 24", "failed", ""),
	}}, Pile: &TaskPile{One: "mail", Many: "mails", Count: 24, Done: 8, Back: []TaskPileBack{
		{Step: "s2", Device: "Laptop", What: "Mail 5 is missing.", Mended: true}, {Step: "s4", Device: "Studio", What: `Mail 13: "case" is "refund".`, Open: true},
	}}}
	rec.Steps[0].Output, rec.Steps[0].Local = "one", true
	rec.Steps[1].Output, rec.Steps[1].Tokens, rec.Steps[1].Back = "five <b>", 1200, 1
	rec.Steps[2].Also, rec.Steps[2].AlsoModel = "Laptop", "mid:14b"
	rec.Steps[5].Output, rec.Steps[5].Error, rec.Steps[5].Model = "twenty-one", "Mail 22 came back without an answer.", ""
	pageAgrees(t, "web_pile_test.js", rec)
}
