package main

// Speaking with an MCP server (Model Context Protocol) that runs as a program of its own beside another one: Blender's,
// say. One JSON message a line goes to its standard input, and its answers come on its standard output. Written from
// the specification of 2026-07-28 (modelcontextprotocol.io), which has no greeting: each request says its version. Most
// servers there are still speak an earlier one, with a greeting ("initialize"), Blender's own among them, so a server is
// asked first which it is (server/discover), as the specification says to, and spoken with that way from then on.
//
// Only tools are used: listed and called. Chimera says it can do nothing else, so a server has nothing to ask of it.
// What a server says is somebody else's words, and it's held to limits. Who may use one is in programs.go.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	mcpVersion   = "2026-07-28"
	mcpLineMax   = 32 << 20 // a message: a picture of a big window fits
	mcpToolsMost = 200
	mcpPagesMost = 20
	mcpWordsMax  = 64 << 10 // the words of one answer
	mcpPicsMost  = 8
)

// mcpGreeted are the versions with a greeting that are spoken here, the newest first.
var mcpGreeted = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// How long a server may take (tests set their own).
var (
	mcpProbeWait = 10 * time.Second // to say which protocol it speaks
	mcpStartWait = 45 * time.Second // to be ready, all in all
	mcpEndWait   = 2 * time.Second  // to end once its input is closed
)

// mcpServer is a server that runs.
type mcpServer struct {
	cmd    *exec.Cmd
	watch  *childWatch
	out    chan []byte   // messages to it
	back   chan []byte   // and answers to what it asks, a few at most: a server that asks without end gets no more
	over   chan struct{} // closed when it has ended
	errs   mcpTail
	modern atomic.Bool // it speaks 2026-07-28; else it was greeted
	big    atomic.Bool // it was ended for the memory it took (runaway.go)

	mu      sync.Mutex
	last    int64
	waiting map[string]chan mcpMessage
	stale   bool // it said its tools changed

	ending sync.Once
}

type mcpMessage struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *mcpError       `json:"error"`
}

// mcpError is a server's own error.
type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Supported []string `json:"supported"`
	} `json:"data"`
}

func (e *mcpError) UnmarshalJSON(b []byte) error {
	var s struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	e.Code, e.Message = s.Code, s.Message
	_ = json.Unmarshal(s.Data, &e.Data) // anything may stand there
	return nil
}

func (e *mcpError) Error() string { return shortLine(e.Message, 600) }

var errMCPEnded = errors.New("its server ended")

// whyOver is that, with why when Chimera knows it.
func (m *mcpServer) whyOver() error {
	if m.big.Load() {
		return fmt.Errorf("%w: %w", errMCPEnded, errTooBig)
	}
	return errMCPEnded
}

// mcpTool is a tool as its server describes it.
type mcpTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"inputSchema"`
	Annotations struct {
		ReadOnly bool `json:"readOnlyHint"`
	} `json:"annotations"`
}

// mcpSaid is what a call gave.
type mcpSaid struct {
	Words    string
	Pictures []mcpPicture
	Failed   bool
	whole    string // its words before they were cut to size

	left bool          // the call broke off after a program had been given it, which goes on with it then (programs.go)
	took time.Duration // how long it took
}

type mcpPicture struct {
	Kind string // image/png
	Data []byte
}

// startMCP starts a server and finds out how to speak with it. It runs until stop, or until Chimera ends.
func startMCP(ctx context.Context, argv, env []string, dir string) (*mcpServer, error) {
	ctx, cancel := context.WithTimeout(ctx, mcpStartWait)
	defer cancel()
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, env
	newProcessGroup(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	from, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	m := &mcpServer{cmd: cmd, out: make(chan []byte), back: make(chan []byte, 8), over: make(chan struct{}), waiting: map[string]chan mcpMessage{}}
	cmd.Stderr = &m.errs
	cmd.WaitDelay = mcpEndWait
	if err := cmd.Start(); err != nil {
		return nil, errors.New("its server couldn't be started: " + osWords(err))
	}
	mem := watchMemory(cmd)
	m.watch = startWatchdog(cmd, "")
	go func() {
		defer in.Close()
		for {
			select {
			case b := <-m.out:
				if b == nil {
					return
				}
				if _, err := in.Write(b); err != nil {
					return
				}
			case b := <-m.back:
				if _, err := in.Write(b); err != nil {
					return
				}
			case <-m.over:
				return
			}
		}
	}()
	go func() {
		m.read(from)
		_ = cmd.Wait()
		m.big.Store(mem.stop())
		killGroup(cmd) // what it started ends with it: now, while its number can't be another's yet
		m.watch.stop()
		close(m.over)
	}()
	if err := m.greet(ctx); err != nil {
		m.stop()
		if ctx.Err() == context.DeadlineExceeded {
			err = fmt.Errorf("its server wasn't ready after %s", fmtSecs(mcpStartWait.Seconds()))
		}
		if said := m.errs.last(); said != "" {
			log.Printf("mcp: %s: %v; it said: %s", argv[0], err, said)
		}
		return nil, err
	}
	return m, nil
}

// greet finds out which protocol the server speaks, and greets one that waits for that.
func (m *mcpServer) greet(ctx context.Context) error {
	pctx, cancel := context.WithTimeout(ctx, mcpProbeWait)
	defer cancel()
	m.modern.Store(true)
	raw, err := m.ask(pctx, "server/discover", nil)
	var said *mcpError
	var speaks []string
	switch {
	case err == nil:
		var d struct {
			Versions []string `json:"supportedVersions"`
		}
		_ = json.Unmarshal(raw, &d)
		speaks = d.Versions
	case errors.As(err, &said) && said.Code == -32022: // it's a new one, and speaks other versions
		speaks = said.Data.Supported
	case errors.Is(err, errMCPEnded) || ctx.Err() != nil:
		return err
	}
	if slices.Contains(speaks, mcpVersion) {
		return nil
	}
	old := slices.ContainsFunc(speaks, func(v string) bool { return slices.Contains(mcpGreeted, v) })
	if len(speaks) > 0 && !old {
		return fmt.Errorf("its server speaks MCP %s, which Chimera doesn't", shortLine(strings.Join(speaks, ", "), 80))
	}
	m.modern.Store(false)
	raw, err = m.ask(ctx, "initialize", map[string]any{"protocolVersion": mcpGreeted[0], "capabilities": map[string]any{}, "clientInfo": mcpWho})
	if err != nil {
		return err
	}
	var d struct {
		Version string `json:"protocolVersion"`
	}
	if json.Unmarshal(raw, &d) != nil || !slices.Contains(mcpGreeted, d.Version) {
		return fmt.Errorf("its server speaks MCP %q, which Chimera doesn't", shortLine(d.Version, 40))
	}
	return m.tell(ctx, "notifications/initialized", nil)
}

// mcpWho is who asks. No more than that is said of this computer.
var mcpWho = map[string]any{"name": "Chimera", "version": "1"}

// send hands the server a message.
func (m *mcpServer) send(ctx context.Context, msg map[string]any) error {
	msg["jsonrpc"] = "2.0"
	b, err := json.Marshal(msg) // which writes a line break as \n: a message is one line
	if err != nil {
		return err
	}
	select {
	case m.out <- append(b, '\n'):
		return nil
	case <-m.over:
		return m.whyOver()
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *mcpServer) tell(ctx context.Context, method string, params map[string]any) error {
	msg := map[string]any{"method": method}
	if params != nil {
		msg["params"] = params
	}
	return m.send(ctx, msg)
}

// ask sends a request and waits for its answer. One that's given up on is called off.
func (m *mcpServer) ask(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	if params == nil {
		params = map[string]any{}
	}
	if m.modern.Load() {
		params["_meta"] = map[string]any{"io.modelcontextprotocol/protocolVersion": mcpVersion,
			"io.modelcontextprotocol/clientInfo": mcpWho, "io.modelcontextprotocol/clientCapabilities": map[string]any{}}
	}
	got := make(chan mcpMessage, 1)
	m.mu.Lock()
	m.last++
	id := m.last
	key := strconv.FormatInt(id, 10)
	m.waiting[key] = got
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.waiting, key)
		m.mu.Unlock()
	}()
	if err := m.send(ctx, map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	answer := func(a mcpMessage) (json.RawMessage, error) {
		if a.Error != nil {
			return nil, a.Error
		}
		var kind struct {
			Type string `json:"resultType"`
		}
		_ = json.Unmarshal(a.Result, &kind)
		switch kind.Type {
		case "", "complete": // an earlier server says nothing of it
			return a.Result, nil
		case "input_required":
			return nil, errors.New("it wants to ask the person something more, which Chimera can't pass on")
		}
		return nil, fmt.Errorf("it gave an answer of a kind Chimera doesn't know (%q)", shortLine(kind.Type, 40))
	}
	select {
	case a := <-got:
		return answer(a)
	case <-m.over:
		select { // its last words
		case a := <-got:
			return answer(a)
		default:
			return nil, m.whyOver()
		}
	case <-ctx.Done():
		if method != "server/discover" && method != "initialize" { // those can't be called off
			tctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			defer cancel()
			_ = m.tell(tctx, "notifications/cancelled", map[string]any{"requestId": id, "reason": "given up on"})
		}
		return nil, ctx.Err()
	}
}

// read takes what the server writes, until it writes no more or too much at once.
func (m *mcpServer) read(from io.Reader) {
	r := bufio.NewReaderSize(from, 64<<10)
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(line)+len(part) > mcpLineMax {
			log.Printf("mcp: a message of over %s: its server is stopped", humanBytes(mcpLineMax))
			killGroup(m.cmd)
			return
		}
		line = append(line, part...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		m.heard(bytes.TrimSpace(line))
		line = line[:0]
		if cap(line) > 1<<20 {
			line = nil
		}
		if err != nil {
			return
		}
	}
}

// heard takes one line: a message, or several at once, as the protocol of 2025-03-26 allows. Anything else is passed over.
func (m *mcpServer) heard(line []byte) {
	if len(line) == 0 {
		return
	}
	if line[0] == '[' {
		var all []json.RawMessage
		if json.Unmarshal(line, &all) == nil {
			for _, one := range all {
				if len(one) > 0 && one[0] == '{' {
					m.heard(one)
				}
			}
		}
		return
	}
	var msg mcpMessage
	if json.Unmarshal(line, &msg) != nil {
		return
	}
	id := strings.TrimSpace(string(msg.ID))
	asks := id != "" && id != "null"
	switch {
	case msg.Method == "notifications/tools/list_changed":
		m.mu.Lock()
		m.stale = true
		m.mu.Unlock()
	case msg.Method != "" && asks && !m.modern.Load(): // earlier servers may ask too: whether anybody is there, or for more than Chimera does
		reply := map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32601, "message": "Chimera doesn't do that"}}
		if msg.Method == "ping" {
			reply = map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{}}
		}
		if b, err := json.Marshal(reply); err == nil {
			select {
			case m.back <- append(b, '\n'):
			default:
			}
		}
	case msg.Method == "" && asks:
		m.mu.Lock()
		got := m.waiting[id]
		delete(m.waiting, id)
		m.mu.Unlock()
		if got != nil {
			got <- msg
		}
	}
}

// tools are the server's tools, all pages of them.
func (m *mcpServer) tools(ctx context.Context) (out []mcpTool, err error) {
	m.mu.Lock()
	m.stale = false
	m.mu.Unlock()
	next := ""
	for range mcpPagesMost {
		params := map[string]any{}
		if next != "" {
			params["cursor"] = next
		}
		raw, err := m.ask(ctx, "tools/list", params)
		if err != nil {
			return nil, err
		}
		var page struct {
			Tools []json.RawMessage `json:"tools"`
			Next  string            `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, errors.New("its list of tools can't be read")
		}
		for _, r := range page.Tools {
			var t mcpTool
			if json.Unmarshal(r, &t) == nil && len(out) < mcpToolsMost { // one that's odd doesn't keep the rest away
				out = append(out, t)
			}
		}
		if page.Next == "" || page.Next == next || len(out) >= mcpToolsMost {
			break
		}
		next = page.Next
	}
	return out, nil
}

// changedTools says whether the server said its tools changed since they were listed.
func (m *mcpServer) changedTools() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stale
}

// call calls a tool. An error is one of the server or the way to it; a tool that didn't manage says so in what it said.
func (m *mcpServer) call(ctx context.Context, name string, args map[string]any) (said mcpSaid, err error) {
	if args == nil {
		args = map[string]any{}
	}
	raw, err := m.ask(ctx, "tools/call", map[string]any{"name": name, "arguments": args})
	if err != nil {
		return said, err
	}
	return readMCPSaid(raw)
}

func readMCPSaid(raw json.RawMessage) (said mcpSaid, err error) {
	var r struct {
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Data     string `json:"data"`
			Kind     string `json:"mimeType"`
			URI      string `json:"uri"`
			Resource struct {
				URI  string `json:"uri"`
				Text string `json:"text"`
			} `json:"resource"`
		} `json:"content"`
		Structured json.RawMessage `json:"structuredContent"`
		IsError    bool            `json:"isError"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return said, errors.New("its answer can't be read")
	}
	said.Failed = r.IsError
	var words []string
	for _, c := range r.Content {
		switch c.Type {
		case "text":
			words = append(words, c.Text)
		case "image":
			b, err := base64.StdEncoding.DecodeString(c.Data)
			if err != nil || len(said.Pictures) >= mcpPicsMost || !slices.Contains([]string{"image/png", "image/jpeg", "image/webp", "image/gif"}, c.Kind) {
				words = append(words, "(a picture that can't be used)")
				continue
			}
			said.Pictures = append(said.Pictures, mcpPicture{c.Kind, b})
		case "resource":
			words = append(words, firstNonEmpty(c.Resource.Text, "("+shortLine(c.Resource.URI, 200)+")"))
		case "resource_link":
			words = append(words, "("+shortLine(c.URI, 200)+")")
		default:
			words = append(words, "("+shortLine(c.Type, 40)+", which can't be used here)")
		}
	}
	if len(words) == 0 && len(r.Structured) > 0 && string(r.Structured) != "null" {
		words = append(words, string(r.Structured))
	}
	said.Words = strings.TrimSpace(strings.Join(words, "\n"))
	said.Failed = said.Failed || mcpSaysError(r.Structured) || mcpSaysError([]byte(said.Words))
	said.whole = said.Words
	said.Words = cutMiddle(said.Words, mcpWordsMax, "")
	return said, nil
}

// mcpSaysError says whether an answer says that it went wrong. Some say so there, and nowhere else: Blender's does, and
// where it's one of its own tools that couldn't, inside an answer that says it's fine.
func mcpSaysError(answer json.RawMessage) bool {
	var a struct {
		Status string          `json:"status"`
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(answer, &a) != nil {
		return false
	}
	var in struct {
		Status string `json:"status"`
	}
	_ = json.Unmarshal(a.Result, &in) // anything may stand there
	return a.Status == "error" || a.Status != "" && in.Status == "error"
}

func (m *mcpServer) ended() bool {
	select {
	case <-m.over:
		return true
	default:
		return false
	}
}

// stop ends the server: its input is closed, which is how it's told, and it's made to when it stays.
func (m *mcpServer) stop() {
	m.ending.Do(func() {
		wait := func() bool {
			t := time.NewTimer(mcpEndWait)
			defer t.Stop()
			select {
			case <-m.over:
				return true
			case <-t.C:
				return false
			}
		}
		select {
		case m.out <- nil:
		case <-m.over:
		case <-time.After(mcpEndWait): // it doesn't read
		}
		if !wait() {
			_ = terminateGroup(m.cmd)
			if !wait() {
				killGroup(m.cmd)
				wait()
			}
		}
	})
}

// mcpTail keeps the end of what a server writes for its log.
type mcpTail struct {
	mu sync.Mutex
	b  []byte
}

func (t *mcpTail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if over := len(t.b) - 4096; over > 0 {
		t.b = append(t.b[:0], t.b[over:]...)
	}
	return len(p), nil
}

// last is the last line of it.
func (t *mcpTail) last() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := strings.TrimSpace(string(t.b))
	return shortLine(s[strings.LastIndexByte(s, '\n')+1:], 300)
}
