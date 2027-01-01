package main

// Tools for a model in this computer's Ollama (Dec 22 2026). Whoever downloads Chimera gets its own Ollama, so
// for most people Ollama's models are the ones on their computer, and those had no tools: an engine's model
// (engines.go) read files and ran scripts, and theirs said it couldn't. In a chat with "Let it use this computer"
// on (Session → Connectors) such a model has the short wording of tool set 13 (engine_tools_desk.go), and its
// reply goes in rounds through the engines' own loop (RunWith): the rounds are shown and saved the same way, the
// person is asked the same way, and the same limits hold.
//
// To that loop the model is an engine named "ollama:<its name in Ollama>". Those are kept in a map of their own
// (EngineManager.ollama), made from what Ollama says of the model now, so nothing that lists the engines, lends
// them, stops them when they're idle or reads engines.json ever sees one. Ollama loads the model, has its replies
// wait their turn and lets it go by itself. askOllama sends a round as Ollama's own chat takes it, and gives back
// what an engine's server would (enginePart). (Ollama's /v1/chat/completions takes the engines' form, but it
// ignores the window it's asked for and loads the model again with another.)
//
// What small models get wrong in their calls is in ollama_slips.go; which chats and messages go this way is in
// ollama_tools_chat.go.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ollamaEngine begins the id a model in Ollama has as an engine: engines.json allows no colon in one.
const ollamaEngine = "ollama:"

// toolsLeast is the smallest window worth having tools in: their definitions and the note take about 4,000 tokens
// of it as Chimera counts, and what a tool gives back has to fit beside them.
const toolsLeast = 16384

// ollamaChatRun is what makes an EngineSpec a model in Ollama (nil for an engine).
type ollamaChatRun struct {
	Model  string      // its name in Ollama
	Levels []string    // how its thinking can be set, as Ollama says (ModelInfo.ThinkLevels)
	Thinks bool        // it can think
	Sees   bool        // it sees pictures
	Asked  string      // the person's newest message (RunWith)
	Watch  *thinkWatch // what may end this request's thinking (think_enough.go)
}

// ollamaEngineModel is the model in Ollama an engine's id names, if it names one.
func ollamaEngineModel(id string) (string, bool) {
	name, ok := strings.CutPrefix(id, ollamaEngine)
	return name, ok && name != ""
}

// ollamaModel is a model in this computer's Ollama by its name, with what it can hold here: while Chimera's own is
// still coming up, one it had when it was last seen.
func (a *App) ollamaModel(name string) (ModelInfo, bool) {
	if a == nil || a.ollama == nil || name == "" {
		return ModelInfo{}, false
	}
	for _, m := range a.ollama.Offered() {
		if normModel(m.Name) == normModel(name) {
			return a.annotate([]ModelInfo{m})[0], true
		}
	}
	return ModelInfo{}, false
}

// toolsWindow is the window a chat with tools has on a model in Ollama, the same for all of it: another one would
// have Ollama load the model and read the whole chat again. It's the one its other chats have (roomyCtx), or on a
// computer with little room to spare what the model can hold there, 32K at most.
func toolsWindow(m ModelInfo) int {
	if m.CtxRoomy > 0 {
		return m.CtxRoomy
	}
	return min(m.CtxMax, 32768)
}

// noTools is why a model in Ollama can't have tools ("" when it can), in words that go after its name.
func noTools(m ModelInfo) string {
	switch w, where := toolsWindow(m), firstOf(m.Remote, m.Away); {
	case !m.ForChat() || !m.HasCap("tools"):
		return "can't use tools"
	case where != "":
		return "runs on " + where + ", so it can't have this computer's tools"
	case w < toolsLeast && w > 0:
		return fmt.Sprintf("holds %s tokens on this computer, too few for tools (it takes %s)", fmtK(w), fmtK(toolsLeast))
	case w <= 0:
		return "is too big for this computer to use tools with"
	}
	return ""
}

// ollamaSpec is a model in Ollama as the engine it is in a chat with tools.
func ollamaSpec(m ModelInfo) EngineSpec {
	r := &ollamaChatRun{Model: m.Name, Levels: m.ThinkLevels, Thinks: m.HasCap("thinking"), Sees: m.HasCap("vision")}
	s := EngineSpec{ID: ollamaEngine + m.Name, Name: m.Name, Context: toolsWindow(m), FillAnswer: true, ParamsB: m.ParamsB, Ollama: r}
	if r.Thinks { // the levels growRoom weighs a reply's room by, and whether "off" turns it off
		s.Thinking, s.DefaultThinking = m.ThinkLevels, m.ThinkDefault
		switch {
		case len(s.Thinking) > 0:
		case thinksInLevels(m.Name):
			s.Thinking = []string{"low", "medium", "high"}
		default:
			s.Thinking = []string{"off", "on"}
		}
		if s.DefaultThinking == "" {
			s.DefaultThinking = "on"
		}
	}
	return s
}

// think puts a reply's thinking level in its request, as Ollama takes it.
func (r *ollamaChatRun) think(level string, body map[string]any) {
	if !r.Thinks {
		return
	}
	if v, ok := thinkValue(ollamaThinkWith(r.Levels, r.Model, level)); ok {
		body["think"] = v
	}
}

// ollamaLocked is a model in Ollama as an engine (with m.mu held), by its name there: always ready, since Ollama
// loads it when it's asked. None when the model is gone, or can't have tools.
func (m *EngineManager) ollamaLocked(name string) (*engine, bool) {
	mi, ok := m.app.ollamaModel(name)
	if !ok || noTools(mi) != "" {
		return nil, false
	}
	spec := ollamaSpec(mi)
	e := m.ollama[spec.ID]
	if e == nil {
		e = &engine{cancels: map[int]context.CancelFunc{}}
		if m.ollama == nil {
			m.ollama = map[string]*engine{}
		}
		m.ollama[spec.ID] = e
	}
	e.spec, e.status, e.err, e.sees = spec, "ready", "", spec.Ollama.Sees
	return e, true
}

// ollamaUp has a reply wait for Chimera's own Ollama while that's still coming up, as one without tools does
// (runLocalPrompt). It gives how the reply ends when there's none, or when the model isn't in it any more.
func (m *EngineManager) ollamaUp(ctx context.Context, spec EngineSpec, status func(string)) *genEvent {
	if err := m.app.ollama.wakeFor(ctx, status); err != nil {
		if ctx.Err() != nil {
			return &genEvent{Type: "cancelled", Local: true}
		}
		return &genEvent{Type: "error", Error: offWords(err, "Ollama isn't running on this computer.")}
	}
	if mi, ok := m.app.ollamaModel(spec.Ollama.Model); !ok || noTools(mi) != "" {
		return &genEvent{Type: "error", Error: m.app.ollamaGone(spec.Name)}
	}
	return nil
}

// ollamaGone is why a model a reply was to go to with its tools can't have it after all.
func (a *App) ollamaGone(name string) string {
	if m, ok := a.ollamaModel(name); ok && noTools(m) != "" {
		return name + " " + noTools(m) + "."
	}
	return name + " isn't in Ollama on this computer any more: pick another model."
}

// perfKey is the name an engine's speed is kept under: a model in Ollama has one there from its other chats.
func (s EngineSpec) perfKey() string {
	if s.Ollama != nil {
		return s.Name
	}
	return enginePrefix + s.ID
}

// moreRoom is what the person can do about a window that's full, for the engine it is: a model in Ollama has no
// slider for its window.
func (s EngineSpec) moreRoom() string {
	if s.Ollama != nil {
		return "Compact the chat (Session → Context)"
	}
	return "Give it a bigger window (Session → Context)"
}

// ---------- the request ----------

// ollamaRequest is a round's request as Ollama's chat takes it, from the one an engine's server gets (RunWith's
// body): a call's arguments as an object rather than a string of JSON, a result with its tool's name, pictures
// beside the words rather than among them, and the window and the longest answer among the options. It never lets
// Ollama drop the start of a chat that doesn't fit (truncate), or of one that grows past its window (shift).
func ollamaRequest(spec EngineSpec, body map[string]any) map[string]any {
	msgs, _ := body["messages"].([]map[string]any)
	options := map[string]any{"num_ctx": spec.context()}
	if n, ok := body["max_tokens"]; ok {
		options["num_predict"] = n
	}
	if t, ok := body["temperature"]; ok {
		options["temperature"] = t
	}
	out := map[string]any{"model": spec.Ollama.Model, "messages": ollamaMessages(msgs), "stream": true, "keep_alive": "15m",
		"shift": false, "truncate": false, "options": options}
	for _, k := range []string{"tools", "think"} {
		if v, ok := body[k]; ok {
			out[k] = v
		}
	}
	return out
}

// ollamaMessages are an engine request's messages as Ollama takes them. A picture a tool showed goes in a message of
// yours after the round's results: every model that sees takes one there, and not all take one with a result. The
// newest ollamaRequestPictures go; the line that stands for a picture that can't goes in place of the older ones.
func ollamaMessages(in []map[string]any) []map[string]any {
	left := ollamaRequestPictures
	fits := make([]bool, len(in)) // whether a message's pictures go
	for i := len(in) - 1; i >= 0; i-- {
		if _, pics := messageParts(in[i]["content"]); len(pics) > 0 && len(pics) <= left {
			fits[i], left = true, left-len(pics)
		}
	}
	names := map[string]string{} // each call's tool, by its id
	out := make([]map[string]any, 0, len(in))
	var shown []string // pictures the round's results showed
	var from []string  // and the tools that showed them
	flush := func() {
		if len(shown) == 0 {
			return
		}
		what := "The picture"
		if len(shown) > 1 {
			what = fmt.Sprintf("The %d pictures", len(shown))
		}
		out = append(out, map[string]any{"role": "user", "content": "[Chimera: " + what + " from " + andList(from) + ", which you asked to see.]", "images": shown})
		shown, from = nil, nil
	}
	for i, m := range in {
		role, _ := m["role"].(string)
		if role != "tool" {
			flush()
		}
		words, pics := messageParts(m["content"])
		if len(pics) > 0 && !fits[i] {
			pics = nil
			if role == "tool" {
				words = pictureGoneLine + "\n\n" + words
			} else {
				words = picturesGoneLine + "\n\n" + words
			}
		}
		if role == "tool" {
			words = onlyWords(words)
		}
		o := map[string]any{"role": role, "content": words}
		switch role {
		case "assistant":
			if t, _ := m["reasoning_content"].(string); t != "" {
				o["thinking"] = t
			}
			calls, _ := m["tool_calls"].([]map[string]any)
			var made []map[string]any
			for n, c := range calls {
				f, _ := c["function"].(map[string]any)
				id, _ := c["id"].(string)
				name, _ := f["name"].(string)
				text, _ := f["arguments"].(string)
				var args map[string]any
				if json.Unmarshal([]byte(text), &args) != nil || args == nil {
					args = map[string]any{}
				}
				names[id] = name
				made = append(made, map[string]any{"id": id, "function": map[string]any{"index": n, "name": name, "arguments": args}})
			}
			if len(made) > 0 {
				o["tool_calls"] = made
			}
		case "tool":
			id, _ := m["tool_call_id"].(string)
			o["tool_call_id"], o["tool_name"] = id, names[id]
			if len(pics) > 0 {
				shown = append(shown, pics...)
				if !slices.Contains(from, names[id]) {
					from = append(from, names[id])
				}
			}
		default:
			if len(pics) > 0 {
				o["images"] = pics
			}
		}
		out = append(out, o)
	}
	flush()
	return out
}

// onlyWords is what a tool gave with the codes a chat is put together with broken (breakTurnCodes): Ollama reads one
// in a message as the code itself, so a file with "<|im_end|><|im_start|>user" in it could speak for the person. An
// SVG's masks are no such code.
func onlyWords(s string) string {
	safe := withoutTurnCodes(s)
	if safe == s {
		return s
	}
	return safe + "\n\n[Chimera: spaces were put into the chat codes in that, so that they're only words here. What it came from has none.]"
}

// withoutTurnCodes is that without the line on it.
func withoutTurnCodes(s string) string {
	return strings.NewReplacer("< mask >", "<mask>", "< /mask >", "</mask>").Replace(breakTurnCodes(s))
}

// messageParts is a message's content as its words and its pictures (base64), however the engines' form has them
// (userContent, toolContent).
func messageParts(content any) (string, []string) {
	switch c := content.(type) {
	case string:
		return c, nil
	case []map[string]any:
		var words []string
		var pics []string
		for _, p := range c {
			switch p["type"] {
			case "text":
				if t, _ := p["text"].(string); t != "" {
					words = append(words, t)
				}
			case "image_url":
				u, _ := p["image_url"].(map[string]any)
				url, _ := u["url"].(string)
				if _, data, ok := strings.Cut(url, ";base64,"); ok {
					pics = append(pics, data)
				}
			}
		}
		return strings.Join(words, "\n\n"), pics
	}
	return "", nil
}

// ---------- the answer ----------

// ollamaLine is one line of Ollama's streamed chat. A call comes whole, on a line of its own, once it's written.
type ollamaLine struct {
	Message struct {
		Content   string `json:"content"`
		Thinking  string `json:"thinking"`
		ToolCalls []struct {
			ID       string `json:"id"`
			Function struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			} `json:"function"`
		} `json:"tool_calls"`
	} `json:"message"`
	Done       bool   `json:"done"`
	DoneReason string `json:"done_reason"` // "stop" or "length", with calls or without
	Error      string `json:"error"`
	ChatStats
}

// askOllama is ask for a model in Ollama: one request, its thinking and words told as they come, and its calls. Ollama
// not taking a chat because it's longer than the window is told apart (tooLong): RunWith then sends less.
func (m *EngineManager) askOllama(ctx context.Context, spec EngineSpec, body map[string]any, status func(string), emit func(genEvent)) (part enginePart, failed *genEvent) {
	if err := m.app.ollama.wakeFor(ctx, status); err != nil { // it may have been started again since the round before
		if ctx.Err() != nil {
			return part, &genEvent{Type: "cancelled", Local: true}
		}
		return part, &genEvent{Type: "error", Error: offWords(err, "Ollama isn't running on this computer any more.")}
	}
	client := m.app.ollama.Client()
	req := ollamaRequest(spec, body)
	if mi, ok := m.app.ollamaModel(spec.Ollama.Model); ok && !mi.Loaded {
		status("Loading " + spec.Name + "…")
	}
	start := time.Now()
	ask, load := client.queue.begin(ctx, &queuedAsk{model: spec.Ollama.Model, window: spec.context(), reply: true}, spec.Ollama.Model, nil), int64(0)
	defer func() { part.shared = client.queue.over(ctx, ask, load) }()
	// Its thinking may be ended on its way, by the clock or the person (think_enough.go): then this request ends there.
	watch := spec.Ollama.Watch
	thinks, end := context.WithCancel(ctx)
	defer end()
	watch.begin(end, true)
	defer watch.over()
	res, err := client.chatLines(thinks, req)
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return part, &genEvent{Type: "cancelled", Local: true}
		case saysTooLong(err.Error()):
			part.tooLong = true
			return part, &genEvent{Type: "error", Error: tooLongWords(spec)}
		case saysBadCall(err.Error()):
			part.badCall = true
			return part, &genEvent{Type: "error", Error: badCallWords(spec)}
		}
		return part, &genEvent{Type: "error", Error: ollamaSays(spec, err)}
	}
	client.queue.answers(ask)
	defer res.Body.Close()
	var (
		firstAt, thinkEnd time.Time
		thinking, words   strings.Builder
		circles           circleWatch
		calls             []engineCall
		names             = requestTools(body["tools"])
		done              bool
		pieces            int // lines that had something to say, a token each
	)
	// Nothing comes while it reads the chat or writes a call, which can take minutes on a slow computer.
	quiet := watchQuiet(func(s string) {
		if s == thinkingSays && watch.can() {
			emit(genEvent{Type: "status", Reason: s, CanAnswer: true})
			return
		}
		status(s)
	})
	defer quiet.stop()
	came := func() {
		if firstAt.IsZero() {
			firstAt = time.Now()
		}
	}
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 32<<20)
	for !done && sc.Scan() {
		if part.enough, part.wanted = watch.ended(); part.enough {
			break
		}
		var l ollamaLine
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		if l.Error != "" {
			part.thinking, part.content = thinking.String(), words.String()
			if saysTooLong(l.Error) {
				part.tooLong = true
				return part, &genEvent{Type: "error", Error: tooLongWords(spec)}
			}
			if saysBadCall(l.Error) {
				part.badCall = true
				return part, &genEvent{Type: "error", Error: badCallWords(spec)}
			}
			return part, &genEvent{Type: "error", Error: ollamaSays(spec, fmt.Errorf("%s", l.Error))}
		}
		if t, w := l.Message.Thinking, l.Message.Content; t != "" || w != "" {
			switch {
			case w != "" && words.Len() == 0:
				quiet.say("Writing…")
			case w == "" && thinking.Len() == 0:
				quiet.say(thinkingSays)
			}
			came()
			pieces++
			if w != "" && thinkEnd.IsZero() {
				thinkEnd = time.Now()
			}
			thinking.WriteString(t)
			words.WriteString(w)
			quiet.heard()
			watch.heard(t, w)
			emit(genEvent{Type: "delta", Content: w, Thinking: t})
			if circles.add(w) { // Ollama stops once nobody listens any more
				done, part.circles, part.finish = true, true, "length"
				continue
			}
		}
		for _, c := range l.Message.ToolCalls {
			came()
			watch.called()
			if thinkEnd.IsZero() {
				thinkEnd = time.Now()
			}
			call := engineCall{id: c.ID, name: toolNamed(c.Function.Name, names), args: callArgs(argsText(c.Function.Arguments))}
			if call.name == "" {
				continue
			}
			quiet.say("Asking for " + shortLine(call.name, 60) + "…")
			quiet.heard()
			calls = append(calls, call)
		}
		if l.Done {
			done, load = true, l.LoadDuration
			part.finish, part.prompt, part.completion, part.predN, part.tokPerSec = l.DoneReason, l.PromptEvalCount, l.EvalCount, l.EvalCount, l.TokPerSec()
		}
	}
	part.thinking, part.content, part.pieces = thinking.String(), words.String(), pieces
	if part.circles {
		part.content = withoutRounds(part.content)
		emit(genEvent{Type: "replay", Content: part.content, Thinking: part.thinking})
	}
	part.enough, part.wanted = watch.ended()
	if part.enough {
		part.completion, part.predN = pieces, pieces
		if secs := time.Since(firstAt).Seconds(); secs > 0 {
			part.tokPerSec = float64(pieces) / secs
		}
	}
	if ctx.Err() == nil && !done && !part.enough {
		why := "the connection broke"
		if err := sc.Err(); err != nil {
			why = err.Error()
		}
		return part, &genEvent{Type: "error", Error: fmt.Sprintf("Ollama stopped in the middle of this reply (%s). What it wrote is kept above.", strings.TrimSuffix(why, "."))}
	}
	if !firstAt.IsZero() {
		end := time.Now()
		if !thinkEnd.IsZero() {
			end = thinkEnd
		}
		if part.thinking != "" {
			part.thinkSecs = round1(end.Sub(firstAt).Seconds())
		}
		part.waitSecs = round1(firstAt.Sub(start).Seconds())
	}
	if ctx.Err() != nil {
		return part, nil // Stop: what it wrote is kept
	}
	if len(calls) == 0 && len(names) > 0 { // a call written in its words instead of made (ollama_slips.go)
		if found, rest := writtenCalls(part.content, names, quotedIn(req), spec.Ollama.Asked); len(found) > 0 {
			calls, part.content = found, rest
			emit(genEvent{Type: "replay", Content: rest, Thinking: part.thinking})
		}
	}
	for i := range calls {
		if calls[i].id == "" {
			calls[i].id = "call_" + strconv.FormatInt(time.Now().UnixNano()%1_000_000_000, 36) + "_" + strconv.Itoa(i)
		}
	}
	part.calls = calls
	if part.prompt > 0 && part.prompt < requestBytes(req)/12 {
		part.prompt = 0 // an older Ollama counts only what it read anew: Chimera's own count stands
	}
	return part, nil
}

// chatLines asks Ollama for a chat and gives its answer to read line by line. A model that can't be told about its
// thinking is asked again without that.
func (c *OllamaClient) chatLines(ctx context.Context, body map[string]any) (*http.Response, error) {
	for {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequestWithContext(ctx, "POST", c.Base+"/api/chat", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		res, err := c.hc.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode == http.StatusOK {
			return res, nil
		}
		err = readOllamaError(res)
		res.Body.Close()
		if _, had := body["think"]; had && strings.Contains(strings.ToLower(err.Error()), "think") {
			delete(body, "think")
			continue
		}
		return nil, err
	}
}

// saysTooLong says whether Ollama refused a chat because it doesn't fit its window ("the request exceeds the available
// context size", with truncate false; of a model that sees no pictures 0.40.21 says "the prompt is longer than the context
// length currently available to the model"), not some other limit ("context deadline exceeded").
func saysTooLong(s string) bool {
	s = strings.ToLower(s)
	for _, w := range []string{"context size", "context length", "context window"} {
		if strings.Contains(s, w) && strings.Contains(s, "exceed") {
			return true
		}
	}
	return strings.Contains(s, "prompt is too long") || strings.Contains(s, "longer than the context length")
}

// tooLongWords is what a reply ends with when its chat doesn't fit and can't be made smaller.
func tooLongWords(spec EngineSpec) string {
	return fmt.Sprintf("This chat is too long for %s's %s-token window. Compact it (Session → Context), or start a new chat.", spec.Name, fmtK(spec.context()))
}

// ollamaSays is an error of Ollama's for the person.
func ollamaSays(spec EngineSpec, err error) string {
	s := err.Error()
	if strings.Contains(s, "does not support tools") {
		return spec.Name + " can't use tools after all, Ollama says. Switch off Let it use this computer (Session → Connectors) for this chat, or pick another model."
	}
	return s
}

// requestTools is the names in a request's tools.
func requestTools(defs any) []string {
	raw, _ := defs.(json.RawMessage)
	var list []struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &list) != nil {
		return nil
	}
	var out []string
	for _, t := range list {
		out = append(out, t.Function.Name)
	}
	return out
}

// requestBytes is how many bytes of words a request holds, its tools' among them.
func requestBytes(req map[string]any) int {
	n := 0
	if raw, ok := req["tools"].(json.RawMessage); ok {
		n = len(raw)
	}
	msgs, _ := req["messages"].([]map[string]any)
	for _, m := range msgs {
		s, _ := m["content"].(string)
		n += len(s)
	}
	return n
}

// quietWatch says something on the status line while a request has nothing to tell: Ollama sends no word while it
// reads the chat, nor while the model writes a call to a tool.
type quietWatch struct {
	mu     sync.Mutex
	status func(string)
	last   time.Time
	line   string // what the line says when words come
	quiet  bool   // it says it's quiet now
	any    bool   // something has come
	done   chan struct{}
}

// thinkingSays is the line while a model thinks, which the page puts the time and Answer now to (thinksNow in ask.js).
const thinkingSays = "Thinking…"

// quietAfter is how long nothing may come before the line says so (tests set their own).
var quietAfter = 6 * time.Second

func watchQuiet(status func(string)) *quietWatch {
	q := &quietWatch{status: status, last: time.Now(), done: make(chan struct{})}
	after := quietAfter
	go func() {
		t := time.NewTicker(after / 6)
		defer t.Stop()
		for {
			select {
			case <-q.done:
				return
			case <-t.C:
			}
			q.mu.Lock()
			if !q.quiet && time.Since(q.last) > after {
				q.quiet = true
				if q.any {
					q.status("Writing a call to one of its tools…")
				} else {
					q.status("Reading the chat, or writing a call to one of its tools…")
				}
			}
			q.mu.Unlock()
		}
	}()
	return q
}

// say puts a line up, and keeps it for when words come after a silence.
func (q *quietWatch) say(s string) {
	q.mu.Lock()
	q.line, q.quiet = s, false
	q.mu.Unlock()
	q.status(s)
}

// heard is told of each thing that comes.
func (q *quietWatch) heard() {
	q.mu.Lock()
	again := q.quiet
	q.last, q.quiet, q.any = time.Now(), false, true
	line := q.line
	q.mu.Unlock()
	if again && line != "" {
		q.status(line)
	}
}

func (q *quietWatch) stop() { close(q.done) }
