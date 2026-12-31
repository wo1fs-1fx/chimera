package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// A reply with a function that's wrong for an empty list, and what Remus and Romulus say of it.
const (
	twinAsk     = "Write a JavaScript function that reports the average of a list of numbers."
	twinAverage = "Here it is.\n\n```js\n// the average of a list of numbers\nfunction average(list) {\n  let sum = 0;\n  for (const n of list) {\n    sum += n;\n  }\n" +
		"  return sum / list.length;\n}\n\nfunction round(n, places) {\n  const by = 10 ** places;\n  return Math.round(n * by) / by;\n}\n\n" +
		"function report(list) {\n  const n = average(list);\n  return `The average is ${round(n, 2)}.`;\n}\n\nmodule.exports = { average, round, report };\n```\n\nCall `report([1, 2, 3])`."
	twinFinding = "```json\n[{\"code\": \"return sum / list.length;\", \"happens\": \"For an empty list it reports NaN\", \"fix\": \"give 0 for an empty list\"},\n" +
		" {\"code\": \"while (true) {\", \"happens\": \"It never ends\", \"fix\": \"\"}]\n```"
	twinMending = "An empty list gives 0 now.\n\n<<<<<<< FIND\n  return sum / list.length;\n=======\n  return list.length ? sum / list.length : 0;\n>>>>>>> END"
)

var twinMendedAverage = strings.Replace(twinAverage, "return sum / list.length;", "return list.length ? sum / list.length : 0;", 1)

// ctxOf and lastOf are a request's window and its newest message.
func ctxOf(req map[string]any) any { o, _ := req["options"].(map[string]any); return o["num_ctx"] }
func lastOf(req map[string]any) string {
	m := msgsOf(req)
	s, _ := m[len(m)-1]["content"].(string)
	return s
}

// One computer: both are the model that's loaded, in the window it has. Remus gets what was asked and the work, not
// the chat; a find that quotes what isn't there is left out; Romulus gets the chat and changes only what's wrong; and
// Remus reads it once more, told what was found before.
func TestRemusReadsAReplyAndRomulusPutsItRight(t *testing.T) {
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	o.next(thinksThenSays("A loop will do.", twinAverage), thinksThenSays("What of an empty list?", twinFinding), toolsSay(twinMending), toolsSay("[]"))
	sess, m := send(chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Twins: true})
	reqs, _, left := o.got()
	if len(reqs) != 4 || left != 0 {
		t.Fatalf("%d requests, %d answers left", len(reqs), left)
	}
	for i, r := range reqs {
		if r["model"] != "eyes:12b" || ctxOf(r) != ctxOf(reqs[0]) || r["shift"] != false {
			t.Errorf("request %d would load the model again: %v, window %v (the first's: %v)", i+1, r["model"], ctxOf(r), ctxOf(reqs[0]))
		}
	}
	his := msgsOf(reqs[1])
	if len(his) != 1 || !strings.Contains(lastOf(reqs[1]), "\"\"\"\n"+twinAsk+"\n\"\"\"") || !strings.Contains(lastOf(reqs[1]), "The file `the code`:\n```\n// the average") ||
		strings.Contains(lastOf(reqs[1]), "Here it is.") || strings.Contains(lastOf(reqs[1]), "A loop will do.") || reqs[1]["think"] != "low" {
		t.Errorf("what Remus was asked (%d messages, think %v):\n%s", len(his), reqs[1]["think"], lastOf(reqs[1]))
	}
	mine := msgsOf(reqs[2])
	if n := len(mine); mustJSON(mine[:n-2]) != mustJSON(msgsOf(reqs[0])) || mine[n-2]["content"] != twinAverage || mine[n-2]["role"] != "assistant" ||
		!strings.Contains(lastOf(reqs[2]), "1. line 7, `return sum / list.length;`: For an empty list it reports NaN. What he would change: give 0 for an empty list.") ||
		strings.Contains(lastOf(reqs[2]), "never ends") || !strings.Contains(lastOf(reqs[2]), "copied from the code") {
		t.Errorf("what Romulus was told:\n%s", lastOf(reqs[2]))
	}
	if again := lastOf(reqs[3]); !strings.Contains(again, "These were found before") || !strings.Contains(again, "return list.length ?") {
		t.Errorf("the second time Remus was asked:\n%s", again)
	}
	w := m.Twins
	if m.Content != twinMendedAverage || m.Status != "" || m.Thinking != "A loop will do." || w == nil {
		t.Fatalf("the reply: %s", mustJSON(m))
	}
	want := []twinTurn{{By: "remus", Out: 1, Fixed: "An empty list gives 0 now.", Finds: []twinFind{{Quote: "return sum / list.length;", Where: "line 7", Wrong: "For an empty list it reports NaN", Fix: "give 0 for an empty list"}}}, {By: "remus"}}
	for i := range w.Turns {
		w.Turns[i].Secs = 0
	}
	if !reflect.DeepEqual(w.Turns, want) || w.Over != "clean" || w.Doing != "" || w.First != twinAverage || w.Back || w.Tokens != 60 ||
		w.Romulus != (twinWho{Model: "eyes:12b"}) || w.Remus != w.Romulus {
		t.Errorf("what's kept of it: %s", mustJSON(w))
	}
	// The next message sends the reply as it is now, and nothing of the two.
	o.next(toolsSay("Yes."))
	send(chatReq{SessionID: sess.ID, Message: "And with one number?", Model: "eyes:12b", Here: true})
	reqs, _, _ = o.got()
	if b := mustJSON(reqs[0]["messages"]); !strings.Contains(b, "list.length ? sum") || strings.Contains(b, "Remus") || len(reqs) != 1 {
		t.Errorf("the next turn: %s", b)
	}
	// The page goes back to the first version and forth again.
	put := func(before string) (int, map[string]any) {
		b, _ := json.Marshal(map[string]any{"before": before, "twins": true})
		req := httptest.NewRequest("PUT", "/api/sessions/"+sess.ID+"/messages/1/content", bytes.NewReader(b))
		req.Header.Set("X-Chimera", "1")
		rec := httptest.NewRecorder()
		a.handler().ServeHTTP(rec, req)
		var got map[string]any
		json.Unmarshal(rec.Body.Bytes(), &got)
		return rec.Code, got
	}
	if code, got := put(twinMendedAverage); code != 200 || got["content"] != twinAverage || got["as_written"] != "" || got["twins"].(map[string]any)["old"] != true {
		t.Errorf("back to the first: %d %v", code, got)
	}
	if code, _ := put(twinMendedAverage); code != 409 {
		t.Errorf("a version that isn't there any more: %d", code)
	}
	if code, got := put(twinAverage); code != 200 || got["content"] != twinMendedAverage || got["twins"].(map[string]any)["old"] != nil {
		t.Errorf("forth again: %d %v", code, got)
	}
	// Once the person has changed it by hand it's theirs, and nothing takes its place.
	a.sessions.Edit(sess.ID, func(s *Session) { s.Messages[1].AsWritten, s.Messages[1].Content = s.Messages[1].Content, "mine" })
	if code, _ := put("mine"); code != 409 {
		t.Errorf("a reply changed by hand was swapped: %d", code)
	}
}

// Without the switch a reply is as it always was. With it, a short answer has nobody read it through, and one that
// asked for nothing that can be wrong is looked at once.
func TestWhichRepliesRemusReads(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	long := strings.Repeat("The first train leaves at nine and the ride takes two hours, so it's there at eleven. ", 14)
	for _, c := range []struct {
		name, said string
		twins      bool
		asked      int
	}{
		{"off", twinAverage, false, 1},
		{"a short answer", "It's Paris.", true, 1},
		{"a few lines of code", "```js\nconst a = 1;\nconst b = 2;\nconst c = 3;\nconst d = 4;\nconst e = 5;\nconst f = 6;\nconst g = 7;\n```", true, 1},
		{"a long answer in words", long, true, 2},
		{"code", twinAverage, true, 2},
	} {
		o.next(toolsSay(c.said), toolsSay("[]"))
		_, m := send(chatReq{Message: twinAsk, Model: "tiny:4b", Here: true, Twins: c.twins})
		reqs, _, _ := o.got()
		if len(reqs) == 2 && (reqs[1]["model"] != "tiny:4b" || ctxOf(reqs[1]) != ctxOf(reqs[0])) { // eyes:12b thinks, and is bigger
			t.Errorf("%s: on one computer Remus is another model: %v", c.name, reqs[1]["model"])
		}
		if len(reqs) != c.asked || m.Content != strings.TrimSpace(c.said) && m.Content != c.said || (m.Twins != nil) != (c.asked == 2) {
			t.Errorf("%s: %d requests, %s", c.name, len(reqs), mustJSON(m.Twins))
		} else if m.Twins != nil && (m.Twins.Over != "clean" || m.Twins.First != "" || len(m.Twins.Turns) != 1) {
			t.Errorf("%s: %s", c.name, mustJSON(m.Twins))
		}
	}
}

// A small model may think about its changes, and has the room for that.
func TestASmallRomulusThinks(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	o.next(toolsSay(twinAverage), toolsSay(twinFinding), toolsSay(twinMending), toolsSay("[]"))
	_, m := send(chatReq{Message: twinAsk, Model: "tiny:4b", Here: true, Twins: true})
	reqs, _, _ := o.got()
	if len(reqs) != 4 || m.Content != twinMendedAverage || reqs[2]["options"].(map[string]any)["num_predict"] != float64(twinRoom+twinMulls) {
		t.Errorf("%d requests: %v", len(reqs), reqs[2]["options"])
	}
	// One that goes on thinking is stopped, and answers from what it has thought.
	long := strings.Repeat("The empty list gives NaN, since it divides by zero. ", twinMulls*4/50)
	o.next(toolsSay(twinAverage), toolsSay(twinFinding), thinksThenSays(long, "never read"), toolsSay(twinMending), toolsSay("[]"))
	_, m = send(chatReq{Message: twinAsk, Model: "tiny:4b", Here: true, Twins: true})
	reqs, _, left := o.got()
	if left != 0 || len(reqs) != 5 || m.Content != twinMendedAverage || !strings.Contains(lastOf(reqs[3]), "Your thinking is below. Don't start it over") || reqs[3]["options"].(map[string]any)["num_predict"] != float64(twinRoom) {
		t.Errorf("one that thinks on and on: %d requests, %d left, %s", len(reqs), left, mustJSON(m.Twins))
	}
}

// An answer in words: Remus gets the question and the answer, a find about something that's missing may quote the
// question, and Romulus gives a short answer again whole.
func TestAnAnswerInWordsIsPutRight(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	ask := "Plan our day in Porto, three stops, and say what it costs in all."
	was := "**Morning.** Take the tram to the river, 4 euros each way, and walk along the quay as far as the old bridge, which opens at nine.\n\n" +
		"**Noon.** Lunch at the market hall costs about 15 euros. Try the soup, and sit by the window if there's room: the whole square is below you.\n\n" +
		strings.Repeat("**Evening.** The tower is open until eight and costs 6 euros; from the top you see the river as far as the sea.\n\n", 6) + "In all that's 25 euros."
	is := strings.Replace(was, "In all that's 25 euros.", "In all that's 29 euros: 8 for the tram, 15 for lunch and 6 for the tower.", 1)
	finds := `Here you go: [{"quote":"In all that's 25 euros","wrong":"8 and 15 and 6 make 29","fix":"29 euros"},{"quote":"three stops","wrong":"The bridge isn't one of them","fix":""},{"quote":"the museum is shut","wrong":"It's open","fix":""}]`
	o.next(toolsSay(was), toolsSay(finds), toolsSay(is), toolsSay("[]"))
	_, m := send(chatReq{Message: ask, Model: "tiny:4b", Here: true, Twins: true})
	reqs, _, _ := o.got()
	if len(reqs) != 4 || m.Content != is || m.Twins == nil || m.Twins.First != was || len(m.Twins.Turns[0].Finds) != 2 || m.Twins.Turns[0].Out != 1 || m.Twins.Turns[0].Fixed != "He put it right." {
		t.Fatalf("%d requests, %s", len(reqs), mustJSON(m))
	}
	if q := lastOf(reqs[1]); !strings.Contains(q, "Someone asked for this:\n\n\"\"\"\n"+ask) || !strings.Contains(q, "The answer:\n```\n**Morning.**") || !strings.Contains(q, "[Chimera: on the person's computer it's ") {
		t.Errorf("what Remus was asked:\n%s", q)
	}
	if q := lastOf(reqs[2]); !strings.Contains(q, "give your whole answer again") || strings.Contains(q, "FIND") {
		t.Errorf("what Romulus was told:\n%s", q)
	}
	// He's sure it's right: it stays, and that's the end of it.
	o.next(toolsSay(was), toolsSay(finds), toolsSay("NOTHING."))
	_, m = send(chatReq{Message: ask, Model: "tiny:4b", Here: true, Twins: true})
	if reqs, _, _ := o.got(); len(reqs) != 3 || m.Content != was || m.Twins.Over != "kept" || m.Twins.First != "" || m.Twins.Turns[0].Not != "Romulus looked at it and left it as it is." {
		t.Errorf("a find he doesn't agree with: %d requests, %s", len(reqs), mustJSON(m.Twins))
	}
}

// Whatever goes wrong on the way, the reply stays as it was, and it's said what happened.
func TestWhenRemusOrRomulusCant(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	cut := toolsReply{lines: []map[string]any{{"message": map[string]any{"role": "assistant", "content": "I would <<<<<<< FIND"}, "done": false}, endLineOf("length", 100, 6144)}}
	for _, c := range []struct {
		name            string
		then            []toolsReply
		over, why, note string
	}{
		{"he can't be read", []toolsReply{toolsSay("It all looks fine to me!"), toolsSay("As I said, it's fine.")}, "unread", "his answer couldn't be read", ""},
		{"his model fails", []toolsReply{{status: 500, err: "model runner has unexpectedly stopped"}}, "unread", "model runner has unexpectedly stopped", ""},
		{"he says nothing", []toolsReply{thinksThenSays("Hm.", "")}, "unread", "he gave no answer", ""},
		{"the changes don't fit", []toolsReply{toolsSay(twinFinding), toolsSay("<<<<<<< FIND\nreturn total / count;\n=======\nreturn 0;\n>>>>>>> END")}, "kept", "", "Romulus's changes didn't fit the work, so it stays as it was."},
		{"no room for them", []toolsReply{toolsSay(twinFinding), cut, cut}, "kept", "", "Romulus ran out of room before he was done, so it stays as it was."},
		{"Romulus's model fails", []toolsReply{toolsSay(twinFinding), {status: 500, err: "model runner has unexpectedly stopped"}}, "kept", "", "Romulus couldn't: "},
	} {
		o.next(append([]toolsReply{toolsSay(twinAverage)}, c.then...)...)
		_, m := send(chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Twins: true})
		w := m.Twins
		if w == nil || m.Content != twinAverage || m.Status != "" || m.Error != "" || w.Over != c.over || !strings.Contains(w.Why, c.why) || (w.Why == "") != (c.why == "") || w.First != "" {
			t.Errorf("%s: %s", c.name, mustJSON(m))
		} else if c.note != "" && !strings.HasPrefix(w.Turns[len(w.Turns)-1].Not, c.note) {
			t.Errorf("%s: %s", c.name, mustJSON(w.Turns))
		}
	}
	// With no room left for his edits he's asked for them alone, from what he had worked out.
	o.next(toolsSay(twinAverage), toolsSay(twinFinding), cut, toolsSay(twinMending), toolsSay("[]"))
	_, m := send(chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Twins: true})
	reqs, _, _ := o.got()
	if len(reqs) != 5 || m.Content != twinMendedAverage || m.Twins.Over != "clean" || !strings.HasSuffix(lastOf(reqs[3]), twinOnlyEdits+"```\nI would <<<<<<< FIND\n```") || reqs[3]["options"].(map[string]any)["num_predict"] != float64(twinRoom/2) {
		t.Errorf("asked for them alone: %d requests, %s\n%s", len(reqs), mustJSON(m.Twins), lastOf(reqs[min(3, len(reqs)-1)]))
	}
}

// manySentences is a long text of one sentence, with its number each time: a model that says the very same thing over and
// over is stopped (job_circles.go).
func manySentences(s string, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "%d. %s", i, s)
	}
	return b.String()
}

// A reply longer than the model can take at once isn't read half: it's said why.
func TestWorkTooLongForItsWindow(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	long := manySentences("The first train leaves at nine and the ride takes two hours, so it's there at eleven. ", 300)
	o.next(toolsSay(long), toolsSay("[]"))
	_, m := send(chatReq{Message: "Tell me about trains", Model: "small:8k", Here: true, Twins: true})
	if reqs, _, _ := o.got(); len(reqs) != 1 || m.Twins == nil || m.Twins.Over != "unread" || m.Twins.Why != "it's too long for small:8k's window" {
		t.Errorf("%d requests: %s", len(reqs), mustJSON(m.Twins))
	}
}

// Remus thinks until his room is up: he's asked once more, with that thinking and none of his own.
func TestRemusAnswersFromHisThinking(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	thought := strings.Repeat("The sum is over the length, and the length can be nothing. ", 60)
	long := toolsReply{lines: []map[string]any{{"message": map[string]any{"role": "assistant", "content": "", "thinking": thought}, "done": false}, endLineOf("length", 100, 10240)}}
	o.next(toolsSay(twinAverage), long, toolsSay(twinFinding), toolsSay(twinMending), toolsSay("[]"))
	_, m := send(chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Twins: true})
	reqs, _, _ := o.got()
	if len(reqs) != 5 || m.Content != twinMendedAverage || reqs[1]["think"] != "low" || reqs[2]["think"] != false || !strings.Contains(lastOf(reqs[2]), "the length can be nothing") {
		t.Fatalf("%d requests: %s", len(reqs), mustJSON(m.Twins))
	}
	// Or until his time is.
	was := twinThinkTime
	twinThinkTime = 50 * time.Millisecond
	defer func() { twinThinkTime = was }()
	slow := toolsReply{wait: 40 * time.Millisecond}
	for i := 0; i < 400; i++ {
		slow.lines = append(slow.lines, map[string]any{"message": map[string]any{"role": "assistant", "content": "", "thinking": thought}, "done": false})
	}
	o.next(toolsSay(twinAverage), slow, toolsSay("[]"))
	t0 := time.Now()
	_, m = send(chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Twins: true})
	if reqs, _, _ = o.got(); len(reqs) != 3 || m.Twins == nil || m.Twins.Over != "clean" || time.Since(t0) > 8*time.Second {
		t.Errorf("thinking on and on: %d requests in %v, %s", len(reqs), time.Since(t0), mustJSON(m.Twins))
	}
}

// Stop while they're at it: the reply is there and stays, as the newest version that's whole.
func TestStoppingTheTwo(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	hold := toolsSay(twinFinding)
	hold.wait = 20 * time.Second
	hold.lines = append([]map[string]any{{"message": map[string]any{"role": "assistant", "content": "["}, "done": false}}, hold.lines...)
	for _, c := range []struct {
		doing string
		then  []toolsReply
	}{{"reads", []toolsReply{hold}}, {"fixes", []toolsReply{toolsSay(twinFinding), hold}}} {
		o.next(append([]toolsReply{toolsSay(twinAverage)}, c.then...)...)
		gen, err := a.gens.Start(chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Twins: true})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, c.doing, func() bool {
			gen.mu.Lock()
			defer gen.mu.Unlock()
			return gen.twins != nil && gen.twins.Doing == c.doing
		})
		t0 := time.Now()
		if err := a.gens.Cancel(gen.id); err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		if m := s.Messages[1]; time.Since(t0) > 5*time.Second || m.Content != twinAverage || m.Status != "" || m.Twins == nil || m.Twins.Over != "stopped" || m.Twins.Doing != "" {
			t.Errorf("stopped while he %s: in %v, %s", c.doing, time.Since(t0), mustJSON(m))
		}
	}
}

// A page is run first. What breaks goes back to Romulus without Remus having read it, a change that breaks what
// worked is taken back, and the same fault twice ends it.
func TestAPageThatBreaksIsPutRightFirst(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	filler := "<script>\n" + strings.Repeat("function nothing() { return 0; } // it only makes the page one to test\n", 18) + "</script>\n</body>"
	works := strings.Replace(testSkillPage, "</body>", filler, 1)
	breaks := strings.Replace(brokenTestPage(), "</body>", filler, 1)
	reply := func(page string) string { return "Here's your game.\n\n```html\n" + page + "\n```" }
	edit := func(say, was, is string) string {
		return say + "\n\n<<<<<<< FIND\n" + was + "\n=======\n" + is + "\n>>>>>>> END"
	}
	wasLine, isLine := `if (e.code === "ArrowRight") train.move(dx);`, `if (e.code === "Space") window.started = true;`
	if !strings.Contains(breaks, wasLine) || !strings.Contains(works, isLine) || !strings.Contains(works, filler) {
		t.Fatal("the test's pages aren't what it takes them for")
	}
	o.next(toolsSay(reply(breaks)), toolsSay(edit("The train is there now.", wasLine, isLine)), toolsSay(noChecks), toolsSay(noChecks), toolsSay("[]"))
	_, m := send(chatReq{Message: "make a racing game", Model: "eyes:12b", Here: true, Twins: true})
	reqs, _, _ := o.got()
	w := m.Twins
	if len(reqs) != 5 || m.Content != reply(works) || w == nil || len(w.Turns) != 2 || w.Turns[0].By != "run" || !strings.Contains(w.Turns[0].Finds[0].Wrong, "train is not defined") ||
		w.Turns[0].Fixed != "The train is there now." || w.Over != "clean" || m.PageCheck == nil || !m.PageCheck.OK || w.Check == nil || w.Check.OK {
		t.Fatalf("%d requests: %s", len(reqs), mustJSON(w))
	}
	if q := lastOf(reqs[1]); !strings.Contains(q, "Chimera opened your page in a hidden browser") || !strings.Contains(q, "train is not defined") {
		t.Errorf("what Romulus was told of the run:\n%s", q)
	}
	if q := lastOf(reqs[4]); !strings.Contains(q, "all of a page's own code") || !strings.Contains(q, isLine) || !strings.Contains(q, "nothing went wrong.") {
		t.Errorf("what Remus was asked:\n%s", q)
	}
	// It runs, and his change for a find of Remus's breaks it, three times the same.
	find, _ := json.Marshal([]map[string]string{{"code": isLine, "happens": "Only Space starts it", "fix": "start it with an arrow key too"}})
	o.next(toolsSay(reply(works)), toolsSay(noChecks), toolsSay(noChecks), toolsSay(string(find)), toolsSay(edit("An arrow key starts it too.", isLine, wasLine)), toolsSay(edit("Now it does.", "// it only makes the page one to test\nfunction nothing", "//\nfunction nothing")),
		toolsSay(edit("Now.", "//\nfunction nothing", "// again\nfunction nothing")))
	_, m = send(chatReq{Message: "make a racing game", Model: "eyes:12b", Here: true, Twins: true})
	w = m.Twins
	if reqs, _, _ = o.got(); m.Content != reply(works) || !w.Back || w.Over != "broken" || w.First != "" || m.PageCheck == nil || !m.PageCheck.OK {
		t.Errorf("a change that broke it: %d requests, %s", len(reqs), mustJSON(w))
	}
}

// Two computers: Remus is the other one's model, asked in a job of its own that says whose it is; the model here isn't
// asked to read. Offline it stays here, as it does when the other's model is a small one, doesn't think or is at work.
func TestRemusSitsOnTheOtherComputer(t *testing.T) {
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	a.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.Owner = "http://127.0.0.1:1", "tok", "Studio", "Sam"
	})
	reader := ModelInfo{Name: "good:14b", ParamsB: 14, CtxMax: 65536, Caps: []string{"completion", "thinking"}, ThinkLevels: []string{"off", "low", "high"}}
	other := pc("b", "FX2", reader)
	other.Owner = "Sam"
	var mu sync.Mutex
	var there []submitReq
	wasRun, wasLend := askRunPrompt, jobLenders
	defer func() { askRunPrompt, jobLenders = wasRun, wasLend }()
	jobLenders = func(*App) []DeviceView { mu.Lock(); defer mu.Unlock(); return []DeviceView{other} }
	askRunPrompt = func(_ *App, _ context.Context, r submitReq, emit func(genEvent)) genEvent {
		mu.Lock()
		defer mu.Unlock()
		there = append(there, r)
		said := map[bool]string{true: "[]", false: twinFinding}[strings.Contains(r.Messages[0].Content, "These were found before")]
		emit(genEvent{Type: "delta", Content: said})
		return genEvent{Type: "done", Tokens: 9}
	}
	say := []toolsReply{toolsSay(twinAverage), toolsSay(twinMending), toolsSay("[]")}
	o.next(say...)
	_, m := send(chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Twins: true})
	reqs, _, _ := o.got()
	if len(reqs) != 2 || len(there) != 2 || m.Content != twinMendedAverage || m.Twins.Remus != (twinWho{Model: "good:14b", Device: "FX2"}) || m.Twins.Romulus != (twinWho{Model: "eyes:12b"}) {
		t.Fatalf("%d requests here and %d there: %s", len(reqs), len(there), mustJSON(m.Twins))
	}
	if r := there[0]; r.Target != "b" || !r.NotHere || r.Model != "good:14b" || r.Think != "low" || r.Purpose != "A reply on Studio, read through by Remus" || !r.NoShift || len(r.Messages) != 1 || r.NeedCtx < 10000 {
		t.Errorf("what the other computer was given: %+v", r)
	}
	small, plain, busy, elsewhere, tight, theirs := other, other, other, other, other, other
	theirs.Owner = "Kim"
	small.Models = []ModelInfo{{Name: "tiny:3b", ParamsB: 3, CtxMax: 65536, Caps: reader.Caps}}
	plain.Models = []ModelInfo{{Name: "good:14b", ParamsB: 14, CtxMax: 65536, Caps: []string{"completion"}}}
	busy.Busy, busy.Slots, elsewhere.Elsewhere = 1, 1, 80
	tight.Models = []ModelInfo{{Name: "good:14b", ParamsB: 14, CtxMax: 8192, Caps: reader.Caps}}
	for _, c := range []struct {
		name    string
		d       DeviceView
		offline bool
	}{{"offline", other, true}, {"somebody else's in an open network", theirs, false}, {"a small model", small, false}, {"one that doesn't think", plain, false}, {"at work", busy, false}, {"busy with something else", elsewhere, false}, {"too small a window", tight, false}} {
		mu.Lock()
		other, there = c.d, nil
		mu.Unlock()
		a.updateConfig(func(k *Config) { k.AutoJoin = c.d.Owner == "Kim" })
		o.next(toolsSay(twinAverage), toolsSay("[]"))
		_, m := send(chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Twins: true, Offline: c.offline})
		if reqs, _, _ := o.got(); len(there) != 0 || len(reqs) != 2 || m.Twins.Remus.Device != "" {
			t.Errorf("%s: %d there, %s", c.name, len(there), mustJSON(m.Twins))
		}
	}
}

// While a reply is written on the other computer with another model, Remus waits there for his turn. The reply he's to read is
// finished, and must not wait with him for as long as that takes. When both computers have one that the other reads, and each holds
// its own model till then, they would wait for each other for good.
func TestRemusElsewhereIsntWaitedForWithoutEnd(t *testing.T) {
	most := queueMost
	t.Cleanup(func() { queueMost = most })
	o, studio := newLineOllama(t)
	queueMost = 15 * queueLook
	_, laptop := lineNet(t, studio, "")
	defer o.hold("Tell me a story.")()
	o.chats(t, studio, "big:q4", "Tell me a story.")
	o.written(t, "Tell me a story.")
	ctx, stop := context.WithTimeout(context.Background(), 30*queueMost)
	defer stop()
	tw := &twins{began: time.Now(), show: func(TwinWork) {}, say: func(string) {}}
	_, over, why := tw.remusReads(ctx, twinPiece{text: "An answer that's finished."}, laptop.askOn(DeviceView{ID: "studio", Name: "Studio"}, ModelInfo{Name: "big:q8"}, "A reply on Laptop, read through by Remus"))
	if over != "unread" || why != "Studio has been busy with replies of its own for too long" {
		t.Errorf("the finished reply waited for him till it was %q: %q", over, why)
	}
}

// The other computer wrote the reply: Romulus's changes are made there too, and Remus is a model of this one.
func TestRemusSitsHereWhenAnotherComputerWroteIt(t *testing.T) {
	o, mine := newToolsOllama(t), newToolsOllama(t)
	hub := helperTestHub(t)
	hubSrv := httptest.NewServer(hub.routes())
	defer hubSrv.Close()
	me, _ := toolsApp(t, mine)
	me.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-a", "Laptop", "Sam" })
	lend := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	lend.sysMu.Lock()
	lend.sys = SysInfo{OS: "macOS", OSVersion: "26.2", Chip: "Apple M4 Max", RAMGB: 64, Cores: 16}
	lend.sysMu.Unlock()
	lend.ollama.check()
	lend.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-w", "FX4", "Sam" })
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Laptop", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "FX4", Owner: "Sam", Token: "tok-w", lastSeen: time.Now()}
	hub.tokens["tok-a"], hub.tokens["tok-w"] = "a", "w"
	hub.mu.Unlock()
	go lend.node.membershipLoop()
	t.Cleanup(func() { lend.quitOnce.Do(func() { close(lend.quit) }) })
	if err := lend.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer lend.node.Disconnect("now")
	go me.node.membershipLoop()
	t.Cleanup(func() { me.quitOnce.Do(func() { close(me.quit) }) })
	waitFor(t, "the other computer's model", func() bool {
		return slices.ContainsFunc(me.node.devices(), func(d DeviceView) bool { return d.ID == "w" && len(d.Models) > 0 })
	})
	o.next(toolsSay(twinAverage), toolsSay(twinMending))
	mine.next(toolsSay(twinFinding), toolsSay("[]"))
	gen, err := me.gens.Start(chatReq{Message: twinAsk, Model: "eyes:12b", Target: "w", Twins: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, me, gen)
	s, _ := me.sessions.Get(gen.sessionID)
	m := s.Messages[1]
	theirs, _, _ := o.got()
	ours, _, _ := mine.got()
	if len(theirs) != 2 || len(ours) != 2 || m.Content != twinMendedAverage || m.Twins == nil || m.Twins.Romulus != (twinWho{"eyes:12b", "FX4"}) || m.Twins.Remus != (twinWho{Model: "eyes:12b"}) {
		t.Fatalf("%d requests there, %d here: %s", len(theirs), len(ours), mustJSON(m))
	}
	if m.Device != "FX4" || m.Local {
		t.Errorf("the reply says who wrote it: %q", m.Device)
	}
}

// A model with its tools: Remus reads the files it wrote, it puts them right with its tools as its reply goes on, and
// only its newest answer is the reply. What it's sent only grows, so it reads nothing again.
func TestRemusReadsWhatAModelWithToolsWrote(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	folder := chatFolderWith(t, map[string]string{"old.js": strings.Repeat("// here before\n", 40)})
	js := twinAverage[strings.Index(twinAverage, "// the"):strings.Index(twinAverage, "\n```\n")] + strings.Repeat("\n// more of it, so that it's one to test", 20) + "\n"
	write, _ := json.Marshal(map[string]string{"path": "average.js", "content": js})
	change, _ := json.Marshal(map[string]string{"path": "average.js", "old_string": "return sum / list.length;", "new_string": "return list.length ? sum / list.length : 0;"})
	o.next(callsTool("write_file", string(write)), toolsSay("I've written `average.js`."), toolsSay(twinFinding), callsTool("edit_file", string(change)), toolsSay("`average.js` reports the average; an empty list gives 0."), toolsSay("[]"))
	sess, m := send(chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Folder: folder, ToolsOn: true, Twins: true})
	reqs, _, left := o.got()
	if len(reqs) != 6 || left != 0 {
		t.Fatalf("%d requests, %d answers left: %s", len(reqs), left, mustJSON(m))
	}
	for i, r := range reqs {
		if r["model"] != "eyes:12b" || ctxOf(r) != ctxOf(reqs[0]) {
			t.Errorf("request %d would load the model again: %v, window %v", i+1, r["model"], ctxOf(r))
		}
	}
	if q := lastOf(reqs[2]); len(msgsOf(reqs[2])) != 1 || reqs[2]["tools"] != nil || !strings.Contains(q, "The file `average.js`:") || strings.Contains(q, "old.js") || !strings.Contains(q, "had tools") {
		t.Errorf("what Remus was asked:\n%s", q)
	}
	own := []int{0, 1, 3, 4}
	for i := 1; i < len(own); i++ {
		was, is := msgsOf(reqs[own[i-1]]), msgsOf(reqs[own[i]])
		if len(is) <= len(was) || mustJSON(is[:len(was)]) != mustJSON(was) {
			t.Errorf("request %d doesn't begin as the one before it did", own[i]+1)
		}
	}
	line := lastOf(reqs[3])
	if !strings.HasPrefix(line, twinLineMark+"Remus has gone over it.") || !strings.Contains(line, "line 7 of average.js, `return sum / list.length;`") || !strings.Contains(line, "with your tools") {
		t.Errorf("what Romulus was told:\n%s", line)
	}
	if is := msgsOf(reqs[3]); is[len(is)-2]["role"] != "assistant" || is[len(is)-2]["content"] != "I've written `average.js`." {
		t.Errorf("Romulus isn't shown the answer it's about: %s", mustJSON(is[len(is)-2]))
	}
	now, _ := os.ReadFile(filepath.Join(folder, "average.js"))
	w := m.Twins
	if !strings.Contains(string(now), "list.length ?") || m.Content != "`average.js` reports the average; an empty list gives 0." || len(m.Rounds) != 3 || m.Rounds[1].PickUp != line || m.Rounds[1].Text != "I've written `average.js`." ||
		w == nil || w.Over != "clean" || len(w.Turns) != 2 || w.Turns[0].Fixed != "He changed average.js." || w.Romulus.Model != "eyes:12b" || w.First != "" {
		t.Fatalf("the reply: %s", mustJSON(m))
	}
	// The next message has all of it as it was sent.
	last := msgsOf(reqs[4])
	o.next(toolsSay("Yes."))
	send(chatReq{SessionID: sess.ID, Message: "And with one number?", Model: "eyes:12b", Here: true})
	reqs, _, _ = o.got()
	if is := msgsOf(reqs[0]); len(is) < len(last)+2 || mustJSON(is[:len(last)]) != mustJSON(last) {
		t.Errorf("the next turn doesn't begin as this reply's last request did")
	}
	// It looks and leaves it: one more answer, and that's the end.
	o.next(callsTool("write_file", string(write)), toolsSay("Done."), toolsSay(twinFinding), toolsSay("Done: an empty list is said to be NaN on purpose."))
	_, m = send(chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true, Twins: true})
	if reqs, _, _ = o.got(); len(reqs) != 4 || m.Twins.Over != "kept" || m.Twins.Turns[0].Not == "" || !strings.HasPrefix(m.Content, "Done: an empty") {
		t.Errorf("a find it doesn't agree with: %d requests, %s", len(reqs), mustJSON(m.Twins))
	}
	// Only words, and few: nobody reads them. Without the switch nobody reads anything.
	o.next(toolsSay("It's Paris."), toolsSay("[]"))
	_, m = send(chatReq{Message: "What's the capital?", Model: "eyes:12b", Here: true, ToolsOn: true, Twins: true})
	if reqs, _, _ = o.got(); len(reqs) != 1 || m.Twins != nil {
		t.Errorf("a short answer: %d requests", len(reqs))
	}
	o.next(callsTool("write_file", string(write)), toolsSay("Done."), toolsSay("[]"))
	_, m = send(chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true})
	if reqs, _, _ = o.got(); len(reqs) != 2 || m.Twins != nil {
		t.Errorf("with the switch off: %d requests", len(reqs))
	}
}

// An engine's chat has them too, on the engine's own server, with tools and without.
func TestAnEngineReadsItsOwnReply(t *testing.T) {
	for _, tools := range []bool{true, false} {
		anEngineReadsItsOwnReply(t, tools)
	}
}

func anEngineReadsItsOwnReply(t *testing.T, tools bool) {
	a, logPath := engineApp(t, func(s *EngineSpec) { s.Tools = &tools })
	words := strings.Repeat("The boat leaves at nine and takes two hours, so you're there at ten. ", 16)
	gen, err := a.gens.Start(chatReq{Message: "echo aloud " + words, Model: "engine:fake", Thinking: "high", Folder: t.TempDir(), Twins: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	m := s.Messages[1]
	reqs := requestsIn(t, logPath)
	if len(reqs) != 4 || m.Twins == nil || m.Content != "You're there at eleven." || len(m.Rounds) != 1 || !strings.HasPrefix(m.Rounds[0].PickUp, twinLineMark) || m.Twins.Turns[0].Fixed != "He wrote his answer anew." || m.Twins.Over != "clean" {
		t.Fatalf("%d requests: %s", len(reqs), mustJSON(m))
	}
	if r := reqs[1]; r["tools"] != nil || r["reasoning_effort"] != "low" || len(msgsOf(r)) != 1 || r["max_tokens"].(float64) > twinThinks+twinSays || strings.Contains(lastOf(r), "had tools") { // (it used none)
		t.Errorf("what Remus was asked: %s", mustJSON(r))
	}
	if q := lastOf(reqs[2]); !strings.Contains(q, "give your whole answer again") || strings.Contains(q, "with your tools") {
		t.Errorf("what Romulus was told: %s", q)
	}
	// His answer is there, before what was found in it.
	is := msgsOf(reqs[2])
	his := is[len(is)-2]
	if thought, _ := his["reasoning_content"].(string); his["role"] != "assistant" || his["content"] != m.Rounds[0].Text || !strings.Contains(m.Rounds[0].Text, "you're there at ten") || m.Rounds[0].Thinking == "" || thought != map[bool]string{true: m.Rounds[0].Thinking}[tools] {
		t.Errorf("tools %v: Romulus isn't shown the answer it's about: %s", tools, mustJSON(his))
	}
}

// An answer that was gone over goes again with what was found in it, and counts; once room is short, not in a later
// turn: the answer after it stands.
func TestAnAnswerGoneOverGoesAgain(t *testing.T) {
	r := ToolRound{Text: strings.Repeat("The first answer. ", 40), Thinking: strings.Repeat("Hm. ", 40), PickUp: twinLine([]twinFind{{Quote: "first", Wrong: "second"}}, false)}
	if ms := roundMessages(r); len(ms) != 2 || ms[0]["content"] != r.Text || ms[0]["reasoning_content"] != r.Thinking || ms[1]["content"] != r.PickUp || roundTokens(r) != estimateTokens(r.Thinking+r.Text)+estimateTokens(r.PickUp) {
		t.Errorf("as it goes: %d tokens, %s", roundTokens(r), mustJSON(roundMessages(r)))
	}
	if ms := roundMessages(compactRound(r, false)); len(ms) != 2 || ms[0]["content"] != r.Text || ms[0]["reasoning_content"] != nil {
		t.Errorf("room made in the same reply: %s", mustJSON(ms))
	}
	if small := compactRound(r, true); len(roundMessages(small)) != 1 || roundMessages(small)[0]["content"] != r.PickUp || roundTokens(small) != estimateTokens(r.PickUp) {
		t.Errorf("room made in a later one: %s", mustJSON(roundMessages(small)))
	}
	if other := (ToolRound{Text: "Half an answer", Thinking: "Hm.", PickUp: pickUpLine("so far")}); len(roundMessages(other)) != 1 || roundTokens(other) != estimateTokens(other.PickUp) {
		t.Errorf("another line to go on from: %s", mustJSON(roundMessages(other)))
	}
}

// What a reply holds that's worth reading, and what of a folder.
func TestWhatRemusIsGiven(t *testing.T) {
	script := "<script>\n" + strings.Repeat("step(1);\n", 200) + "</script>"
	page := "<!doctype html><html><head><title>T</title></head><body><h1>Boats</h1>" + script + "</body></html>"
	if p := twinPieceOf("Here:\n\n```html\n" + page + "\n```"); !p.page || len(p.files) != 1 || p.text != "" {
		t.Errorf("a page with a script: %+v", p)
	}
	if p := twinPieceOf("```html\n" + strings.Replace(page, script, strings.Repeat("<p>Words.</p>\n", 30), 1) + "\n```"); p.page || !p.site || !strings.Contains(p.text, "<h1>Boats") {
		t.Errorf("a page of words: %+v", p)
	}
	if p := twinPieceOf("```html\n" + strings.Replace(page, "step(1);", strings.Repeat("a", 600), 200) + "\n```"); !p.empty() {
		t.Errorf("one that's too long: %d characters", p.size())
	}
	if p := twinPieceOf("Here are two:\n\n![Heat (1995 film)](picture) **Heat**, long and cold.\n\n" + strings.Repeat("Watch it on a big screen, late. ", 40)); strings.Contains(p.text, "](picture)") || !strings.Contains(p.text, "**Heat**, long") {
		t.Errorf("a picture's place: %q", p.text)
	}
	py := "```python\n" + strings.Repeat("print(1)\n", 9) + "```\n"
	if p := twinPieceOf(py + "and\n" + py); len(p.files) != 2 || p.files[1].Name != "code 2" || p.page {
		t.Errorf("two scripts: %+v", p.files)
	}
	dir := chatFolderWith(t, map[string]string{"index.html": strings.Replace(page, script, `<script src="game.js"></script>`, 1), "game.js": strings.Repeat("step(1);\n", 200),
		"notes.md": strings.Repeat("The boat leaves at nine. ", 50), "data.json": "{}", "short.txt": "Hi."})
	if p := twinFolderPiece(dir, []string{"index.html", "game.js", "data.json"}); !p.page || len(p.files) != 2 || p.files[1].Name != "game.js" {
		t.Errorf("a page and its script: %+v", p.files)
	}
	if p := twinFolderPiece(dir, []string{"notes.md"}); p.empty() || !strings.HasPrefix(p.text, "# notes.md\n\nThe boat") {
		t.Errorf("words in a file: %+v", p)
	}
	if p := twinFolderPiece(dir, []string{"short.txt", "data.json", "gone.js"}); !p.empty() {
		t.Errorf("hardly anything: %+v", p)
	}
	call := func(name, args, file string) ToolCall {
		return ToolCall{Name: name, Args: json.RawMessage(args), File: file}
	}
	wrote, looked := call("write_file", `{"path":"index.html"}`, "index.html"), call("check_page", `{"path":"./index.html#top"}`, "")
	for _, c := range []struct {
		calls []ToolCall
		want  bool
	}{{[]ToolCall{wrote}, false}, {[]ToolCall{wrote, looked}, true}, {[]ToolCall{wrote, looked, wrote}, false}, {[]ToolCall{wrote, call("check_site", `{}`, "")}, true}, {[]ToolCall{wrote, call("check_page", `{"path":"other.html"}`, "")}, false}} {
		if got := checkedSince([]ToolRound{{Calls: c.calls}}, "index.html"); got != c.want {
			t.Errorf("%s: %v", mustJSON(c.calls), got)
		}
	}
}

// Romulus's answer goes into the reply in each form he may give it, and in no other.
func TestHowRomulussChangesGoIn(t *testing.T) {
	code := strings.TrimPrefix(twinAverage[strings.Index(twinAverage, "```js\n"):strings.Index(twinAverage, "\n```\n")], "```js\n")
	mended := strings.Replace(code, "return sum / list.length;", "return list.length ? sum / list.length : 0;", 1)
	page := "<!doctype html><html><body><h1>Boats</h1><p>Nine.</p></body></html>"
	for _, c := range []struct {
		name, was, answer, want, said string
		whole                         bool
	}{
		{"edits", twinAverage, twinMending, twinMendedAverage, "An empty list gives 0 now.", false},
		{"the code written out", twinAverage, "An empty list gives 0 now.\n```js\n" + mended + "\n```", twinMendedAverage, "An empty list gives 0 now.", false},
		{"a page's edits", "Here:\n\n```html\n" + page + "\n```\nEnjoy!", "Ten.\n<<<<<<< FIND\n<p>Nine.</p>\n=======\n<p>Ten.</p>\n>>>>>>> END", "Here:\n\n```html\n" + strings.Replace(page, "Nine", "Ten", 1) + "\n```\nEnjoy!", "Ten.", false},
		{"nothing", twinAverage, " NOTHING. ", "", "", false},
		{"only words", twinAverage, "You're right, an empty list gives NaN.", "", "You're right, an empty list gives NaN.", false},
		{"a small part of it", twinAverage, "Here:\n```js\nfunction average(list) {\n  a;\n  b;\n  c;\n  d;\n  e;\n}\n```", "", "Here:", false},
		{"words again", "It's at nine, and there at ten.", "It's at nine, and there at eleven.", "It's at nine, and there at eleven.", "", true},
		{"hardly any of them", strings.Repeat("It's at nine. ", 20), "At eleven.", "", "", true},
	} {
		got, said, ok := twinMended(c.was, c.answer, c.whole)
		if got != c.want || ok != (c.want != "") || said != c.said {
			t.Errorf("%s: %v, said %q, got\n%s", c.name, ok, said, got)
		}
	}
}

// What Remus says is read whatever's round it; what he quotes has to be there, and nothing is given twice.
func TestRemussFindsAreChecked(t *testing.T) {
	p := twinPiece{files: []codeFile{{"index.html", "<h1>Hi</h1>\n<script>\nlet speed = 1;\n</script>"}, {"game.js", "function step() {\n  hero.x += speed * dt;\n}\n"}}, page: true}
	answer := `I read it all. [{"code":"hero.x += speed  * dt;","happens":" He runs faster on a fast screen ","fix":"cap dt"},{"code":"let speed = 1;","happens":""},{"code":"let hero = null;","happens":"x"},{"code":"let speed = 1;","happens":"y"}] That's all.`
	finds, out, ok := twinFound(answer, p, "a game", []twinFind{{Quote: "let speed = 1;"}})
	if !ok || out != 1 || !reflect.DeepEqual(finds, []twinFind{{Quote: "hero.x += speed * dt;", Where: "line 2 of game.js", Wrong: "He runs faster on a fast screen", Fix: "cap dt"}}) {
		t.Errorf("%v, %d out: %+v", ok, out, finds)
	}
	many := "["
	for i := 0; i < 20; i++ {
		many += fmt.Sprintf(`{"code":"let speed = 1;","happens":"%d"},`, i)
	}
	if finds, _, ok = twinFound(strings.TrimSuffix(many, ",")+"]", p, "", nil); !ok || len(finds) != twinFinds {
		t.Errorf("%d finds at once", len(finds))
	}
	if _, _, ok = twinFound("Nothing is wrong with it.", p, "", nil); ok {
		t.Error("words were read as a list")
	}
}

// The switch comes with a message, and goes with the reply that follows once what a game needs was made.
func TestTheSwitchComesWithTheMessage(t *testing.T) {
	var r chatReq
	if err := json.Unmarshal([]byte(`{"message":"hi","twins":true}`), &r); err != nil || !r.Twins {
		t.Errorf("%v %+v", err, r)
	}
	src, _ := os.ReadFile("assets_reply.go")
	if !bytes.Contains(src, []byte("Twins: req.Twins")) {
		t.Error("a game's second reply isn't gone over")
	}
}

// He may find something each time: he reads twice and Romulus goes back to it twice, and that's the end of it. No turn
// begins once their time is up.
func TestTheTwoStopAtTheirLastTurn(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	other := `[{"code":"const by = 10 ** places;","happens":"With no places given it rounds to NaN","fix":"take 0"},{"code":"return sum / list.length;","happens":"again","fix":""}]`
	o.next(toolsSay(twinAverage), toolsSay(twinFinding), toolsSay(twinMending), toolsSay(other), toolsSay("Places are 0 when none are given.\n<<<<<<< FIND\nfunction round(n, places) {\n=======\nfunction round(n, places = 0) {\n>>>>>>> END"), toolsSay("never asked"))
	_, m := send(chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Twins: true})
	reqs, _, left := o.got()
	w := m.Twins
	if len(reqs) != 5 || left != 1 || w.Over != "turns" || len(w.Turns) != 2 || w.Turns[1].Fixed != "Places are 0 when none are given." || m.Content != strings.Replace(twinMendedAverage, "round(n, places) {", "round(n, places = 0) {", 1) {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(m))
	}
	if opts := reqs[2]["options"].(map[string]any); reqs[2]["think"] != false || opts["num_predict"] != float64(twinRoom) {
		t.Errorf("Romulus's room for a few edits: think %v, %v", reqs[2]["think"], opts)
	}
	if opts := reqs[1]["options"].(map[string]any); opts["num_predict"] != float64(twinThinks+twinSays) {
		t.Errorf("Remus's room: %v", opts)
	}
	was := twinTime
	twinTime = time.Nanosecond
	defer func() { twinTime = was }()
	o.next(toolsSay(twinAverage), toolsSay(twinFinding))
	_, m = send(chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Twins: true})
	if reqs, _, _ = o.got(); len(reqs) != 1 || m.Content != twinAverage || m.Twins.Over != "turns" {
		t.Errorf("their time is up: %d requests, %s", len(reqs), mustJSON(m.Twins))
	}
}

// A script is run here in its sandbox, as a long task's is. What fails goes back before Remus reads it; the same
// failure twice, or a new one every time, ends it.
func TestAScriptThatFailsIsPutRightFirst(t *testing.T) {
	py := findPython()
	if runtime.GOOS != "darwin" || !checkSandboxOK() || py == "" {
		t.Skip("needs macOS's sandbox and Python")
	}
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	a.updateConfig(func(c *Config) { c.CheckResults = true })
	a.tools.mu.Lock()
	if a.tools.ext == nil {
		a.tools.ext = map[string]ToolInfo{}
	}
	a.tools.ext["python"] = ToolInfo{ID: "python", Have: true, Path: py, Version: "Python 3.13"}
	a.tools.mu.Unlock()
	script := func(sum string) string {
		return "Here:\n\n```python\n# adds up a week\ndays = [3, 5, 8, 2, 9, 1, 4]\n\n" + strings.Repeat("def nothing():\n    return 0\n\n", 6) + "total = " + sum + "\nprint(\"In all\", total)\n```"
	}
	edit := func(was, is string) toolsReply {
		return toolsSay("Now it's " + is + ".\n\n<<<<<<< FIND\ntotal = " + was + "\n=======\ntotal = " + is + "\n>>>>>>> END")
	}
	o.next(toolsSay(script("sum(dayz)")), edit("sum(dayz)", "sum(days)"), toolsSay(noChecks), toolsSay(noChecks), toolsSay("[]"))
	_, m := send(chatReq{Message: "Write a Python script that adds up my week", Model: "eyes:12b", Here: true, Twins: true})
	reqs, _, _ := o.got()
	w := m.Twins
	if len(reqs) != 5 || m.Content != script("sum(days)") || w == nil || len(w.Turns) != 2 || w.Turns[0].By != "run" || !strings.Contains(w.Turns[0].Finds[0].Wrong, "dayz") || w.Turns[0].Finds[0].Where == "" || w.Over != "clean" {
		t.Fatalf("%d requests: %s", len(reqs), mustJSON(w))
	}
	if q := lastOf(reqs[1]); !strings.Contains(q, "NameError") || !strings.Contains(q, "only edits") || strings.Contains(q, "Remus") {
		t.Errorf("what Romulus was told of the run:\n%s", q)
	}
	// It runs the first time: that's said, and Remus reads it.
	o.next(toolsSay(script("sum(days)")), toolsSay(noChecks), toolsSay(noChecks), toolsSay("[]"))
	_, m = send(chatReq{Message: "Write a Python script that adds up my week", Model: "eyes:12b", Here: true, Twins: true})
	if w = m.Twins; len(w.Turns) != 2 || w.Turns[0].By != "run" || len(w.Turns[0].Finds) != 0 || w.Turns[1].By != "remus" || w.Over != "clean" {
		t.Errorf("one that runs: %s", mustJSON(w))
	}
	// A new failure every time: each go gets it further, so he has more of them than six, but not for ever. Two failures
	// by turns get it nowhere: six it is, and the reply says it still breaks.
	name := func(i int) string { return fmt.Sprintf("sum(a%d)", i) }
	for _, c := range []struct{ goes, names int }{{twinGoes, 100}, {twinMends + 1, 2}} {
		says := []toolsReply{toolsSay(script(name(0)))}
		for i := range c.goes {
			says = append(says, edit(name(i%c.names), name((i+1)%c.names)))
		}
		o.next(append(says, toolsSay("never asked"))...)
		_, m = send(chatReq{Message: "Write a Python script that adds up my week", Model: "eyes:12b", Here: true, Twins: true})
		if _, _, left := o.got(); left != 1 || m.Twins.Over != "broken" || len(m.Twins.Turns) != c.goes+1 || m.Content != script(name(c.goes%c.names)) {
			t.Errorf("%d goes, %d failures: %d left, %s", c.goes, c.names, left, mustJSON(m.Twins))
		}
	}
	// The same one again: he has one more go, and may think then. The third time that's it.
	other := func(was, is string) toolsReply {
		return toolsSay("Fixed.\n\n<<<<<<< FIND\nprint(\"" + was + "\", total)\n=======\nprint(\"" + is + "\", total)\n>>>>>>> END")
	}
	o.next(toolsSay(script("sum(dayz)")), other("In all", "In all:"), other("In all", "Altogether"), toolsSay("never asked"))
	_, m = send(chatReq{Message: "Write a Python script that adds up my week", Model: "eyes:12b", Here: true, Twins: true})
	reqs, _, left := o.got()
	if left != 1 || m.Twins.Over != "broken" || len(m.Twins.Turns) != 2 || !m.Twins.Turns[0].Undone || !m.Twins.Turns[1].Undone || m.Content != script("sum(dayz)") || m.Twins.First != "" {
		t.Errorf("the same failure again: %d left, %s", left, mustJSON(m.Twins))
	}
	if len(reqs) == 3 && (reqs[1]["think"] != false || reqs[2]["think"] == false || !strings.HasPrefix(lastOf(reqs[2]), twinAgain+" It has been taken out again")) {
		t.Errorf("thinking about his first and second go: %v, %v", reqs[1]["think"], reqs[2]["think"])
	}
	// Switched off in Settings, nothing is run.
	a.updateConfig(func(c *Config) { c.CheckResults = false })
	o.next(toolsSay(script("sum(dayz)")), toolsSay("[]"))
	_, m = send(chatReq{Message: "Write a Python script that adds up my week", Model: "eyes:12b", Here: true, Twins: true})
	if len(m.Twins.Turns) != 1 || m.Twins.Turns[0].By != "remus" {
		t.Errorf("with scripts not to be run here: %s", mustJSON(m.Twins))
	}
}

// Of a long chat only what was asked and the work go back to Romulus.
func TestALongChatDoesntGoWithTheWork(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	o.next(toolsSay("Right."))
	sess, _ := send(chatReq{Message: "Keep this in mind. " + strings.Repeat("The boat is blue and the house is white. ", 1200), Model: "eyes:12b", Here: true})
	o.next(toolsSay(twinAverage), toolsSay(twinFinding), toolsSay(twinMending), toolsSay("[]"))
	_, m := send(chatReq{SessionID: sess.ID, Message: twinAsk, Model: "eyes:12b", Here: true, Twins: true})
	reqs, _, _ := o.got()
	if len(reqs) != 4 || m.Content != twinMendedAverage {
		t.Fatalf("%d requests: %s", len(reqs), mustJSON(m.Twins))
	}
	msgs := msgsOf(reqs[2])
	if first, _ := msgs[0]["content"].(string); len(msgs) != 3 || msgs[0]["role"] != "user" || !strings.Contains(first, twinAsk) || len(first) > 60000 {
		t.Errorf("what went back to Romulus: %d messages", len(msgs))
	}
	if q := lastOf(reqs[1]); len(q) > codeAskedMost+4000 || !strings.Contains(q, twinAsk) {
		t.Errorf("what Remus was told of the chat: %d characters", len(q))
	}
}

// A change to the page a chat has: Remus reads the page with it, and later turns send the page as it is after
// Romulus's changes, not the edits it was first changed by.
func TestAChangedPageIsGoneOverToo(t *testing.T) {
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	page := "<!doctype html>\n<html>\n<head><title>Boats</title></head>\n<body>\n<h1>Boats</h1>\n<p id=\"when\">The boat leaves at nine and takes two hours.</p>\n" + strings.Repeat("<p>It's a fine boat, and the sea is calm.</p>\n", 20) + "<p id=\"there\">You're there at ten.</p>\n</body>\n</html>"
	o.next(toolsSay("Here it is.\n\n```html\n" + page + "\n```"))
	sess, _ := send(chatReq{Message: "Make a page about our boat trip", Model: "eyes:12b", Here: true})
	find := `[{"quote":"You're there at ten.","wrong":"Nine and two hours make eleven","fix":"You're there at eleven."}]`
	o.next(toolsSay("The title is bigger.\n\n<<<<<<< FIND\n<h1>Boats</h1>\n=======\n<h1 class=\"big\">Boats</h1>\n>>>>>>> END"), toolsSay(find),
		toolsSay("You're there at eleven now.\n\n<<<<<<< FIND\n<p id=\"there\">You're there at ten.</p>\n=======\n<p id=\"there\">You're there at eleven.</p>\n>>>>>>> END"), toolsSay("[]"))
	_, m := send(chatReq{SessionID: sess.ID, Message: "Make the title bigger", Model: "eyes:12b", Here: true, Edits: true, Twins: true})
	reqs, _, left := o.got()
	want := strings.NewReplacer("<h1>Boats</h1>", `<h1 class="big">Boats</h1>`, "there at ten", "there at eleven").Replace(page)
	if len(reqs) != 4 || left != 0 || !strings.Contains(m.Content, want) || m.Twins == nil || m.Twins.Over != "clean" || !strings.Contains(m.Twins.First, `class="big"`) || !strings.Contains(m.Twins.First, "there at ten") {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(m))
	}
	if q := lastOf(reqs[1]); !strings.Contains(q, `<h1 class="big">`) || !strings.Contains(q, "Make the title bigger") || !strings.Contains(q, "It's a web page") {
		t.Errorf("what Remus was asked:\n%s", q)
	}
	if m.Edits != "" {
		t.Errorf("the edits it was first changed by are kept for later turns: %q", m.Edits)
	}
	s, _ := a.sessions.Get(sess.ID)
	if now, ok := pageInReply(s.Messages[3].Content); !ok || now != want {
		t.Error("the page the next change goes into isn't the newest")
	}
}

// A page a model with tools wrote and didn't open itself is run by Chimera, in its folder; what breaks goes to it with
// its tools at hand. One it has opened since isn't run again.
func TestAPageWrittenWithToolsIsRunToo(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	filler := "<script>\n" + strings.Repeat("function nothing() { return 0; } // it only makes the page one to test\n", 18) + "</script>\n</body>"
	breaks := strings.Replace(brokenTestPage(), "</body>", filler, 1)
	wasLine, isLine := `if (e.code === "ArrowRight") train.move(dx);`, `if (e.code === "Space") window.started = true;`
	write, _ := json.Marshal(map[string]string{"path": "game.html", "content": breaks})
	change, _ := json.Marshal(map[string]string{"path": "game.html", "old_string": wasLine, "new_string": isLine})
	folder := chatFolderWith(t, nil)
	o.next(callsTool("write_file", string(write)), toolsSay("I've written `game.html`."), callsTool("edit_file", string(change)), toolsSay("`game.html` is there and runs."), toolsSay(noChecks), toolsSay(noChecks), toolsSay("[]"))
	_, m := send(chatReq{Message: "make a racing game", Model: "eyes:12b", Here: true, Folder: folder, ToolsOn: true, Twins: true})
	reqs, _, left := o.got()
	w := m.Twins
	if len(reqs) != 7 || left != 0 || w == nil || len(w.Turns) != 2 || w.Turns[0].By != "run" || !strings.Contains(w.Turns[0].Finds[0].Wrong, "train is not defined") || w.Turns[0].Fixed != "He changed game.html." || w.Over != "clean" ||
		m.Content != "`game.html` is there and runs." || !strings.HasPrefix(m.Rounds[1].PickUp, twinLineMark+"Chimera opened `game.html` in a hidden browser") {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(m))
	}
}

// Stop in a reply with tools: while Remus reads, the answer is all there and the reply is done; while Romulus is at
// it, the answer he had given stands. When his model fails there, it does too.
func TestStoppingTheTwoInAReplyWithTools(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	js := twinAverage[strings.Index(twinAverage, "// the"):strings.Index(twinAverage, "\n```\n")] + strings.Repeat("\n// more of it, so that it's one to test", 20) + "\n"
	write, _ := json.Marshal(map[string]string{"path": "average.js", "content": js})
	hold := toolsSay(twinFinding)
	hold.wait = 20 * time.Second
	hold.lines = append([]map[string]any{{"message": map[string]any{"role": "assistant", "content": "I'll "}, "done": false}}, hold.lines...)
	for _, c := range []struct {
		doing, status string
		stop          bool
		then          []toolsReply
	}{
		{"reads", "", true, []toolsReply{hold}},
		{"fixes", "cancelled", true, []toolsReply{toolsSay(twinFinding), hold}},
		{"fixes", "error", false, []toolsReply{toolsSay(twinFinding), {status: 500, err: "model runner has unexpectedly stopped"}}},
	} {
		o.next(append([]toolsReply{callsTool("write_file", string(write)), toolsSay("I've written `average.js`.")}, c.then...)...)
		gen, err := a.gens.Start(chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true, Twins: true})
		if err != nil {
			t.Fatal(err)
		}
		if c.stop {
			waitFor(t, c.doing, func() bool {
				content, _, _ := gen.Snapshot()
				gen.mu.Lock()
				defer gen.mu.Unlock()
				return gen.twins != nil && gen.twins.Doing == c.doing && (c.doing == "reads" || strings.HasPrefix(content, "I'll"))
			})
			if err := a.gens.Cancel(gen.id); err != nil {
				t.Fatal(err)
			}
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		m := s.Messages[1]
		if status := firstOf(m.Status, map[bool]string{true: "error"}[m.Error != ""]); m.Content != "I've written `average.js`." || status != c.status || m.Twins == nil || m.Twins.Over != "stopped" || m.Twins.Doing != "" {
			t.Errorf("%s, stopped %v: %s", c.doing, c.stop, mustJSON(m))
		}
		gen.mu.Lock()
		if gen.twins.Over != "stopped" || gen.twins.Doing != "" { // as the open window has it
			t.Errorf("%s, stopped %v: the window has %s", c.doing, c.stop, mustJSON(gen.twins))
		}
		gen.mu.Unlock()
	}
}

// What a message went with that its answer had to go by is Remus's to know too, and, for a short one, the answer
// before it.
func TestWhatRemusIsToldOfTheChat(t *testing.T) {
	s := &Session{Messages: []SessionMessage{
		{Role: "user", Content: "How long does the boat take?"}, {Role: "assistant", Content: "Two hours, with a stop."},
		{Role: "user", Content: "And back?", TimeLine: "[Chimera: it's Monday.]", DocsLine: "[1] The boat goes back at six.", Attached: []AttachedFile{{Path: "boat/f00.webp", Made: "turntable"}, {Path: "times.png"}, {Path: "map.png"}}},
		{Role: "assistant", GenID: "g", Content: "…"},
		{Role: "user", Content: "later"}}}
	asked, near := twinAsked(s, "g", true)
	if asked != "And back?" { // an answer in words is to the newest message
		t.Errorf("asked: %q", asked)
	}
	if !strings.Contains(near, "came with 2 files you aren't shown, times.png among them:") || !strings.Contains(near, "is what this answer is to):\nHow long does the boat take?") || strings.Contains(near, "later") {
		t.Errorf("near: %q", near)
	}
	if !strings.HasPrefix(near, "[Chimera: it's Monday.]") || !strings.Contains(near, "The answer was given this to go by:\n[1] The boat goes back at six.") || !strings.Contains(near, "The answer before this one, which the last request is about:\n```\nTwo hours, with a stop.\n```") {
		t.Errorf("near: %q", near)
	}
	asked, near = twinAsked(s, "g", false) // work is made over the whole chat
	if !strings.HasPrefix(asked, "How long does the boat take?") || !strings.HasSuffix(asked, "And back?") || !strings.HasPrefix(near, "[Chimera: it's Monday.]") || strings.Contains(near, "goes back at six") || strings.Contains(near, "Two hours") {
		t.Errorf("of code: %q, %q", asked, near)
	}
	// The names of the skills they called say nothing of what was asked; a path that looks like one stays.
	s.Messages[0] = SessionMessage{Role: "user", Content: "/platformer a boat /signal game\nwith a stop at /signal/x, please", Skills: []string{"platformer"}, Style: "signal"}
	if asked, _ = twinAsked(s, "g", false); asked != "a boat game\nwith a stop at /signal/x, please\nAnd back?" {
		t.Errorf("with skills called: %q", asked)
	}
	s.Messages[2].Content = strings.Repeat("And how long does it take back? ", 20)
	if _, near = twinAsked(s, "g", true); strings.Contains(near, "The answer before") {
		t.Errorf("a long message says itself what it's about: %q", near)
	}
}

// Of the other computers' models that are up to it he's the quickest, never the one that wrote it; and of this one's,
// one that fits with room.
func TestWhichModelRemusIs(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	think := []string{"completion", "thinking"}
	slow, quick := pc("b", "FX2", ModelInfo{Name: "slow:14b", ParamsB: 14, CtxMax: 65536, Caps: think, TokS: 12}), pc("c", "FX4", ModelInfo{Name: "quick:14b", ParamsB: 14, CtxMax: 65536, Caps: think, TokS: 60})
	slow.Owner, quick.Owner = "Sam", "Kim"
	was := jobLenders
	defer func() { jobLenders = was }()
	jobLenders = func(*App) []DeviceView { return []DeviceView{slow, quick} }
	if _, _, ok := a.remusElsewhere(false, "", 14, 9000); ok {
		t.Error("in no network, he's nowhere else")
	}
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.Owner = "http://127.0.0.1:1", "tok", "Sam" })
	for _, c := range []struct {
		name    string
		private bool
		wrote   string
		size    float64
		need    int
		want    string
	}{{"the quickest", false, "", 14, 9000, "FX4"}, {"only my computers", true, "", 14, 9000, "FX2"}, {"not the one that wrote it", false, "c", 14, 9000, "FX2"},
		{"neither, beside a big one", false, "", 70, 9000, ""}, {"no window that big", false, "", 14, 70000, ""}} {
		if d, _, ok := a.remusElsewhere(c.private, c.wrote, c.size, c.need); d.Name != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q", c.name, d.Name)
		}
	}
	if m, ok := a.remusHere(14, 9000); !ok || m.Name != "eyes:12b" {
		t.Errorf("of this computer's: %q", m.Name)
	}
	if m, ok := a.remusHere(70, 9000); ok {
		t.Errorf("beside a big one: %q", m.Name)
	}
	if m, ok := a.remusHere(14, 500000); ok {
		t.Errorf("no window that big: %q", m.Name)
	}
	tight := 0.0
	for gb := 40.0; gb > 8 && tight == 0; gb-- { // a Mac on which it only just fits
		a.sysMu.Lock()
		a.sys.RAMGB = gb
		a.sysMu.Unlock()
		if slices.ContainsFunc(a.annotate(a.ollama.Offered()), func(m ModelInfo) bool { return m.Name == "eyes:12b" && m.Fits == "tight" }) {
			tight = gb
		}
	}
	if m, ok := a.remusHere(14, 9000); ok || tight == 0 {
		t.Errorf("hardly any memory for it, at %v GB: %q", tight, m.Name)
	}
}

// Chimera runs a page only when the model hasn't opened it since it last wrote to it; and no turn begins when the
// window has no room left for one.
func TestWhenTheTwoLeaveAPageAlone(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	was := twinPlay
	defer func() { twinPlay = was }()
	played := 0
	twinPlay = func(context.Context, string, string, bool) PageCheck { played++; return PageCheck{OK: true} }
	page := "<!doctype html><html><body><h1>Boats</h1><script>\n" + strings.Repeat("step(1);\n", 200) + "</script></body></html>"
	dir := chatFolderWith(t, map[string]string{"game.html": page})
	wrote, looked := ToolCall{Name: "write_file", Args: json.RawMessage(`{"path":"game.html"}`), File: "game.html"}, ToolCall{Name: "check_page", Args: json.RawMessage(`{"path":"game.html"}`)}
	finds := func(context.Context, string, twinWay, int, func(genEvent)) (int, string, string) { return 0, "", "" }
	find := func(_ context.Context, _ string, _ twinWay, _ int, emit func(genEvent)) (int, string, string) {
		emit(genEvent{Type: "delta", Content: `[{"code":"<h1>Boats</h1>","happens":"It says nothing of when","fix":""}]`})
		return 5, "stop", ""
	}
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	begin := func() (*generation, func(context.Context, string, []ToolRound, string, int, twinOnce) string) {
		gen := &generation{id: randomID(6), sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
		return gen, a.gens.twinRounds(gen, chatReq{Model: "eyes:12b", Here: true, Twins: true})
	}
	for _, c := range []struct {
		calls []ToolCall
		want  int
	}{{[]ToolCall{wrote}, 1}, {[]ToolCall{wrote, looked}, 0}, {[]ToolCall{wrote, looked, wrote}, 1}} {
		played = 0
		if _, twin := begin(); twin(context.Background(), dir, []ToolRound{{Calls: c.calls}}, "Done.", 60000, find) == "" || played != c.want {
			t.Errorf("%d calls: run %d times", len(c.calls), played)
		}
	}
	gen, twin := begin()
	if line := twin(context.Background(), dir, []ToolRound{{Calls: []ToolCall{wrote}}}, "Done.", twinRoom, finds); line != "" || gen.twins != nil {
		t.Errorf("with no room for a turn: %q", line)
	}
	gen, twin = begin()
	rounds := []ToolRound{{Calls: []ToolCall{wrote}}}
	line := twin(context.Background(), dir, rounds, "Done.", 60000, find)
	rounds = append(rounds, ToolRound{Text: "Done.", PickUp: line}, ToolRound{Calls: []ToolCall{wrote}})
	if again := twin(context.Background(), dir, rounds, "Done.", twinRoom, find); line == "" || again != "" || gen.twins == nil || gen.twins.Over != "turns" || gen.twins.Turns[0].Fixed != "He changed game.html." {
		t.Errorf("out of room after a turn: %q, %s", again, mustJSON(gen.twins))
	}
}
