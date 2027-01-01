package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestFakeEngineServer is not a test: an engine's command runs the test binary
// with "-test.run=^TestFakeEngineServer$ -- fake-engine <port> <log>", and this
// serves an OpenAI-style streaming chat API there until it's stopped.
func TestFakeEngineServer(t *testing.T) {
	args := flag.Args()
	if len(args) < 3 || args[0] != "fake-engine" {
		t.Skip("only runs as an engine for the other tests")
	}
	port, logPath := args[1], args[2]
	// It sees pictures when it's given a vision projector, as InferSSD's server does
	// (LLAMA_ARG_MMPROJ in its environment), unless the projector's name says it doesn't load.
	proj := os.Getenv("LLAMA_ARG_MMPROJ")
	sees := proj != "" && !strings.Contains(filepath.Base(proj), "noload")
	var stuck atomic.Bool // it had no room to compute once ("noroom" below)
	var atOnce atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"status":"ok"}`)) })
	mux.HandleFunc("GET /props", func(w http.ResponseWriter, r *http.Request) {
		// Each time it's asked, in a file of its own (requests.jsonl's last line is the last request).
		if f, err := os.OpenFile(logPath+".props", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			fmt.Fprintf(f, "%s %s\n", proj, os.Getenv("LLAMA_ARG_IMAGE_MAX_TOKENS"))
			f.Close()
		}
		window := 0
		if len(args) > 3 {
			window, _ = strconv.Atoi(args[3])
		}
		if most, _ := strconv.Atoi(os.Getenv("LLAMA_ARG_YARN_ORIG_CTX")); fileExists(logPath+".caps") && most > 0 {
			window = min(window, most) // a server that holds a chat to its model's trained length, whatever it's asked for
		}
		says := map[string]any{"modalities": map[string]any{"vision": sees, "audio": false}, "chat_template": strings.Repeat("{{ x }}", 1000),
			"default_generation_settings": map[string]any{"n_ctx": window}}
		if n, _ := strconv.Atoi(readText(logPath + ".places")); n > 0 { // it works on so many at once
			says["total_slots"] = n
		}
		json.NewEncoder(w).Encode(says)
	})
	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(args) > 3 {
			req["_context"] = args[3] // the window it was started with
		}
		if y := os.Getenv("LLAMA_ARG_ROPE_SCALING_TYPE"); y != "" { // a window past its model's own
			req["_stretch"] = y + " " + os.Getenv("LLAMA_ARG_ROPE_SCALE") + " " + os.Getenv("LLAMA_ARG_YARN_ORIG_CTX")
		}
		if proj != "" { // what its environment held
			req["_mmproj"], req["_image_max"] = proj, os.Getenv("LLAMA_ARG_IMAGE_MAX_TOKENS")
		}
		if n := atOnce.Add(1); n > 1 || fileExists(logPath+".places") {
			req["_at"] = n
		}
		defer atOnce.Add(-1)
		b, _ := json.Marshal(req)
		if f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			f.Write(append(b, '\n'))
			f.Close()
		}
		// A message's content is its words, or parts: pictures (JPEG data URLs) and words.
		words := func(c any) (string, int, string) {
			if s, ok := c.(string); ok {
				return s, 0, ""
			}
			var text strings.Builder
			pics, bad := 0, ""
			parts, _ := c.([]any)
			for _, p := range parts {
				pm, _ := p.(map[string]any)
				switch pm["type"] {
				case "text":
					s, _ := pm["text"].(string)
					text.WriteString(s)
				case "image_url":
					pics++
					iu, _ := pm["image_url"].(map[string]any)
					u, _ := iu["url"].(string)
					data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(u, "data:image/jpeg;base64,"))
					if !strings.HasPrefix(u, "data:image/jpeg;base64,") || err != nil {
						bad = "not a JPEG data URL"
					} else if _, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil {
						bad = "a picture that isn't a JPEG: " + err.Error()
					}
				default:
					bad = fmt.Sprintf("unsupported content[].type %v", pm["type"])
				}
			}
			return text.String(), pics, bad
		}
		last, lastPics := "", 0
		var since []string // what tools gave back since the newest message of yours
		var sincePics []int
		noted := ""
		sent := 0 // the request's characters, for a prompt as big as a real server would count it
		for _, m := range req["messages"].([]any) {
			mm := m.(map[string]any)
			if c, ok := mm["content"].(string); ok {
				sent += len(c)
			}
			text, pics, bad := words(mm["content"])
			switch {
			case bad != "":
				http.Error(w, `{"error":{"code":400,"message":"`+bad+`"}}`, 400)
				return
			case pics > 0 && !sees: // as llama.cpp's server says without a projector
				http.Error(w, `{"error":{"code":500,"message":"image input is not supported - hint: if this is unexpected, you may need to provide the mmproj","type":"server_error"}}`, 500)
				return
			}
			switch mm["role"] {
			case "user":
				if strings.HasPrefix(text, selfNotesMark) { // its own notes, to go on from (engine_notes.go)
					noted = " (I have my notes)"
					continue
				}
				last, lastPics, since, sincePics = text, pics, nil, nil
			case "tool":
				since, sincePics = append(since, text), append(sincePics, pics)
			}
		}
		inMemory := func(ollama string) bool { // whether that Ollama has a model in memory
			res, err := http.Get(ollama + "/api/ps")
			if err != nil {
				return true
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			return strings.Contains(string(b), `"name"`)
		}
		if to, ok := strings.CutPrefix(asTyped(last), "noroom refused "); ok && inMemory(to) { // "noroom" below, said before it begins to answer
			stuck.Store(true)
			http.Error(w, `{"error":{"code":500,"message":"Compute error.","type":"server_error"}}`, 500)
			return
		}
		fl := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(v any) { b, _ := json.Marshal(v); fmt.Fprintf(w, "data: %s\n\n", b); fl.Flush() }
		delta := func(k, v string) {
			send(map[string]any{"choices": []any{map[string]any{"delta": map[string]string{k: v}}}})
		}
		// "thinklong": a reply that fills its room while still thinking; asked to sum that up, it
		// does; given its summary, it answers (pickup.go).
		stop := func(reason string, completion int) {
			send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{}, "finish_reason": reason}}})
			send(map[string]any{"choices": []any{}, "usage": map[string]int{"prompt_tokens": sent / 3, "completion_tokens": completion},
				"timings": map[string]float64{"predicted_n": float64(completion), "predicted_per_second": 4}})
			fmt.Fprint(w, "data: [DONE]\n\n")
			fl.Flush()
		}
		// Asked to sum up a chat's middle (compact.go's summarizer, as a chat compacted by itself has
		// its engine do: engine_ladder.go), it writes a summary under its headings, saying whether it
		// was asked with its thinking off.
		if ms, _ := req["messages"].([]any); len(ms) > 0 {
			if first, _ := ms[0].(map[string]any); first["role"] == "system" {
				if c, _ := first["content"].(string); strings.HasPrefix(c, "You summarize the middle of a chat") {
					if os.Remove(logPath+".noroom") == nil { // its chip has no room for that, once
						stuck.Store(true)
						send(map[string]any{"error": map[string]any{"code": 500, "message": "Compute error.", "type": "server_error"}})
						return
					}
					kw, _ := req["chat_template_kwargs"].(map[string]any)
					off := kw != nil && kw["enable_thinking"] == false
					delta("content", fmt.Sprintf("## Goal\nKeep the long chat going (summed up with thinking off: %v).\n\n## Completed actions\n%s", off,
						strings.Repeat("The person sent long messages and the model answered each. ", 6)))
					stop("stop", 120)
					return
				}
			}
		}
		if stuck.Load() { // llama.cpp's Metal part does nothing more once a computation has failed, until its server is started anew
			send(map[string]any{"error": map[string]any{"code": 500, "message": "Compute error.", "type": "server_error"}})
			return
		}
		always := false // "onlythinks always": it stops after its thinking even when asked to carry on
		for _, m := range req["messages"].([]any) {
			if c, _ := m.(map[string]any)["content"].(string); strings.Contains(c, "onlythinks always") {
				always = true
			}
		}
		switch {
		case strings.HasPrefix(last, carryOnMark): // asked to carry on from its thinking (pickup.go)
			if always {
				delta("reasoning_content", "Still planning.")
				stop("stop", 6)
				return
			}
			delta("content", "Carrying on now.")
			stop("stop", 5)
			return
		case strings.HasPrefix(asTyped(last), "noroom "): // "noroom <an Ollama's address>": as long as that has a model in memory, its graphics chip has no room to compute; "noroom ever": it never has
			busy, f := true, strings.Fields(asTyped(last))
			if to := f[len(f)-1]; to != "ever" && to != "midway" {
				busy = inMemory(to)
			} else if to == "midway" {
				delta("content", "Half of it")
			}
			if busy {
				stuck.Store(true)
				send(map[string]any{"error": map[string]any{"code": 500, "message": "Compute error.", "type": "server_error"}})
				return
			}
			delta("content", "there was room")
			stop("stop", 3)
		case strings.HasPrefix(asTyped(last), "onlythinks"): // it plans, then stops with nothing done
			delta("reasoning_content", "Plan: write index.html, then check it with check_page.")
			stop("stop", 12)
			return
		case strings.HasPrefix(last, selfNotesAskMark): // asked to write down what it needs before room is made
			b, _ := json.Marshal(req["messages"])
			if words := string(b); strings.Contains(words, "./src/big.js") { // it has nothing to say
				stop("stop", 0)
				return
			} else if !strings.Contains(words, "const x400 = 400") {
				delta("content", "- what big.js held isn't here any more, so there's nothing to note of it")
			} else {
				delta("content", "- src/big.js holds x1 to x400\n- still to do: say what's in the folder")
			}
			stop("stop", 12)
			return
		case strings.HasPrefix(asTyped(last), "round and round"):
			for _, piece := range roundAndRound(4000) {
				if r.Context().Err() != nil {
					return
				}
				delta("content", piece)
			}
			stop("stop", 48000)
			return
		case strings.HasPrefix(last, pickUpAskMark):
			kw, _ := req["chat_template_kwargs"].(map[string]any)
			if kw == nil || kw["enable_thinking"] != false {
				delta("content", "(asked to sum up with its thinking on)")
			} else {
				delta("content", "SUMMARY: three rooms, the boss in the last one.")
			}
			stop("stop", 12)
			return
		case strings.HasPrefix(last, twinLineMark): // told what Remus found (twins_tools.go)
			delta("content", "You're there at eleven.")
			stop("stop", 8)
			return
		case strings.Contains(last, "as a careful reader who has to rely on it would"): // Remus
			delta("content", map[bool]string{true: `[]`, false: `[{"quote":"so you're there at ten","wrong":"nine and two hours make eleven","fix":"eleven"}]`}[strings.Contains(last, "These were found before")])
			stop("stop", 8)
			return
		case strings.HasPrefix(last, lastWordMark): // it has written as much as one reply can (engines.go)
			for _, m := range req["messages"].([]any) {
				if c, _ := m.(map[string]any)["content"].(string); strings.Contains(c, "and won't stop") { // it calls a tool all the same
					send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "more", "type": "function",
						"function": map[string]any{"name": "list_files", "arguments": "{}"}}}}}}})
					stop("tool_calls", 6)
					return
				}
			}
			delta("content", "The first half is done.")
			stop("stop", 6)
			return
		case strings.HasPrefix(last, pickUpLineMark):
			if kw, _ := req["chat_template_kwargs"].(map[string]any); kw["enable_thinking"] == true && strings.Contains(fmt.Sprint(req["messages"]), "thinklong always") { // it thinks its room full again
				delta("reasoning_content", strings.Repeat("Let me lay out the rooms, one by one. ", 300))
				stop("length", 4000)
				return
			}
			delta("content", "Here is the answer, from my summary.")
			stop("stop", 8)
			return
		case strings.HasPrefix(asTyped(last), "thinklong"):
			delta("reasoning_content", strings.Repeat("Let me lay out the rooms, one by one. ", 300))
			stop("length", 4000)
			return
		case strings.HasPrefix(asTyped(last), "echo "): // "echo <words>": it answers with the words
			if words, aloud := strings.CutPrefix(asTyped(last), "echo aloud "); aloud { // and it thinks first
				delta("reasoning_content", "I'll say that. ")
				delta("content", words)
			} else {
				delta("content", strings.TrimPrefix(asTyped(last), "echo "))
			}
			stop("stop", 10)
			return
		}
		if kw, _ := req["chat_template_kwargs"].(map[string]any); kw != nil && kw["enable_thinking"] == true {
			delta("reasoning_content", "think ")
			delta("reasoning_content", "hard. ")
		}
		// "use <tool> <argument>" asks for that tool, when it has tools: first the
		// call, and once it has what the call gave back, an answer quoting it.
		if _, has := req["tools"]; has {
			words := strings.TrimPrefix(asTyped(last), picturesGoneLine+"\n\n")
			if i := strings.Index(words, "\n\nAttached file"); i >= 0 {
				words = words[:i]
			}
			var calls []map[string]any
			var pause time.Duration
			arg := ""
			if f := strings.Fields(words); len(f) >= 2 && f[0] == "use" {
				arg = strings.Join(f[2:], " ")
				one := func(name string, args map[string]any) map[string]any {
					return map[string]any{"name": name, "args": args}
				}
				switch {
				case f[1] == "many" && len(since) == 0:
					for i := 0; i < toolCallsMax+10; i++ {
						calls = append(calls, one("read_file", map[string]any{"path": "notes.txt"}))
					}
				case f[1] == "steps" && len(since) < 5: // "use steps <tokens>": five rounds, each as long as that
					calls = append(calls, one("read_file", map[string]any{"path": "notes.txt", "start_line": len(since)%3 + 1}))
				case f[1] == "twice" && len(since) < 2:
					if len(since) == 0 {
						calls = append(calls, one("read_file", map[string]any{"path": "notes.txt", "start_line": "2"}))
					} else {
						calls = append(calls, one("list_files", map[string]any{}))
					}
				case f[1] == "list_files" && len(since) == 0:
					calls = append(calls, one("list_files", map[string]any{"path": arg}))
				case f[1] == "read_file" && len(since) == 0:
					calls = append(calls, one("read_file", map[string]any{"path": arg}))
				case f[1] == "read_all" && len(since) == 0:
					calls = append(calls, one("read_file", map[string]any{"path": arg, "max_lines": 2000}))
				case f[1] == "bigthen" && len(since) < 2: // "use bigthen <path>": all of it, then a listing
					if len(since) == 0 {
						calls = append(calls, one("read_file", map[string]any{"path": arg, "max_lines": 2000}))
					} else {
						calls = append(calls, one("list_files", map[string]any{}))
					}
				case f[1] == "thenbig" && len(since) < 3: // "use thenbig <path>": all of it, a listing, then all of it once more
					if len(since) == 1 {
						calls = append(calls, one("list_files", map[string]any{}))
					} else {
						calls = append(calls, one("read_file", map[string]any{"path": arg, "max_lines": 2000 - len(since)}))
					}
				case f[1] == "bigmany" && len(since) < 7: // "use bigmany <path>": all of it, seven times
					calls = append(calls, one("read_file", map[string]any{"path": arg, "max_lines": 2000 - len(since)}))
				case f[1] == "book" && len(since) < 2: // "use book <link>": it reads a page, then writes a document, with names of its own when that's asked for
					if len(since) == 0 {
						calls = append(calls, one("read_url", map[string]any{"url": f[2]}))
					} else {
						words := strings.Repeat("The planet Mars has two small moons, Phobos and Deimos, and nobody knows for how long. ", 4)
						if len(f) > 3 {
							words += "Nobody ever asked Erik Kravchenko why he had left Port Lisbon with Greta Holm in 1987."
						}
						calls = append(calls, one("write_file", map[string]any{"path": "book.docx", "content": words}))
					}
				case f[1] == "search_files" && len(since) == 0:
					calls = append(calls, one("search_files", map[string]any{"text": arg}))
				case f[1] == "look_at" && len(since) == 0:
					calls = append(calls, one("look_at", map[string]any{"path": arg, "question": "What colour is it?"}))
				case f[1] == "check_page" && len(since) == 0:
					calls = append(calls, one("check_page", map[string]any{"path": arg, "wait_seconds": 1}))
				case f[1] == "run_script" && len(since) == 0:
					calls = append(calls, one("run_script", map[string]any{"path": arg}))
				case f[1] == "write_file" && len(since) == 0 && len(f) >= 3:
					calls = append(calls, one("write_file", map[string]any{"path": f[2], "content": strings.Join(f[3:], " ") + "\n"}))
				case f[1] == "map" && len(since) < 2: // "use map of …": a page that reads what was looked up for it, then a listing
					if len(since) == 0 {
						calls = append(calls, one("write_file", map[string]any{"path": "index.html", "content": parksOnMap}))
					} else {
						calls = append(calls, one("list_files", map[string]any{}))
					}
				case f[1] == "edit_file" && len(since) == 0 && len(f) >= 3: // "use edit_file <path> <old> => <new>"
					old, put, _ := strings.Cut(strings.Join(f[3:], " "), " => ")
					calls = append(calls, one("edit_file", map[string]any{"path": f[2], "old_string": old, "new_string": put}))
				case f[1] == "ask_computer" && len(since) == 0:
					calls = append(calls, one("ask_computer", map[string]any{"task": arg}))
				case f[1] == "execute_blender_code" && len(since) == 0: // a tool of an open program's (programs_chat.go)
					calls = append(calls, one("execute_blender_code", map[string]any{"code": arg}))
				case f[1] == "web_search" && len(since) == 0:
					calls = append(calls, one("web_search", map[string]any{"query": arg}))
				case f[1] == "read_url" && len(since) == 0:
					calls = append(calls, one("read_url", map[string]any{"url": arg}))
				case f[1] == "onlyjobs" && len(since) == 0: // "use onlyjobs <JSON>": hand them out and answer
					calls = append(calls, one("start_jobs", map[string]any{"jobs": json.RawMessage(arg)}))
				case f[1] == "handover" && len(since) < 4: // "use handover <JSON>": in one turn a brief, the jobs, and a long file of its own; then wait
					if len(since) == 0 {
						brief := "brief.md"
						if _, past, ok := strings.Cut(arg, `"brief":"`); ok { // it goes elsewhere: "use handover [{…,"brief":"~/Downloads/brief.md"}]"
							brief, _, _ = strings.Cut(past, `"`)
						}
						calls = append(calls, one("write_file", map[string]any{"path": brief, "content": "Two towers.\n"}),
							one("start_jobs", map[string]any{"jobs": json.RawMessage(arg)}), one("write_file", map[string]any{"path": "site.css", "content": "a{}\n"}))
						pause = 1500 * time.Millisecond
					} else {
						calls = append(calls, one("job_results", map[string]any{"wait_seconds": 60, "wait_for": "all"}))
					}
				case f[1] == "hunt" && len(since) < 4: // "use hunt <JSON>": in one turn pictures to find, a brief and the jobs; then wait
					if len(since) == 0 {
						calls = append(calls, one("find_pictures", map[string]any{"pictures": []string{"Harbor Tower"}}),
							one("write_file", map[string]any{"path": "brief.md", "content": "Two towers.\n"}), one("start_jobs", map[string]any{"jobs": json.RawMessage(arg)}))
						if strings.Contains(arg, "LONG") { // and then a long file of its own
							calls = append(calls, one("write_file", map[string]any{"path": "site.css", "content": "a{}\n"}))
							pause = 1500 * time.Millisecond
						}
					} else {
						calls = append(calls, one("job_results", map[string]any{"wait_seconds": 60, "wait_for": "all"}))
					}
				case f[1] == "results" && len(since) == 0: // "use results": wait for the chat's jobs, then answer
					calls = append(calls, one("job_results", map[string]any{"wait_seconds": 60}))
				case f[1] == "jobs" && len(since) < 3: // "use jobs <JSON>": hand them out, write, wait, answer
					switch len(since) {
					case 0:
						calls = append(calls, one("start_jobs", map[string]any{"jobs": json.RawMessage(arg)}))
					case 1:
						calls = append(calls, one("write_file", map[string]any{"path": "body.py", "content": "import bpy\n"}))
					default:
						calls = append(calls, one("job_results", map[string]any{"wait_seconds": 60}))
					}
				case f[1] == "jobsgrow" && len(since) < 3: // "use jobsgrow <JSON>": hand them out, read a big file whole, wait, answer
					switch len(since) {
					case 0:
						calls = append(calls, one("start_jobs", map[string]any{"jobs": json.RawMessage(arg)}))
					case 1:
						calls = append(calls, one("read_file", map[string]any{"path": "src/big.js", "max_lines": 2000}))
					default:
						calls = append(calls, one("job_results", map[string]any{"wait_seconds": 60}))
					}
				case f[1] == "make_game" && len(since) < 3: // "use make_game <assets JSON>": ask, write, wait, answer
					switch len(since) {
					case 0:
						var list json.RawMessage // and nothing that stands after it, such as a skill's notes
						json.NewDecoder(strings.NewReader(arg)).Decode(&list)
						calls = append(calls, one("make_assets", map[string]any{"assets": list}))
					case 1:
						calls = append(calls, one("write_file", map[string]any{"path": "game.html", "content": "<!doctype html><title>game</title>\n"}))
					default:
						calls = append(calls, one("asset_status", map[string]any{"wait_seconds": 60}))
					}
				}
			}
			if f := strings.Fields(words); len(f) == 3 && f[0] == "use" && f[1] == "page" && len(since) == 0 { // "use page <pieces>": it writes a page of so many pieces
				call := func(tc map[string]any) {
					send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{tc}}}}})
				}
				delta("content", "I'll write the page now.")
				call(map[string]any{"index": 0, "id": "page", "type": "function", "function": map[string]any{"name": "write_file", "arguments": `{"path": "page.html", "content": "<!doctype html>`}})
				n, _ := strconv.Atoi(f[2])
				for i := range n {
					if r.Context().Err() != nil {
						return
					}
					call(map[string]any{"index": 0, "function": map[string]any{"arguments": fmt.Sprintf("p%d ", i)}})
				}
				call(map[string]any{"index": 0, "function": map[string]any{"arguments": `"}`}})
				stop("tool_calls", n)
				return
			}
			if len(calls) > 0 {
				delta("content", "Let me look.")
				for i, c := range calls {
					args, _ := json.Marshal(c["args"])
					half := len(args) / 2
					call := func(fn map[string]any, head bool) {
						tc := map[string]any{"index": i, "function": fn}
						if head {
							tc["id"], tc["type"] = fmt.Sprintf("call_%d_%d", len(since), i), "function"
						}
						send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{tc}}}}})
					}
					call(map[string]any{"name": c["name"], "arguments": string(args[:half])}, true)
					if i == len(calls)-1 && pause > 0 { // the last one takes long to write
						time.Sleep(pause)
						if strings.Contains(arg, "BREAK") { // or its server dies as it does
							return
						}
					}
					call(map[string]any{"arguments": string(args[half:])}, false)
				}
				send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{}, "finish_reason": "tool_calls"}}})
				prompt, wrote := 100, 7
				if f := strings.Fields(asTyped(last)); len(f) >= 2 && f[0] == "use" && (f[1] == "bigthen" || f[1] == "thenbig" || f[1] == "bigmany" || f[1] == "jobsgrow") {
					prompt = sent / 3 // as a real server counts the whole chat it read
				} else if len(f) >= 3 && f[1] == "steps" {
					wrote, _ = strconv.Atoi(f[2])
				}
				send(map[string]any{"choices": []any{}, "usage": map[string]int{"prompt_tokens": prompt, "completion_tokens": wrote},
					"timings": map[string]float64{"predicted_n": 7, "predicted_per_second": 4}})
				fmt.Fprint(w, "data: [DONE]\n\n")
				fl.Flush()
				return
			}
			if len(since) > 0 {
				var b strings.Builder
				for i, s := range since {
					first, _, _ := strings.Cut(s, "\n")
					b.WriteString("[" + first + "] ")
					if sincePics[i] > 0 { // a picture came with what it gave back
						fmt.Fprintf(&b, "[+%d picture] ", sincePics[i])
					}
				}
				delta("content", "Tool said: "+strings.TrimSpace(b.String())+noted)
				send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{}, "finish_reason": "stop"}}})
				send(map[string]any{"choices": []any{}, "usage": map[string]int{"prompt_tokens": 200, "completion_tokens": 5},
					"timings": map[string]float64{"predicted_n": 5, "predicted_per_second": 4}})
				fmt.Fprint(w, "data: [DONE]\n\n")
				fl.Flush()
				return
			}
		}
		if strings.Contains(last, "slow") {
			for i := 0; i < 600; i++ {
				select {
				case <-r.Context().Done():
					return
				case <-time.After(20 * time.Millisecond):
				}
				delta("content", "w ")
			}
		}
		delta("content", "Hello ")
		delta("content", "there.")
		if lastPics > 0 {
			delta("content", fmt.Sprintf(" I see %s.", countOf(lastPics, "picture", "pictures")))
		}
		send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{}, "finish_reason": "stop"}}})
		send(map[string]any{"choices": []any{}, "usage": map[string]int{"prompt_tokens": 12, "completion_tokens": 4},
			"timings": map[bool]map[string]float64{false: {"predicted_n": 4, "predicted_per_second": 3.82},
				true: {"predicted_n": 200, "predicted_per_second": 3.82, "prompt_n": 2700, "prompt_per_second": 800}}[strings.Contains(last, "stands in a warehouse")]}) // it's being timed (timing_test.go)
		fmt.Fprint(w, "data: [DONE]\n\n")
		fl.Flush()
	})
	srv := &http.Server{Addr: "127.0.0.1:" + port, Handler: mux}
	_ = srv.ListenAndServe()
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// engineApp is an app whose engines.json has one engine, "fake", run by this test binary.
func engineApp(t *testing.T, edit func(*EngineSpec)) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "requests.jsonl")
	spec := EngineSpec{ID: "fake", Name: "Fake Flash", Port: freePort(t), Context: 32768, MaxTokens: 8192,
		Command:  []string{os.Args[0], "-test.run=^TestFakeEngineServer$", "--", "fake-engine", "{port}", logPath},
		Thinking: []string{"off", "low", "medium", "high", "max"}, DefaultThinking: "high", StartSeconds: 30}
	if edit != nil {
		edit(&spec)
	}
	b, _ := json.Marshal([]EngineSpec{spec})
	if err := os.WriteFile(filepath.Join(dir, "engines.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	a := NewApp(dir, 0, 0, "http://127.0.0.1:1")
	t.Cleanup(a.engines.StopAll)
	return a, logPath
}

// asTyped is a message as the person wrote it (with its files' note): what was
// sent, without the line on the room left that Chimera adds to the newest one, the
// line on the jobs earlier replies left going (carriedLine), and the date and time
// every message of a chat with a start ends with (timeLine).
func asTyped(s string) string {
	if i := strings.LastIndex(s, "\n\n[Chimera: "); i >= 0 && strings.HasSuffix(s, "]") {
		s = s[:i]
	}
	if i := strings.LastIndex(s, "\n\n[Chimera: jobs your earlier replies "); i >= 0 && strings.HasSuffix(s, "]") && !strings.Contains(s[i+2:], "\n") {
		s = s[:i]
	}
	if i := strings.LastIndex(s, "\n\n[Chimera: you run on "); i >= 0 && strings.HasSuffix(s, "]") { // the person's computers (network_line.go)
		s = s[:i]
	}
	if i := strings.LastIndex(s, "\n\n[Chimera: on the person's computer it's "); i >= 0 && strings.HasSuffix(s, "]") && !strings.Contains(s[i+2:], "\n") {
		s = s[:i]
	}
	return s
}

// readText is what a file holds, "" for one that isn't there.
func readText(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

func lastRequest(t *testing.T, logPath string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	var req map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &req); err != nil {
		t.Fatal(err)
	}
	return req
}

func TestAnEngineStartsWhenAChatNeedsItAndStopsWhenAsked(t *testing.T) {
	a, logPath := engineApp(t, nil)
	if v := a.engines.Views(); len(v) != 1 || v[0].Status != "stopped" || v[0].Model != "engine:fake" {
		t.Fatalf("before: %+v", v)
	}
	var evs []genEvent
	final := a.engines.Run(context.Background(), "fake", []ChatMessage{{Role: "user", Content: "hi"}}, "high", func(e genEvent) { evs = append(evs, e) })
	if final.Type != "done" || final.Tokens != 4 || final.PromptTokens != 12 || final.TokPerSec != 3.82 || !final.Local {
		t.Fatalf("final: %+v", final)
	}
	var content, thinking string
	assigned := false
	for _, e := range evs {
		content += e.Content
		thinking += e.Thinking
		if e.Type == "assigned" && e.Model == "Fake Flash" && e.Local {
			assigned = true
		}
	}
	if content != "Hello there." || thinking != "think hard. " || !assigned {
		t.Fatalf("content %q thinking %q assigned %v", content, thinking, assigned)
	}
	req := lastRequest(t, logPath)
	if req["reasoning_effort"] != "high" || req["chat_template_kwargs"].(map[string]any)["enable_thinking"] != true || req["stream"] != true {
		t.Fatalf("request: %v", req)
	}
	if mt := req["max_tokens"].(float64); mt <= 0 || mt > 8192 {
		t.Fatalf("max_tokens %v", mt)
	}
	v := a.engines.Views()[0]
	if v.Status != "ready" || v.External {
		t.Fatalf("after a reply: %+v", v)
	}
	a.engines.Stop("fake")
	if v := a.engines.Views()[0]; v.Status != "stopped" {
		t.Fatalf("after stop: %+v", v)
	}
	a.engines.mu.Lock()
	p := a.engines.specs[0].Port
	a.engines.mu.Unlock()
	if portBusy(p) {
		t.Fatal("the server is still listening after Stop")
	}
}

// An engine taken out of engines.json while its server runs has no row and no Stop button any more, so the idle
// stop ends it, as it ends any other (it tried every second, and its memory was gone until Chimera quit).
func TestAnEngineTakenOutOfTheFileStillStops(t *testing.T) {
	a, _ := engineApp(t, nil)
	if final := a.engines.Run(context.Background(), "fake", []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {}); final.Type != "done" {
		t.Fatalf("final: %+v", final)
	}
	a.engines.mu.Lock()
	p := a.engines.specs[0].Port
	a.engines.engines["fake"].lastUsed = time.Now().Add(-24 * time.Hour)
	a.engines.mu.Unlock()
	if err := os.WriteFile(filepath.Join(a.dataDir, "engines.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if v := a.engines.Views(); len(v) != 0 || !portBusy(p) {
		t.Fatalf("it should be off the list with its server still up: %+v", v)
	}
	go a.engines.idleLoop()
	defer a.Quit()
	for end := time.Now().Add(10 * time.Second); portBusy(p); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("its server runs on")
		}
	}
	if st, _ := a.engines.StatusOf("fake"); st != "stopped" {
		t.Errorf("status %q", st)
	}
}

func TestThinkingLevelsBecomeTheRightFields(t *testing.T) {
	s := EngineSpec{Thinking: []string{"off", "low", "high"}, DefaultThinking: "low"}
	for level, want := range map[string]string{"off": `{"chat_template_kwargs":{"enable_thinking":false}}`,
		"high": `{"chat_template_kwargs":{"enable_thinking":true},"reasoning_effort":"high"}`,
		"":     `{"chat_template_kwargs":{"enable_thinking":true},"reasoning_effort":"low"}`,
		"max":  `{}`} { // not one it takes: nothing is sent
		body := map[string]any{}
		s.thinkingFields(level, body)
		b, _ := json.Marshal(body)
		if string(b) != want {
			t.Errorf("%q: %s, want %s", level, b, want)
		}
	}
	s.ThinkingOff = "no_think" // a template that knows a word for it instead
	for level, want := range map[string]string{"off": `{"chat_template_kwargs":{"enable_thinking":false,"reasoning_effort":"no_think"}}`,
		"high": `{"chat_template_kwargs":{"enable_thinking":true},"reasoning_effort":"high"}`} {
		body := map[string]any{}
		s.thinkingFields(level, body)
		if b, _ := json.Marshal(body); string(b) != want {
			t.Errorf("%q with a word for off: %s, want %s", level, b, want)
		}
	}
	none := map[string]any{}
	EngineSpec{}.thinkingFields("high", none)
	if len(none) != 0 {
		t.Errorf("an engine that doesn't think got %v", none)
	}
}

func TestStoppingAReplyEndsItAndTheNextOneStillRuns(t *testing.T) {
	a, _ := engineApp(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan genEvent, 1)
	go func() {
		got <- a.engines.Run(ctx, "fake", []ChatMessage{{Role: "user", Content: "slow please"}}, "off", func(genEvent) {})
	}()
	time.Sleep(1500 * time.Millisecond)
	cancel()
	select {
	case f := <-got:
		if f.Type != "cancelled" {
			t.Fatalf("stopped reply: %+v", f)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancelling didn't end the reply")
	}
	f := a.engines.Run(context.Background(), "fake", []ChatMessage{{Role: "user", Content: "again"}}, "off", func(genEvent) {})
	if f.Type != "done" {
		t.Fatalf("next reply: %+v", f)
	}
}

func TestAServerAlreadyRunningIsUsedButNotStopped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.Write([]byte("ok"))
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	port, _ := strconv.Atoi(srv.URL[strings.LastIndex(srv.URL, ":")+1:])
	a, _ := engineApp(t, func(s *EngineSpec) { s.Port = port; s.Command = []string{"/nonexistent/should-not-run"} })
	if err := a.engines.Start(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	if v := a.engines.Views()[0]; v.Status != "ready" || !v.External {
		t.Fatalf("%+v", v)
	}
	a.engines.Stop("fake")
	if res, err := http.Get(srv.URL + "/health"); err != nil || res.StatusCode != 200 {
		t.Fatal("Stop took down a server Chimera didn't start")
	}
}

func TestAnEngineWhoseDriveIsGoneSaysSo(t *testing.T) {
	a, _ := engineApp(t, func(s *EngineSpec) {
		s.ModelPaths = []string{"/Volumes/NoSuchDrive/model.gguf"}
		s.Command = append(s.Command, "{model}")
	})
	if v := a.engines.Views()[0]; v.Status != "missing" || !strings.Contains(v.Error, "NoSuchDrive") {
		t.Fatalf("%+v", v)
	}
	f := a.engines.Run(context.Background(), "fake", []ChatMessage{{Role: "user", Content: "hi"}}, "", func(genEvent) {})
	if f.Type != "error" || !strings.Contains(f.Error, "can't find the model") {
		t.Fatalf("%+v", f)
	}
}

// What's wrong with engines.json is said on the page, with the line to look at. The engines from before stay meanwhile.
func TestAMistakeInEnginesJSONIsSaid(t *testing.T) {
	a, _ := engineApp(t, nil)
	file := filepath.Join(a.dataDir, "engines.json")
	right, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	write := func(list string) {
		t.Helper()
		at = at.Add(time.Second)
		if err := errors.Join(os.WriteFile(file, []byte(list), 0o644), os.Chtimes(file, at, at)); err != nil {
			t.Fatal(err)
		}
	}
	const stay, none = " Until that's put right, its engines stay as they were.", " Until that's put right, none of its engines are here."
	for list, want := range map[string]string{
		"[\n {\"id\": \"x\",\n  \"port\": 80\n  \"command\": [\"x\"]}\n]": "There's a mistake in engines.json, near line 4.",
		"[\n {\"id\": \"x\", \"note\": \"two\nlines\"}\n]":                "There's a mistake in engines.json, near line 2.",
		"[\n {\"id\": \"x\"}\n":                                           "There's a mistake in engines.json, near line 2.",
		"[\n {\"id\": \"x\"},\n {\"id\": \"y\",\n  \"port\": \"80\"}\n]":  "There's a mistake in engines.json, near line 4, at \"port\".",
		"{\"engines\": []}": "There's a mistake in engines.json, near line 1.",
		"":                  "There's a mistake in engines.json, near line 1.",
	} {
		write(list)
		if got := a.buildState(); got.EnginesSay != want+stay || len(got.Engines) != 1 {
			t.Errorf("%q: %q, and %d engines", list, got.EnginesSay, len(got.Engines))
		}
		if got := NewApp(a.dataDir, 0, 0, "http://127.0.0.1:1").engines.FileSays(); got != want+none {
			t.Errorf("%q as Chimera starts: %q", list, got)
		}
	}
	write(string(right))
	if got := a.buildState(); got.EnginesSay != "" || len(got.Engines) != 1 {
		t.Errorf("put right: %q, and %d engines", got.EnginesSay, len(got.Engines))
	}
	if runtime.GOOS != "windows" && os.Getuid() != 0 { // one it may not read, and then may again
		write(string(right))
		for _, c := range []struct {
			mode os.FileMode
			want string
		}{{0, "Chimera can't read engines.json: permission denied." + stay}, {0o644, ""}} {
			if err := os.Chmod(file, c.mode); err != nil {
				t.Fatal(err)
			}
			if got := a.buildState(); got.EnginesSay != c.want || len(got.Engines) != 1 {
				t.Errorf("mode %o: %q, and %d engines", c.mode, got.EnginesSay, len(got.Engines))
			}
		}
	}

	// One that can't be an engine is named, and the others are there.
	var specs []EngineSpec
	if err := json.Unmarshal(right, &specs); err != nil {
		t.Fatal(err)
	}
	for want, edit := range map[string]func(*EngineSpec){
		"“Mine” in engines.json is left out: its id can only have small letters, digits, dots and dashes, up to 48 of them.": func(s *EngineSpec) { s.ID = "My Model" },
		"“Mine” in engines.json is left out: another one before it has its id.":                                              func(s *EngineSpec) { s.ID = "fake" },
		"“Mine” in engines.json is left out: it has no command.":                                                             func(s *EngineSpec) { s.Command = nil },
		"“mine” in engines.json is left out: it needs a port, from 1 to 65535.":                                              func(s *EngineSpec) { s.Name, s.Port = "", 0 },
		"An engine in engines.json is left out: it has no id.":                                                               func(s *EngineSpec) { s.ID, s.Name = "", "" },
	} {
		mine := specs[0]
		mine.ID, mine.Name = "mine", "Mine"
		edit(&mine)
		b, _ := json.Marshal([]EngineSpec{specs[0], mine})
		write(string(b))
		if got := a.buildState(); got.EnginesSay != want || len(got.Engines) != 1 {
			t.Errorf("%q, want %q; %d engines", got.EnginesSay, want, len(got.Engines))
		}
	}
	b, _ := json.Marshal([]EngineSpec{{Name: "One"}, specs[0], {ID: "two"}})
	write(string(b))
	if got, want := a.engines.FileSays(), "“One” in engines.json is left out: it has no id. “two” in engines.json is left out: it has no command."; got != want {
		t.Errorf("two of them: %q", got)
	}

	// A cable pair with the id of one isn't in that file.
	write(string(right))
	if err := os.WriteFile(filepath.Join(a.dataDir, "pairs.json"), []byte(`{"pairs":[{"id":"fake","name":"A pair","port":8090,"model":"/nowhere/a.gguf"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	again := NewApp(a.dataDir, 0, 0, "http://127.0.0.1:1")
	if len(again.cable.engineSpecs()) != 1 || len(again.engines.Views()) != 1 || again.engines.FileSays() != "" {
		t.Errorf("beside a pair: %+v, %q", again.engines.Views(), again.engines.FileSays())
	}
}

// An engine that goes from the list just as it's gone through is left out, and nothing worse comes of it.
func TestAnEngineGoesWhileTheyreListed(t *testing.T) {
	a, _ := engineApp(t, func(s *EngineSpec) { s.Lend = true })
	file := filepath.Join(a.dataDir, "engines.json")
	aside, done := file+".aside", make(chan struct{})
	go func() {
		defer close(done)
		for end := time.Now().Add(time.Second); time.Now().Before(end); {
			_, _ = os.Rename(file, aside), os.Rename(aside, file)
		}
	}()
	for {
		select {
		case <-done:
			if len(a.engines.Views()) != 1 || len(a.engines.Models()) != 1 || len(a.engines.Lent()) != 1 {
				t.Error("it's back, and isn't listed")
			}
			return
		default:
			a.engines.Views()
			a.engines.Models()
			a.engines.Lent()
		}
	}
}

func TestEngineModelsAreNamedEngineColonID(t *testing.T) {
	for in, want := range map[string]string{"engine:deepseek-v4.1-flash": "deepseek-v4.1-flash", "engine:Bad ID": "", "gemma4:12b": "", "engine:": ""} {
		id, ok := engineID(in)
		if (want != "") != ok || (ok && id != want) {
			t.Errorf("%q: %q %v", in, id, ok)
		}
	}
}

// waitFinal waits for a generation to end and returns its last event.
func waitFinal(t *testing.T, gen *generation) genEvent {
	t.Helper()
	replay, ch := gen.Subscribe()
	if ch == nil {
		return replay[len(replay)-1]
	}
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				gen.mu.Lock()
				f := *gen.final
				gen.mu.Unlock()
				return f
			}
			if ev.Type == "done" || ev.Type == "error" || ev.Type == "cancelled" {
				time.Sleep(100 * time.Millisecond) // saveResult runs right after
				return ev
			}
		case <-time.After(90 * time.Second):
			t.Fatal("the reply never finished")
		}
	}
}

func TestAChatWithAnEngineIsSavedWithItsThinking(t *testing.T) {
	a, logPath := engineApp(t, nil)
	gen, err := a.gens.Start(chatReq{Message: "first question", Model: "engine:fake", Thinking: "medium"})
	if err != nil {
		t.Fatal(err)
	}
	if f := waitFinal(t, gen); f.Type != "done" {
		t.Fatalf("%+v", f)
	}
	sess, err := a.sessions.Get(gen.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(sess.Messages) != 2 {
		t.Fatalf("%d messages", len(sess.Messages))
	}
	m := sess.Messages[1]
	if m.Status != "" || m.Content != "Hello there." || m.Thinking != "think hard. " || m.Model != "Fake Flash" || m.ThinkLevel != "medium" ||
		m.Tokens != 4 || m.TokPerSec != 3.82 || !m.Local || m.PromptTokens != 12 {
		t.Fatalf("%+v", m)
	}
	if lastRequest(t, logPath)["reasoning_effort"] != "medium" {
		t.Fatal("the thinking level wasn't sent")
	}

	// Write the last reply again: still two messages, the same question.
	gen2, err := a.gens.Start(chatReq{SessionID: sess.ID, Regenerate: true, Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitFinal(t, gen2)
	sess, _ = a.sessions.Get(sess.ID)
	if len(sess.Messages) != 2 || sess.Messages[0].Content != "first question" || sess.Messages[1].ThinkLevel != "off" || sess.Messages[1].Thinking != "" {
		t.Fatalf("after regenerate: %+v", sess.Messages)
	}
	msgs := lastRequest(t, logPath)["messages"].([]any)
	if len(msgs) != 2 || msgs[0].(map[string]any)["role"] != "system" || asTyped(msgs[1].(map[string]any)["content"].(string)) != "first question" {
		t.Fatalf("regenerate sent %v", msgs)
	}

	// A follow-up, then change the first message: what came after it goes.
	gen3, _ := a.gens.Start(chatReq{SessionID: sess.ID, Message: "second", Model: "engine:fake"})
	waitFinal(t, gen3)
	zero := 0
	gen4, err := a.gens.Start(chatReq{SessionID: sess.ID, Message: "first, changed", Model: "engine:fake", EditAt: &zero})
	if err != nil {
		t.Fatal(err)
	}
	waitFinal(t, gen4)
	sess, _ = a.sessions.Get(sess.ID)
	if len(sess.Messages) != 2 || sess.Messages[0].Content != "first, changed" || sess.Title != "first, changed" {
		t.Fatalf("after edit: title %q %+v", sess.Title, sess.Messages)
	}
	one := 1
	if _, err := a.gens.Start(chatReq{SessionID: sess.ID, Message: "x", Model: "engine:fake", EditAt: &one}); err == nil {
		t.Fatal("editing a reply (not your message) should be refused")
	}
}

func TestAChatRenamedByHandKeepsItsTitle(t *testing.T) {
	a, _ := engineApp(t, nil)
	gen, _ := a.gens.Start(chatReq{Message: "hello", Model: "engine:fake"})
	waitFinal(t, gen)
	if _, err := a.sessions.Edit(gen.sessionID, func(s *Session) { s.Title, s.Named = "My title", true }); err != nil {
		t.Fatal(err)
	}
	zero := 0
	gen2, _ := a.gens.Start(chatReq{SessionID: gen.sessionID, Message: "changed", Model: "engine:fake", EditAt: &zero})
	waitFinal(t, gen2)
	if s, _ := a.sessions.Get(gen.sessionID); s.Title != "My title" {
		t.Fatalf("title %q", s.Title)
	}
}

func TestAWindowThatOpensTheChatLaterIsToldWhenThinkingBegan(t *testing.T) {
	gen := &generation{id: "g1", sessionID: "s1", status: "running", subs: map[chan genEvent]struct{}{}}
	gen.emit(genEvent{Type: "delta", Content: "", Thinking: "first thought. "})
	time.Sleep(20 * time.Millisecond)
	gen.emit(genEvent{Type: "delta", Thinking: "second. "})
	replay, ch := gen.Subscribe()
	if ch == nil {
		t.Fatal("a running reply should give a channel")
	}
	var d *genEvent
	for i := range replay {
		if replay[i].Type == "delta" {
			d = &replay[i]
		}
	}
	if d == nil || d.Thinking != "first thought. second. " || d.ThinkAt == "" {
		t.Fatalf("replay: %+v", replay)
	}
	at, err := time.Parse(time.RFC3339Nano, d.ThinkAt)
	if err != nil || time.Since(at) < 20*time.Millisecond || time.Since(at) > 5*time.Second {
		t.Fatalf("think_at %q: %v", d.ThinkAt, err)
	}
	quiet := &generation{id: "g2", status: "running", subs: map[chan genEvent]struct{}{}}
	quiet.emit(genEvent{Type: "delta", Content: "no thinking"})
	if r, _ := quiet.Subscribe(); r[len(r)-1].ThinkAt != "" {
		t.Fatal("a reply that never thought has no think_at")
	}
}

func TestTheContextSliderKeepsItsSettingApartAndRestartsTheServer(t *testing.T) {
	a, logPath := engineApp(t, func(s *EngineSpec) { s.Command = append(s.Command, "{context}") })
	jsonPath := filepath.Join(a.dataDir, "engines.json")
	before, _ := os.ReadFile(jsonPath)
	msgs := []ChatMessage{{Role: "user", Content: "hi"}}
	if f := a.engines.Run(context.Background(), "fake", msgs, "off", func(genEvent) {}); f.Type != "done" {
		t.Fatalf("%+v", f)
	}
	if got := lastRequest(t, logPath)["_context"]; got != "32768" {
		t.Fatalf("started with %v", got)
	}
	v, err := a.engines.SetContext("fake", 65536)
	if err != nil {
		t.Fatal(err)
	}
	if v.Context != 65536 || v.BaseContext != 32768 || v.RunningContext != 32768 || len(v.ContextSteps) == 0 {
		t.Fatalf("after setting: %+v", v)
	}
	if after, _ := os.ReadFile(jsonPath); string(after) != string(before) {
		t.Fatal("engines.json was rewritten")
	}
	if b, _ := os.ReadFile(filepath.Join(a.dataDir, "engine-settings.json")); !strings.Contains(string(b), "65536") {
		t.Fatalf("setting not kept: %s", b)
	}
	var statuses []string
	f := a.engines.Run(context.Background(), "fake", msgs, "off", func(e genEvent) {
		if e.Type == "status" {
			statuses = append(statuses, e.Reason)
		}
	})
	if f.Type != "done" {
		t.Fatalf("the reply that restarted the server ended %+v", f)
	}
	req := lastRequest(t, logPath)
	if req["_context"] != "65536" {
		t.Fatalf("not restarted with the new window: %v", req["_context"])
	}
	if mt := req["max_tokens"].(float64); mt < 50000 { // far over engines.json's 8,192: the room the 64K window leaves
		t.Fatalf("a window set by hand should let the answer use the room left: max_tokens %v", mt)
	}
	if !strings.Contains(strings.Join(statuses, " | "), "Restarting Fake Flash with a 64K-token window (it had 32K)") {
		t.Fatalf("statuses: %v", statuses)
	}
	if v := a.engines.Views()[0]; v.RunningContext != 65536 {
		t.Fatalf("%+v", v)
	}
	// Back to what engines.json says: the setting goes.
	if _, err := a.engines.SetContext("fake", 32768); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(a.dataDir, "engine-settings.json")); strings.Contains(string(b), "fake") {
		t.Fatalf("setting kept after going back: %s", b)
	}
	for _, bad := range []int{100, 4 << 20} {
		if _, err := a.engines.SetContext("fake", bad); err == nil {
			t.Errorf("%d tokens accepted", bad)
		}
	}
	if _, err := a.engines.SetContext("nope", 65536); err == nil {
		t.Error("an unknown engine accepted")
	}
}

func TestTheModelsOwnWindowIsReadFromItsGGUF(t *testing.T) {
	dir := t.TempDir()
	var b bytes.Buffer
	w := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	str := func(s string) { w(uint64(len(s))); b.WriteString(s) }
	b.WriteString("GGUF")
	w(uint32(3))
	w(uint64(0)) // tensors
	w(uint64(4)) // key-values
	str("general.architecture")
	w(uint32(8))
	str("deepseek41")
	str("tokenizer.ggml.tokens") // an array of strings before the answer
	w(uint32(9))
	w(uint32(8))
	w(uint64(3))
	for _, tok := range []string{"a", "bb", "ccc"} {
		str(tok)
	}
	str("deepseek41.rope.freq_base")
	w(uint32(6))
	w(float32(10000))
	str("deepseek41.context_length")
	w(uint32(4))
	w(uint32(1048576))
	good := filepath.Join(dir, "m.gguf")
	os.WriteFile(good, b.Bytes(), 0o644)
	if n := ggufContextLength(good); n != 1048576 {
		t.Fatalf("read %d", n)
	}
	cut := filepath.Join(dir, "cut.gguf")
	os.WriteFile(cut, b.Bytes()[:b.Len()-6], 0o644)
	plain := filepath.Join(dir, "x.bin")
	os.WriteFile(plain, []byte("not a model at all"), 0o644)
	for _, p := range []string{cut, plain, filepath.Join(dir, "missing.gguf")} {
		if n := ggufContextLength(p); n != 0 {
			t.Errorf("%s: %d", filepath.Base(p), n)
		}
	}
}

// Chimera tells the model which model it is, where it runs, its window, that it has
// no tools and how to hand over files, the same way on every turn (so the server can
// keep what it read), and how much room the reply has after the newest message only.
func TestTheModelIsToldWhereItRunsAndHowMuchRoomItHas(t *testing.T) {
	a, logPath := engineApp(t, nil)
	gen, err := a.gens.Start(chatReq{Message: "first question", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	req := lastRequest(t, logPath)
	msgs := req["messages"].([]any)
	if len(msgs) != 2 || msgs[0].(map[string]any)["role"] != "system" {
		t.Fatalf("sent %v", msgs)
	}
	note := msgs[0].(map[string]any)["content"].(string)
	// A new chat's note (version 2, chat_notes.go): the room line gives the window's
	// size, so the note doesn't, and a Context change leaves it as it was.
	for _, want := range []string{"You are Fake Flash, running on this person's own computer through Chimera", "how big your context window is",
		toolsSentenceFacts + ": list_files", "edit_file changes part of a text file", "make_assets has Chimera make pictures for a page", "web_search searches the web", "your tools can read them", "Earlier messages may still end with the line they were first sent with",
		"in backticks alone on the line just above it (like `src/main.js`)", "For files the person needs, write them."} {
		if !strings.Contains(note, want) {
			t.Errorf("the note lacks %q:\n%s", want, note)
		}
	}
	if _, ok := req["tools"]; !ok {
		t.Fatal("the request didn't offer the tools")
	}
	firstSent := msgs[1].(map[string]any)["content"].(string)
	room := regexp.MustCompile(`^first question\n\n\[Chimera: on the person's computer it's [^\n\]]+\.\]\n\n\[Chimera: this chat now takes about ([\d,]+) of your 32,768-token window\. Each step of your reply can use up to ([\d,]+) tokens, thinking included; it's cut off after that\.\]$`)
	user := msgs[1].(map[string]any)["content"].(string)
	m := room.FindStringSubmatch(user)
	if m == nil {
		t.Fatalf("the message went as %q", user)
	}
	if m[2] != fmtNum(int(req["max_tokens"].(float64))) {
		t.Fatalf("the line says up to %s, max_tokens is %v", m[2], req["max_tokens"])
	}
	st, _ := a.sessions.Get(gen.sessionID)
	withTools := estimateTokens(note) + kitOf(st.Start).tokens()
	if took, _ := strconv.Atoi(strings.ReplaceAll(m[1], ",", "")); took < withTools || took > withTools+400 {
		t.Fatalf("the chat takes about %d by the line, the note and the tools alone %d", took, withTools)
	}

	// The next turn: the same note, the earlier message with the line it went with (so
	// the server can keep what it read), the newest with its own.
	gen2, err := a.gens.Start(chatReq{SessionID: gen.sessionID, Message: "second question", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen2)
	msgs = lastRequest(t, logPath)["messages"].([]any)
	if len(msgs) != 4 || msgs[0].(map[string]any)["content"] != note {
		t.Fatalf("the note changed between turns, so the server would read the chat again: %v", msgs)
	}
	if got := msgs[1].(map[string]any)["content"]; got != firstSent {
		t.Fatalf("an earlier message went as %q, first as %q", got, firstSent)
	}
	if got := msgs[3].(map[string]any)["content"].(string); asTyped(got) != "second question" || got == "second question" {
		t.Fatalf("the newest message went as %q", got)
	}
	sess, _ := a.sessions.Get(gen.sessionID)
	for _, sm := range sess.Messages {
		if strings.Contains(sm.Content, "[Chimera:") {
			t.Fatalf("the chat keeps the line: %q", sm.Content)
		}
	}
	if v := a.engines.Views()[0]; v.NoteTokens != estimateTokens(note)+roomLineTokens+kitOf(st.Start).tokens() || !v.Tools {
		t.Fatalf("the page counts %d tokens for the note and the tools (tools %v)", v.NoteTokens, v.Tools)
	}

	// no_note: the chat goes as it is (the tools still go with it).
	b, logB := engineApp(t, func(s *EngineSpec) { s.NoNote = true })
	if f := b.engines.Run(context.Background(), "fake", []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {}); f.Type != "done" {
		t.Fatalf("%+v", f)
	}
	if msgs := lastRequest(t, logB)["messages"].([]any); len(msgs) != 1 || msgs[0].(map[string]any)["content"] != "hi" {
		t.Fatalf("with no_note sent %v", msgs)
	}
	if v := b.engines.Views()[0]; v.NoteTokens != b.startKit(32768, false).tokens() {
		t.Fatalf("with no_note the page counts %d", v.NoteTokens)
	}

	// "tools": false: the note as before tools, no tools offered, and an earlier
	// message as typed (the line on the newest only).
	c, logC := engineApp(t, func(s *EngineSpec) { off := false; s.Tools = &off })
	g1, err := c.gens.Start(chatReq{Message: "first question", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, c, g1)
	g2, err := c.gens.Start(chatReq{SessionID: g1.sessionID, Message: "second question", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, c, g2)
	req = lastRequest(t, logC)
	msgs = req["messages"].([]any)
	plain := msgs[0].(map[string]any)["content"].(string)
	if _, ok := req["tools"]; ok || !strings.Contains(plain, "You have no tools") || !strings.Contains(plain, "that note is all you get of them") ||
		!strings.Contains(plain, "The person's newest message ends with a line from Chimera") || strings.Contains(plain, "list_files") {
		t.Fatalf("without tools the request went with tools %v and the note:\n%s", req["tools"], plain)
	}
	if s, _ := c.sessions.Get(g1.sessionID); msgs[1].(map[string]any)["content"] != "first question\n\n"+s.Messages[0].TimeLine || s.Messages[0].TimeLine == "" {
		t.Fatalf("without tools an earlier message went as %q (with the date and time it was sent, and no room line)", msgs[1].(map[string]any)["content"])
	}
	if v := c.engines.Views()[0]; v.NoteTokens != estimateTokens(plain)+roomLineTokens || v.Tools {
		t.Fatalf("without tools the page counts %d (tools %v)", v.NoteTokens, v.Tools)
	}
	if s, _ := c.sessions.Get(g1.sessionID); s.Messages[0].RoomLine != "" {
		t.Fatalf("without tools the message kept its line: %q", s.Messages[0].RoomLine)
	}
}
