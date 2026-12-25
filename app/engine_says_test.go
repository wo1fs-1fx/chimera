package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// The words in what a server gives when something is wrong, whatever it wraps them in.
func TestWhatAServersErrorSays(t *testing.T) {
	for body, want := range map[string]string{
		`{"error":{"code":500,"message":"out of memory","type":"server_error"}}`: "out of memory",
		`{"error":"no such model"}`:                 "no such model",
		`{"message":"slow down"}`:                   "slow down",
		`{"detail":"Not Found"}`:                    "Not Found",
		`{"error":true,"message":"it broke"}`:       "it broke",
		`{"error":{"code":500,"message":""}}`:       `{"code":500,"message":""}`,
		`{"detail":[{"msg":"field required"}]}`:     `{"detail":[{"msg":"field required"}]}`,
		" Loading model\n":                          "Loading model",
		`{"error":{"message":"cut`:                  `{"error":{"message":"cut`,
		"<html><h1>502</h1>\n<p>Bad Gateway</html>": "# 502 Bad Gateway",
		"": "",
	} {
		if got := serverSays([]byte(body)); got != want {
			t.Errorf("%s: %q, want %q", body, got, want)
		}
	}
	var in any
	json.Unmarshal([]byte(`{"code":500,"message":"out of memory"}`), &in) // a part of its stream
	if got := serverSays(in); got != "out of memory" {
		t.Errorf("in its stream: %q", got)
	}
}

// answering is an app whose engine's port is held by a server that answers as asked.
func answering(t *testing.T, answer http.HandlerFunc) (*App, int) {
	t.Helper()
	srv := httptest.NewServer(answer)
	t.Cleanup(srv.Close)
	port, _ := strconv.Atoi(srv.URL[strings.LastIndex(srv.URL, ":")+1:])
	a, _ := engineApp(t, func(s *EngineSpec) { s.Port = port; s.Command = []string{"/nonexistent/should-not-run"} })
	return a, port
}

// What an engine's server says is wrong reaches the person in its words, not in the server's marks or Go's, and a
// chat that's longer than Chimera had counted isn't blamed on its tools.
func TestWhatAnEnginesServerSaysIsWrong(t *testing.T) {
	var code int
	var body string
	a, _ := answering(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			fmt.Fprint(w, `{"status":"ok"}`)
			return
		}
		w.WriteHeader(code)
		fmt.Fprint(w, body)
	})
	for _, c := range []struct {
		code       int
		body, want string
	}{
		{500, `{"error":{"code":500,"message":"the slot is not available","type":"server_error"}}`, "Fake Flash said 500: the slot is not available"},
		{200, "data: " + `{"error":{"code":500,"message":"out of memory","type":"server_error"}}` + "\n\n",
			"Fake Flash: out of memory: its graphics chip had no room to compute. Something else there may hold its memory, or its window is too long for it (Session → Context). Its server was started outside Chimera: it may need a new start before it can go on."},
		{400, `{"error":{"code":400,"message":"tools param requires --jinja flag"}}`, `Fake Flash said 400: tools param requires --jinja flag (If its server can't take tools, "tools": false in engines.json turns them off.)`},
		{400, `{"error":{"code":400,"message":"the request exceeds the available context size. try increasing the context size","type":"exceed_context_size_error","n_ctx":32768}}`,
			"This chat is too long for Fake Flash's 32K-token window, its server says. Compact it (Session → Context), or start a new chat."},
	} {
		code, body = c.code, c.body
		if f := a.engines.RunWith(context.Background(), "fake", []ChatMessage{{Role: "user", Content: "hello"}}, engineRun{}, func(genEvent) {}); f.Type != "error" || f.Error != c.want {
			t.Errorf("%d %s:\n%s %q\nwant %q", c.code, c.body, f.Type, f.Error, c.want)
		}
	}
}

// A program that shows its web page at any address, /health too, isn't an engine that's ready.
func TestAWebPageOnAnEnginesPort(t *testing.T) {
	a, port := answering(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "\n<!doctype html><title>My site</title><h1>Hello</h1>")
	})
	if f := runHi(t, a); f.Type != "error" || f.Error != fmt.Sprintf("port %d is in use by another program, so Fake Flash can't start", port) {
		t.Fatalf("%+v", f)
	}
	if v := engineView(t, a, "fake"); v.External || v.Status == "ready" {
		t.Fatalf("%+v", v)
	}
}

// A server that ends by itself takes its replies with it: they say why it ended, and not that they were stopped,
// whether it was reading the chat, writing, or waiting for one of its tools.
func TestAnEngineThatEndsByItselfIsNoStop(t *testing.T) {
	const why = "Fake Flash stopped by itself: ggml_abort: out of memory"
	var a *App
	ends := func() { // as launch has it when the server's program ends
		a.engines.mu.Lock()
		e := a.engines.engines["fake"]
		for _, c := range e.cancels {
			c()
		}
		e.status, e.err, e.external = "error", why, false
		a.engines.mu.Unlock()
	}
	folder, _ := toolFolder(t)
	for _, c := range []struct{ when, want string }{
		{"before it answers", why},
		{"as it writes", "Fake Flash stopped in the middle of its reply (" + why + "). What it wrote is kept above."},
		{"as its tool runs", why},
	} {
		a, _ = answering(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/chat/completions" {
				fmt.Fprint(w, `{"status":"ok"}`)
				return
			}
			io.Copy(io.Discard, r.Body) // read, so its end is noticed when the reply hangs up
			switch c.when {
			case "before it answers":
				ends()
				if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
					c.Close()
				}
			case "as it writes":
				fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Some words"}}]}`+"\n\n")
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			default:
				fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"list_files","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n")
			}
		})
		f := a.engines.RunWith(context.Background(), "fake", []ChatMessage{{Role: "user", Content: "hello"}}, engineRun{Folder: folder}, func(ev genEvent) {
			if c.when == "as it writes" && ev.Type == "delta" || c.when == "as its tool runs" && ev.Type == "status" && strings.HasPrefix(ev.Reason, "Listing") {
				ends()
			}
		})
		if f.Type != "error" || f.Error != c.want {
			t.Errorf("%s: %s %q, want %q", c.when, f.Type, f.Error, c.want)
		}
	}
	// One that only hangs up says so in words.
	a, _ = answering(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			fmt.Fprint(w, `{"status":"ok"}`)
		} else if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
			c.Close()
		}
	})
	if f := runHi(t, a); f.Type != "error" || f.Error != "Fake Flash didn't answer: the connection broke. Its server was started outside Chimera: if it has stopped, Chimera starts its own at your next message." {
		t.Errorf("%+v", f)
	}
}
