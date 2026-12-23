package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestFakeCablePrograms is not a test: a cable test's stand-ins for llama.cpp's programs run the
// test binary with "-test.run=^TestFakeCablePrograms$ -- fake-llama|fake-layers <log> <args>".
// The layer server answers each line it's sent with "OK <its port>"; the stand-in llama-server
// reaches it as llama.cpp's does (from GGML_RPC_BIND's address when it's set), says hello, and
// then answers chats, stopping when the layer server goes.
func TestFakeCablePrograms(t *testing.T) {
	args := flag.Args()
	if len(args) < 2 || (args[0] != "fake-llama" && args[0] != "fake-layers" && args[0] != "fake-llama-alone") {
		t.Skip("only runs as a stand-in for llama.cpp's programs")
	}
	logPath, rest := args[1], args[2:]
	opt := func(name string) string {
		for i := 0; i+1 < len(rest); i++ {
			if rest[i] == name {
				return rest[i+1]
			}
		}
		return ""
	}
	logLine := func(v map[string]any) {
		b, _ := json.Marshal(v)
		if f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			f.Write(append(b, '\n'))
			f.Close()
		}
	}
	if args[0] == "fake-layers" {
		host, port := opt("-H"), opt("-p")
		ln, err := net.Listen("tcp", net.JoinHostPort(host, port))
		if err != nil {
			fmt.Println("can't listen:", err)
			os.Exit(1)
		}
		logLine(map[string]any{"listening": ln.Addr().String()})
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					logLine(map[string]any{"got": strings.TrimSpace(line)})
					fmt.Fprintf(c, "OK %s\n", port)
				}
			}(c)
		}
	}
	rpc, bind := opt("--rpc"), os.Getenv("GGML_RPC_BIND")
	if args[0] == "fake-llama-alone" { // llama.cpp that couldn't reach the layers: it says so and goes on alone
		fmt.Printf("Failed to connect to %s\n", rpc)
		mux := http.NewServeMux()
		mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"status":"ok"}`)) })
		_ = (&http.Server{Addr: "127.0.0.1:" + opt("--port"), Handler: mux}).ListenAndServe()
		return
	}
	d := net.Dialer{Timeout: 5 * time.Second}
	if bind != "" {
		d.LocalAddr = &net.TCPAddr{IP: net.ParseIP(bind)}
	}
	conn, err := d.Dial("tcp", rpc)
	if err != nil {
		fmt.Println("Failed to connect to", rpc, err)
		os.Exit(1)
	}
	fmt.Fprintf(conn, "HELLO %s\n", opt("-ts"))
	br := bufio.NewReader(conn)
	reply, err := br.ReadString('\n')
	if err != nil {
		fmt.Println("no reply from the layer server:", err)
		os.Exit(1)
	}
	logLine(map[string]any{"rpc": rpc, "bind": bind, "ts": opt("-ts"), "model": opt("-m"), "ctx": opt("-c"), "reply": strings.TrimSpace(reply)})
	if lv, _ := strconv.Atoi(opt("-lv")); lv >= 4 { // as llama.cpp says where the layers went: only at -lv 4 or more (its default is 3)
		fmt.Printf("load_tensors:   RPC0[%s] model buffer size =    12.00 MiB\n", rpc)
	}
	go func() { // the layer server going away ends it, as llama.cpp's does
		_, _ = io.Copy(io.Discard, br)
		fmt.Println("the layer server went away")
		os.Exit(3)
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"status":"ok"}`)) })
	mux.HandleFunc("GET /props", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"modalities":{"vision":false}}`)) })
	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		send := func(v any) {
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "data: %s\n\n", b)
			fl.Flush()
		}
		send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": "Both halves say hi."}}}})
		send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{}, "finish_reason": "stop"}}})
		send(map[string]any{"choices": []any{}, "usage": map[string]int{"prompt_tokens": 9, "completion_tokens": 4},
			"timings": map[string]float64{"predicted_n": 4, "predicted_per_second": 30.1}})
		fmt.Fprint(w, "data: [DONE]\n\n")
		fl.Flush()
	})
	_ = (&http.Server{Addr: "127.0.0.1:" + opt("--port"), Handler: mux}).ListenAndServe()
}

// fakeLlamaPrograms puts stand-ins for llama-server and the layer server in dir. A llama-server
// that binds itself (bindsItself) has GGML_RPC_BIND in its file, as the local build does.
func fakeLlamaPrograms(t *testing.T, dir, logPath string, binds bool) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(kind string) string {
		return fmt.Sprintf("#!/bin/sh\nexec %q -test.run='^TestFakeCablePrograms$' -- %s %q \"$@\"\n", os.Args[0], kind, logPath)
	}
	server := run("fake-llama")
	if binds {
		server = "#!/bin/sh\n# sends from the address in GGML_RPC_BIND\n" + strings.TrimPrefix(server, "#!/bin/sh\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "llama-server"), []byte(server), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ggml-rpc-server"), []byte(run("fake-layers")), 0o755); err != nil {
		t.Fatal(err)
	}
}

// testGGUF writes a small GGUF model: its header, then its tensors (F32, zeros). split gives a
// split model's part number and count (0 for one file).
type testTensor struct {
	name  string
	elems int
}

func testGGUF(t *testing.T, path, arch, name, size string, ctx, splitNo, splitCount int, tensors []testTensor) int64 {
	t.Helper()
	var b bytes.Buffer
	w := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	str := func(s string) { w(uint64(len(s))); b.WriteString(s) }
	type kv struct {
		k string
		f func()
	}
	kvs := []kv{
		{"general.architecture", func() { w(uint32(8)); str(arch) }},
		{"general.name", func() { w(uint32(8)); str(name) }},
		{"general.size_label", func() { w(uint32(8)); str(size) }},
		{"general.alignment", func() { w(uint32(4)); w(uint32(32)) }},
		{arch + ".context_length", func() { w(uint32(4)); w(uint32(ctx)) }},
		{"tokenizer.ggml.tokens", func() {
			w(uint32(9))
			w(uint32(8))
			w(uint64(3))
			str("a")
			str("bb")
			str("ccc")
		}},
		{"tokenizer.ggml.token_type", func() {
			w(uint32(9))
			w(uint32(5))
			w(uint64(3))
			w(int32(1))
			w(int32(1))
			w(int32(3))
		}},
	}
	if splitCount > 0 {
		kvs = append(kvs, kv{"split.no", func() { w(uint32(2)); w(uint16(splitNo)) }}, kv{"split.count", func() { w(uint32(2)); w(uint16(splitCount)) }})
	}
	b.WriteString("GGUF")
	w(uint32(3))
	w(uint64(len(tensors)))
	w(uint64(len(kvs)))
	for _, x := range kvs {
		str(x.k)
		x.f()
	}
	var off uint64
	var data int64
	for _, tn := range tensors {
		str(tn.name)
		w(uint32(1))
		w(uint64(tn.elems))
		w(uint32(0)) // F32
		w(off)
		n := uint64(tn.elems * 4)
		n = (n + 31) / 32 * 32
		off += n
		data += int64(n)
	}
	for b.Len()%32 != 0 {
		b.WriteByte(0)
	}
	b.Write(make([]byte, off))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return data
}

// A model's size, what goes on the GPUs and what stays in the host's memory, from its headers.
func TestAModelsLayoutIsReadFromItsGGUF(t *testing.T) {
	dir := t.TempDir()
	one := filepath.Join(dir, "Tiny-Q8_0.gguf")
	all := testGGUF(t, one, "qwen4exp", "Tiny-Test", "35B-A3B", 4096, 0, 0, []testTensor{
		{"token_embd.weight", 64}, {"blk.0.attn_q.weight", 256}, {"per_layer_token_embd.weight", 1024}, {"blk.1.attn_q.weight", 256}, {"output.weight", 64}})
	l, parts, err := readGGUFModel(one)
	if err != nil {
		t.Fatal(err)
	}
	if l.Arch != "qwen4exp" || l.Name != "Tiny-Test" || l.Context != 4096 || l.Tensors != 5 || l.Parts != 1 || len(parts) != 1 {
		t.Fatalf("layout: %+v %v", l, parts)
	}
	if l.Bytes != all || l.InputBytes != (64+1024)*4 || l.gpuBytes() != (256+256+64)*4 || l.Params != 64+256+1024+256+64 {
		t.Fatalf("sizes: %+v (all %d)", l, all)
	}
	if l.paramsB() != 35 {
		t.Fatalf("params: %v", l.paramsB())
	}
	counted := round1(float64(l.Params) / 1e9)
	for label, want := range map[string]float64{"8x7B": counted, "256x23B": counted, "135M": 0.1, "": counted, "1.5B": 1.5, "35B-A3B": 35} {
		x := l
		x.SizeLabel = label
		if got := x.paramsB(); got != want {
			t.Errorf("size label %q: %v, want %v", label, got, want)
		}
	}
	// The name's size first: Qwen4 35B's own file says 256x23B.
	for name, want := range map[string]float64{"Qwen4-35B-A3B-Uncensored": 35, "Llama-3.1-8B-Instruct": 8, "SmolLM2 135M": 0.1, "Mixtral-8x7B": counted} {
		x := l
		x.Name, x.SizeLabel = name, "256x23B"
		if got := x.paramsB(); got != want {
			t.Errorf("name %q: %v, want %v", name, got, want)
		}
	}
	if mt := modelTitle(l, one); mt != "Tiny-Test Q8_0" {
		t.Fatalf("title %q", mt)
	}

	// A model split in two: read as one, from its first part.
	p1, p2 := filepath.Join(dir, "Big-Q4_K_M-00001-of-00002.gguf"), filepath.Join(dir, "Big-Q4_K_M-00002-of-00002.gguf")
	a := testGGUF(t, p1, "llama", "Big", "7B", 8192, 0, 2, []testTensor{{"token_embd.weight", 64}, {"blk.0.attn_q.weight", 512}})
	b := testGGUF(t, p2, "llama", "Big", "7B", 8192, 1, 2, []testTensor{{"blk.1.attn_q.weight", 512}, {"output.weight", 64}})
	l, parts, err = readGGUFModel(p1)
	if err != nil || len(parts) != 2 || l.Parts != 2 || l.Bytes != a+b || l.InputBytes != 64*4 || l.Tensors != 4 {
		t.Fatalf("split: %+v %v %v", l, parts, err)
	}
	if _, _, err := readGGUFModel(p2); err == nil || !strings.Contains(err.Error(), "pick its first part") {
		t.Fatalf("a second part: %v", err)
	}
	os.Remove(p2)
	if _, _, err := readGGUFModel(p1); err == nil || !strings.Contains(err.Error(), "isn't beside it") {
		t.Fatalf("a missing part: %v", err)
	}
	bad := filepath.Join(dir, "bad.gguf")
	os.WriteFile(bad, []byte("GGUF but not really"), 0o644)
	if _, _, err := readGGUFModel(bad); err == nil {
		t.Fatal("a broken file read")
	}
}

// cableApps is two computers of one network, FX2 and FX1, joined by a pretend cable (both on
// 127.0.0.1, each its own listener) with stand-ins for llama.cpp's programs, that have found
// each other at the two ends of it.
type cableApps struct {
	hub        *Hub
	a, b       *App // a hosts pairs (FX2), b holds layers (FX1)
	aLog, bLog string
}

func newCableApps(t *testing.T, binds bool, programs func(dir string, who string)) *cableApps {
	t.Helper()
	// Away from the ports of engines that really run here, and from those the system hands out: another test's server that
	// was given one of these answered for a stand-in that had ended.
	was, wasLayers, ports := pairPortFirst, pairLayersPort, freePorts(t, 8)
	pairPortFirst, pairLayersPort = ports, ports+5
	t.Cleanup(func() { pairPortFirst, pairLayersPort = was, wasLayers })
	t.Setenv("HOME", t.TempDir()) // no real Ollama store or llama.cpp build is read
	t.Setenv("OLLAMA_MODELS", t.TempDir())
	hub := helperTestHub(t)
	srv := httptest.NewServer(hub.routes())
	t.Cleanup(srv.Close)
	ca := &cableApps{hub: hub}
	mk := func(id, name, tok string) (*App, string) {
		dir := t.TempDir()
		app := NewApp(dir, 0, 0, "http://127.0.0.1:1")
		app.updateConfig(func(c *Config) {
			c.HubAddress, c.Token, c.DeviceName, c.Owner, c.DeviceID = srv.URL, tok, name, "Sam", id
		})
		hub.mu.Lock()
		hub.st.Devices[id] = &hubDevice{ID: id, Name: name, Owner: "Sam", Token: tok, lastSeen: time.Now()}
		hub.tokens[tok] = id
		hub.mu.Unlock()
		logPath := filepath.Join(dir, "programs.jsonl")
		if programs != nil {
			programs(dir, id)
		} else {
			fakeLlamaPrograms(t, filepath.Join(dir, "llama.cpp"), logPath, binds)
		}
		app.cable.addrsF = func() []cableAddr { return []cableAddr{{IP: "127.0.0.1", Iface: "bridge0"}} }
		app.cable.port = ports + 6
		if id == "b" {
			app.cable.port++
		}
		t.Cleanup(app.cable.Stop)
		t.Cleanup(app.engines.StopAll)
		return app, logPath
	}
	ca.a, ca.aLog = mk("a", "FX2", "tok-a")
	ca.b, ca.bLog = mk("b", "FX1", "tok-b")
	ca.meet(t)
	return ca
}

// meet has each computer say what cable it has, hear the other's, and find it at the other end.
func (ca *cableApps) meet(t *testing.T) {
	t.Helper()
	for _, x := range []*App{ca.a, ca.b, ca.a, ca.b} {
		x.cable.askAgain()
		x.cable.tick()
		x.node.heartbeat()
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		ca.a.cable.askAgain()
		ca.a.cable.tick()
		ca.b.cable.askAgain()
		ca.b.cable.tick()
		_, okA := ca.a.cable.peer("b")
		_, okB := ca.b.cable.peer("a")
		if okA && okB {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("they never found each other: %v %v", okA, okB)
		}
	}
}

func readLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	b, _ := os.ReadFile(path)
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(l), &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

// tinyModel puts a small model in a folder of the computer's and adds the folder.
func tinyModel(t *testing.T, a *App) string {
	t.Helper()
	dir := filepath.Join(a.dataDir, "my-models")
	p := filepath.Join(dir, "Tiny-Test-Q8_0.gguf")
	testGGUF(t, p, "qwen4exp", "Tiny-Test", "1B", 65536, 0, 0, []testTensor{
		{"token_embd.weight", 64}, {"per_layer_token_embd.weight", 1024}, {"blk.0.attn_q.weight", 256}, {"blk.1.attn_q.weight", 256}, {"output.weight", 64}})
	a.cable.mu.Lock()
	a.cable.st.Folders = append(a.cable.st.Folders, dir)
	a.cable.mu.Unlock()
	return p
}

// Nothing answers at the other end (Chimera was just quit there): that's said in words, not in the network's.
func TestNoAnswerOverTheCableIsSaidInWords(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	p := cablePeerSeen{ip: "127.0.0.1", port: 1, from: "127.0.0.1", hello: pairHello{ID: "b", Name: "FX1"}}
	const want = "FX1 didn't answer over the cable. Is Chimera open there?"
	if err := a.cable.ask(t.Context(), p, "POST", "/pair/layers", nil, nil, time.Second); err == nil || err.Error() != want {
		t.Errorf("asked for its memory: %v", err)
	}
	if _, err := programSize(t.Context(), a.cable, p, "llama-server"); err == nil || err.Error() != want {
		t.Errorf("asked for a program: %v", err)
	}
}

// The two computers of a pair run one model: FX2's server with FX1's layer server holding part
// of the layers, reached over the cable straight from the cable's address when the llama-server
// can (bindsItself), else through Chimera passing its connection on. FX1 lends none of its own
// models meanwhile, the network sees both sides of the pair, and FX1 lets the layers go when
// FX2's server stops.
func TestACablePairRunsOneModelOnTwoComputers(t *testing.T) {
	for _, binds := range []bool{true, false} {
		t.Run(fmt.Sprintf("binds=%v", binds), func(t *testing.T) {
			ca := newCableApps(t, binds, nil)
			a, b := ca.a, ca.b
			// FX1 hasn't lent its memory yet: the pair can be set up, but isn't offered or started.
			model := tinyModel(t, a)
			ctx := context.Background()
			var m PairModel
			for _, x := range a.cable.Models(ctx) {
				if x.Path == model {
					m = x
				}
			}
			if m.Name != "Tiny-Test Q8_0" || m.GPUBytes != (256+256+64)*4 || m.InputBytes != (64+1024)*4 || m.From != "folder" || m.Context != 65536 {
				t.Fatalf("the model: %+v", m)
			}
			spec, err := a.cable.AddPair(ctx, pairRequest{Model: model, Peer: "b", Share: 40})
			if err != nil {
				t.Fatal(err)
			}
			if spec.ID != "tiny-test-q8-0-pair" || spec.Name != "Tiny-Test Q8_0 (FX2 + FX1)" || spec.Context != 32768 || !spec.Lend || !spec.ByNameOnly || spec.Port < pairPortFirst {
				t.Fatalf("the pair: %+v", spec)
			}
			if _, err := a.cable.AddPair(ctx, pairRequest{Model: model, Peer: "b", Share: 40}); err == nil || !strings.Contains(err.Error(), "already") {
				t.Fatalf("the same pair twice: %v", err)
			}
			es, ok := a.engines.Spec(spec.ID)
			if strings.HasSuffix(es.Note, ".") { // the page goes on after it, with a full stop of its own
				t.Errorf("its note ends in a full stop: %q", es.Note)
			}
			if !ok || es.Pair == nil || es.Pair.Peer != "b" || !slices.Contains(es.Command, "40,60") || !slices.Contains(es.Command, "{rpc}") {
				t.Fatalf("its engine: %+v", es)
			}
			if ok, why := a.cable.helperReady("b"); ok || !strings.Contains(why, "hasn't turned on") {
				t.Fatalf("FX1 before it lends its memory: %v %q", ok, why)
			}
			if slices.ContainsFunc(a.engines.Lent(), func(mi ModelInfo) bool { return mi.Name == spec.ID }) {
				t.Fatal("lent before FX1 lends its memory")
			}
			final := a.engines.Run(ctx, spec.ID, []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {})
			if final.Type != "error" || !strings.Contains(final.Error, "Lend this computer's memory over the cable") {
				t.Fatalf("started without FX1's yes: %+v", final)
			}

			// FX1 lends an engine of its own to the network, until its memory holds FX2's layers.
			spare, _ := json.Marshal([]EngineSpec{{ID: "spare", Name: "Spare", Command: []string{"true"}, Port: freePort(t), Lend: true}})
			if err := os.WriteFile(filepath.Join(b.dataDir, "engines.json"), spare, 0o644); err != nil {
				t.Fatal(err)
			}
			if !hasModel(b.node.lentModels(), "spare") {
				t.Fatalf("FX1 lends %v", b.node.lentModels())
			}

			// FX1 lends its memory: the pair is offered to the network and runs.
			b.cable.setLend(true)
			a.cable.askAgain()
			a.cable.tick()
			if ok, why := a.cable.helperReady("b"); !ok {
				t.Fatalf("FX1 after it lends its memory: %q", why)
			}
			lent := slices.IndexFunc(a.engines.Lent(), func(mi ModelInfo) bool { return mi.Name == spec.ID })
			if lent < 0 || !a.engines.Lent()[lent].ByNameOnly {
				t.Fatalf("not lent by name: %+v", a.engines.Lent())
			}
			var said []string
			final = a.engines.Run(ctx, spec.ID, []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(e genEvent) {
				if e.Type == "status" {
					said = append(said, e.Reason)
				}
			})
			if final.Type != "done" {
				t.Fatalf("the reply: %+v (told %q)", final, said)
			}
			if !slices.Contains(said, "Asking FX1 to hold 40% of the layers…") {
				t.Fatalf("what it said: %q", said)
			}
			var layers, server map[string]any
			for _, l := range readLines(t, ca.bLog) {
				if l["listening"] != nil {
					layers = l
				}
			}
			for _, l := range readLines(t, ca.aLog) {
				if l["rpc"] != nil {
					server = l
				}
			}
			if layers == nil || server == nil {
				t.Fatalf("the programs: %v %v", readLines(t, ca.bLog), readLines(t, ca.aLog))
			}
			_, port, _ := net.SplitHostPort(layers["listening"].(string))
			if server["ts"] != "40,60" || server["reply"] != "OK "+port || server["model"] != model || server["ctx"] != "32768" {
				t.Fatalf("llama-server: %v (layers %v)", server, layers)
			}
			if binds && (server["rpc"] != "127.0.0.1:"+port || server["bind"] != "127.0.0.1") {
				t.Fatalf("straight over the cable: %v", server)
			}
			if !binds && (server["rpc"] == "127.0.0.1:"+port || server["bind"] != "") {
				t.Fatalf("passed on by Chimera: %v", server)
			}
			got := false
			for _, l := range readLines(t, ca.bLog) {
				got = got || l["got"] == "HELLO 40,60"
			}
			if !got {
				t.Fatalf("the layer server never heard from it: %v", readLines(t, ca.bLog))
			}

			// FX1 holds FX2's layers: its own models are paused, and the network sees the two as one.
			if h := b.cable.Holding(); h != "FX2" {
				t.Fatalf("FX1 holds %q", h)
			}
			if ms := b.node.lentModels(); len(ms) != 0 {
				t.Fatalf("FX1 lends %v beside the layers", ms)
			}
			if why := b.node.nothingToLend(); !strings.Contains(why, "holding FX2's layers") {
				t.Fatalf("FX1 says %q", why)
			}
			a.node.heartbeat()
			b.node.heartbeat()
			a.node.heartbeat()
			var host, helper []PairView
			for _, d := range a.node.devices() {
				if d.ID == "a" {
					host = d.Pairs
				}
				if d.ID == "b" {
					helper = d.Pairs
					if len(d.Cable) != 1 || !d.Cable[0].LendsMemory || len(d.Cable[0].Peers) != 1 || d.Cable[0].Peers[0].Name != "FX2" {
						t.Fatalf("FX1's cable as the network sees it: %+v", d.Cable)
					}
				}
			}
			if len(host) != 1 || host[0].Role != "host" || host[0].State != "ready" || host[0].Peer != "b" || host[0].Share != 40 || host[0].Model != "Tiny-Test Q8_0" || !host[0].Lent {
				t.Fatalf("FX2's pair as the network sees it: %+v", host)
			}
			if len(helper) != 1 || helper[0].Role != "helper" || helper[0].State != "holding" || helper[0].Peer != "a" || helper[0].PeerName != "FX2" {
				t.Fatalf("FX1's side as the network sees it: %+v", helper)
			}

			// FX2's server stops: FX1 lets the layers go, and lends its own engine again.
			a.engines.Stop(spec.ID)
			for end := time.Now().Add(15 * time.Second); b.cable.Holding() != ""; time.Sleep(50 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatal("FX1 still holds the layers")
				}
			}
			if !hasModel(b.node.lentModels(), "spare") {
				t.Fatalf("FX1 lends %v after letting go", b.node.lentModels())
			}
			if !binds {
				a.cable.mu.Lock()
				n := len(a.cable.hosting)
				a.cable.mu.Unlock()
				if n != 0 {
					t.Fatalf("FX2 still passes connections on: %d", n)
				}
			}

			// FX1 takes its memory back: the pair isn't offered, and doesn't start.
			b.cable.setLend(false)
			a.cable.askAgain()
			a.cable.tick()
			if slices.ContainsFunc(a.engines.Lent(), func(mi ModelInfo) bool { return mi.Name == spec.ID }) {
				t.Fatal("still lent")
			}
			if v := a.cable.hostView(spec); v.Why == "" || v.State != "stopped" {
				t.Fatalf("FX2's pair now: %+v", v)
			}
			if err := a.cable.RemovePair(spec.ID); err != nil {
				t.Fatal(err)
			}
			if _, ok := a.engines.Spec(spec.ID); ok {
				t.Fatal("its engine is still there")
			}
		})
	}
}

// A pair's server that couldn't reach the layers at the other end goes on loading the whole model
// here, as llama.cpp does: it's stopped, and FX1 lets the layers go.
func TestAPairThatCantReachItsLayersIsStopped(t *testing.T) {
	ca := newCableApps(t, true, nil)
	a, b := ca.a, ca.b
	b.cable.setLend(true)
	a.cable.askAgain()
	a.cable.tick()
	alone := fmt.Sprintf("#!/bin/sh\n# GGML_RPC_BIND\nexec %q -test.run='^TestFakeCablePrograms$' -- fake-llama-alone %q \"$@\"\n", os.Args[0], ca.aLog)
	if err := os.WriteFile(filepath.Join(a.dataDir, "llama.cpp", "llama-server"), []byte(alone), 0o755); err != nil {
		t.Fatal(err)
	}
	spec, err := a.cable.AddPair(context.Background(), pairRequest{Model: tinyModel(t, a), Peer: "b", Share: 40})
	if err != nil {
		t.Fatal(err)
	}
	final := a.engines.Run(context.Background(), spec.ID, []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {})
	if final.Type != "error" || !strings.Contains(final.Error, "couldn't reach FX1's layers over the cable (Failed to connect to") {
		t.Fatalf("a server on its own: %+v", final)
	}
	if v := engineView(t, a, spec.ID); v.Status != "error" {
		t.Fatalf("its engine: %+v", v)
	}
	for end := time.Now().Add(15 * time.Second); b.cable.Holding() != ""; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("FX1 still holds the layers")
		}
	}
	// llama.cpp's own line for where the layers went, and the ones that say it couldn't.
	dir := t.TempDir()
	log := filepath.Join(dir, "x.log")
	os.WriteFile(log, []byte("llama_model_load: x\nload_tensors:   RPC0[169.254.37.164:50052] model buffer size = 14694.00 MiB\nload_tensors: Metal model buffer size = 19849.00 MiB\n"), 0o644)
	if !pairUsesLayers(log) || pairStartTrouble(log) != "" {
		t.Fatal("a server with its layers on the other computer")
	}
	os.WriteFile(log, []byte("load_tensors: Metal model buffer size = 35000.00 MiB\n"), 0o644)
	if pairUsesLayers(log) {
		t.Fatal("a server with all of it here")
	}
	for _, l := range []string{"Failed to connect to 169.254.37.164:50052", "Cannot send from GGML_RPC_BIND=169.254.1.1", "RPC server version mismatch: 3.0.0"} {
		os.WriteFile(log, []byte("x\n"+l+"\ny\n"), 0o644)
		if got := pairStartTrouble(log); got != l {
			t.Errorf("%q read as %q", l, got)
		}
	}
}

// Only a computer of the network, at the other end of the cable, may ask a computer for its
// layers, models or programs; anyone there may ask who it is.
func TestTheCableListenerAnswersOnlyItsNetwork(t *testing.T) {
	ca := newCableApps(t, true, nil)
	ca.b.cable.setLend(true)
	base := fmt.Sprintf("http://127.0.0.1:%d", ca.b.cable.port)
	resp, err := http.Get(base + "/pair/hello")
	if err != nil {
		t.Fatal(err)
	}
	var h pairHello
	json.NewDecoder(resp.Body).Decode(&h)
	resp.Body.Close()
	if h.ID != "b" || h.Name != "FX1" || !h.LendsMemory || !h.Layers || !h.Server {
		t.Fatalf("hello: %+v", h)
	}
	for _, who := range []string{"", "zz"} { // nobody, and a stranger
		for _, path := range []string{"/pair/layers", "/pair/ping", "/pair/layers/stop"} {
			req, _ := http.NewRequest("POST", base+path, strings.NewReader("{}"))
			if who != "" {
				req.Header.Set("X-Chimera-Device", who)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != 403 || !strings.Contains(string(b), "at the other end of the cable") {
				t.Errorf("%q asking %s: %d %s", who, path, resp.StatusCode, b)
			}
		}
		for _, path := range []string{"/pair/models", "/pair/file?key=x&part=0", "/pair/program/llama-server"} {
			req, _ := http.NewRequest("GET", base+path, nil)
			if who != "" {
				req.Header.Set("X-Chimera-Device", who)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 403 {
				t.Errorf("%q asking %s: %d", who, path, resp.StatusCode)
			}
		}
	}
	// A computer that isn't online in the network now is refused too.
	ca.hub.mu.Lock()
	ca.hub.st.Devices["a"].lastSeen = time.Now().Add(-time.Hour)
	ca.hub.mu.Unlock()
	ca.b.node.heartbeat()
	req, _ := http.NewRequest("POST", base+"/pair/layers", strings.NewReader("{}"))
	req.Header.Set("X-Chimera-Device", "a")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatalf("an offline computer asking: %d", resp.StatusCode)
	}
}

// A model on the computer at the other end is copied here over the cable, going on from where a
// copy stopped, every stretch checked against what was sent; one of Ollama's, whose name is its
// digest, is checked whole, and a file that isn't what its name says is refused.
func TestAModelIsCopiedOverTheCable(t *testing.T) {
	ca := newCableApps(t, true, nil)
	a, b := ca.a, ca.b
	dir := filepath.Join(b.dataDir, "my-models")
	p1, p2 := filepath.Join(dir, "Big-Q4_K_M-00001-of-00002.gguf"), filepath.Join(dir, "Big-Q4_K_M-00002-of-00002.gguf")
	testGGUF(t, p1, "llama", "Big", "7B", 8192, 0, 2, []testTensor{{"token_embd.weight", 64}, {"blk.0.attn_q.weight", 300000}})
	testGGUF(t, p2, "llama", "Big", "7B", 8192, 1, 2, []testTensor{{"blk.1.attn_q.weight", 300000}, {"output.weight", 64}})
	// Something in it, so a stretch copied wrong would show.
	for _, p := range []string{p1, p2} {
		f, _ := os.OpenFile(p, os.O_WRONLY, 0)
		f.WriteAt(bytes.Repeat([]byte(filepath.Base(p)), 1000), 5000)
		f.Close()
	}
	b.cable.mu.Lock()
	b.cable.st.Folders = []string{dir}
	b.cable.mu.Unlock()
	var key string
	for _, m := range b.cable.Models(context.Background()) {
		if m.Path == p1 {
			key = m.Key
		}
	}
	if key == "" {
		t.Fatalf("FX1's models: %+v", b.cable.Models(context.Background()))
	}
	// Half of the first part is here already, from a copy that stopped.
	want1, _ := os.ReadFile(p1)
	dest := filepath.Join(a.cable.pairModelsDir(), "big-q4-k-m")
	os.MkdirAll(dest, 0o755)
	os.WriteFile(filepath.Join(dest, filepath.Base(p1)+".part"), want1[:len(want1)/2], 0o644)
	j, err := a.cable.CopyModel("b", key)
	if err != nil {
		t.Fatal(err)
	}
	done := waitCableJob(t, a, j.ID)
	if done.State != "done" || done.Path != filepath.Join(dest, filepath.Base(p1)) {
		t.Fatalf("the copy: %+v", done)
	}
	for _, p := range []string{p1, p2} {
		want, _ := os.ReadFile(p)
		got, err := os.ReadFile(filepath.Join(dest, filepath.Base(p)))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s copied wrong (%v)", filepath.Base(p), err)
		}
	}
	found := false
	for _, m := range a.cable.Models(context.Background()) {
		found = found || (m.From == "copied" && m.Path == done.Path && m.Name == "Big Q4_K_M")
	}
	if !found {
		t.Fatalf("not listed here: %+v", a.cable.Models(context.Background()))
	}
	a.cable.DismissJob(j.ID)

	// One of Ollama's: its file's name is its SHA-256, checked once it's here; this one's isn't.
	store := os.Getenv("OLLAMA_MODELS")
	blob := filepath.Join(store, "blobs", "sha256-"+strings.Repeat("ab", 32))
	testGGUF(t, blob, "llama", "Liar", "1B", 2048, 0, 0, []testTensor{{"blk.0.attn_q.weight", 512}})
	man := filepath.Join(store, "manifests", "registry.ollama.ai", "library", "liar", "latest")
	os.MkdirAll(filepath.Dir(man), 0o755)
	st, _ := os.Stat(blob)
	mb, _ := json.Marshal(map[string]any{"layers": []any{map[string]any{"mediaType": "application/vnd.ollama.image.model", "digest": "sha256:" + strings.Repeat("ab", 32), "size": st.Size()}}})
	os.WriteFile(man, mb, 0o644)
	j, err = a.cable.CopyModel("b", strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	if bad := waitCableJob(t, a, j.ID); bad.State != "failed" || !strings.Contains(bad.Error, "isn't what FX1 has") {
		t.Fatalf("a file that isn't what its name says: %+v", bad)
	}
}

func waitCableJob(t *testing.T, a *App, id int) CableJob {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if j := a.cable.Job(); j != nil && j.ID == id && j.State != "running" {
			return *j
		}
		if time.Now().After(end) {
			t.Fatalf("the copy never finished: %+v", a.cable.Job())
		}
	}
}

// A computer without llama.cpp's programs gets them from the computer at the other end, when
// they run on their own; a build that needs its own libraries beside it isn't sent.
func TestLlamaCppsProgramsComeOverTheCable(t *testing.T) {
	alone, err := os.ReadFile("/usr/bin/true") // a program that needs only the system's libraries
	if err != nil {
		t.Skip("no /usr/bin/true here")
	}
	var bLog string
	ca := newCableApps(t, true, func(dir, who string) {
		if who == "b" {
			bLog = filepath.Join(dir, "programs.jsonl")
			fakeLlamaPrograms(t, filepath.Join(dir, "llama.cpp"), bLog, true) // llama-server: a script, so not alone
			os.WriteFile(filepath.Join(dir, "llama.cpp", "ggml-rpc-server"), alone, 0o755)
		}
	})
	a := ca.a
	if pr := a.cable.programs(); pr.Server != "" || pr.Layers != "" {
		t.Fatalf("FX2 has %+v", pr)
	}
	j, err := a.cable.GetPrograms("b")
	if err != nil {
		t.Fatal(err)
	}
	done := waitCableJob(t, a, j.ID)
	if done.State != "failed" || !strings.Contains(done.Error, "can't be sent alone") {
		t.Fatalf("a llama-server that needs its libraries: %+v", done)
	}
	// The layer server alone, then: FX1's llama-server stays where it is.
	if err := os.Remove(filepath.Join(ca.b.dataDir, "llama.cpp", "llama-server")); err != nil {
		t.Fatal(err)
	}
	ca.b.cable.forgetPrograms()
	ca.meet(t)
	a.cable.DismissJob(j.ID)
	was := a.cable.version()
	if j, err = a.cable.GetPrograms("b"); err != nil {
		t.Fatal(err)
	}
	if done = waitCableJob(t, a, j.ID); done.State != "done" {
		t.Fatalf("the layer server: %+v", done)
	}
	if a.cable.version() == was {
		t.Error("a pair set up before doesn't hear of it")
	}
	got := filepath.Join(a.dataDir, "llama.cpp", "ggml-rpc-server")
	b, _ := os.ReadFile(got)
	st, _ := os.Stat(got)
	if !bytes.Equal(b, alone) || st == nil || st.Mode().Perm() != 0o755 {
		t.Fatalf("what came: %d bytes, %v", len(b), st)
	}
	if pr := a.cable.programs(); pr.Layers != got {
		t.Fatalf("FX2 now has %+v", pr)
	}
	if !selfContained("/usr/bin/true") || selfContained(filepath.Join(ca.b.dataDir, "programs.jsonl")) {
		t.Fatal("selfContained")
	}
}

// The models in Ollama's store that llama.cpp reads: a model in two files gets the names
// llama.cpp finds its parts by, and an MLX model is left out.
func TestOllamasGGUFModelsCanRunAsAPair(t *testing.T) {
	ca := newCableApps(t, true, nil)
	store := os.Getenv("OLLAMA_MODELS")
	blob := func(name string, tensors []testTensor, split, of int) (string, int64) {
		p := filepath.Join(store, "blobs", "sha256-"+name)
		testGGUF(t, p, "qwen4exp", "Qwen4-Tiny", "35B-A3B", 262144, split, of, tensors)
		st, _ := os.Stat(p)
		return "sha256:" + name, st.Size()
	}
	d1, s1 := blob(strings.Repeat("1", 64), []testTensor{{"token_embd.weight", 64}, {"blk.0.attn_q.weight", 256}}, 0, 2)
	d2, s2 := blob(strings.Repeat("2", 64), []testTensor{{"per_layer_token_embd.weight", 1024}, {"output.weight", 64}}, 1, 2)
	man := filepath.Join(store, "manifests-v2", "ollama.com", "library", "qwen4-tiny", "q8")
	os.MkdirAll(filepath.Dir(man), 0o755)
	mb, _ := json.Marshal(map[string]any{"layers": []any{
		map[string]any{"mediaType": "application/vnd.ollama.image.model", "digest": d1, "size": s1, "from": "Qwen4-Tiny-Q8_0-00001-of-00002.gguf"},
		map[string]any{"mediaType": "application/vnd.ollama.image.model", "digest": d2, "size": s2, "from": "Qwen4-Tiny-Q8_0-00002-of-00002.gguf"},
		map[string]any{"mediaType": "application/vnd.ollama.image.projector", "digest": "sha256:" + strings.Repeat("3", 64), "size": 10},
	}})
	os.WriteFile(man, mb, 0o644)
	// An MLX model: its weights aren't GGUF.
	mlx := filepath.Join(store, "blobs", "sha256-"+strings.Repeat("4", 64))
	os.WriteFile(mlx, []byte("safetensors, not GGUF"), 0o644)
	mman := filepath.Join(store, "manifests", "registry.ollama.ai", "library", "mlx-thing", "latest")
	os.MkdirAll(filepath.Dir(mman), 0o755)
	mb, _ = json.Marshal(map[string]any{"layers": []any{map[string]any{"mediaType": "application/vnd.ollama.image.model", "digest": "sha256:" + strings.Repeat("4", 64), "size": 20}}})
	os.WriteFile(mman, mb, 0o644)

	ms := ca.a.cable.Models(context.Background())
	if len(ms) != 1 {
		t.Fatalf("models: %+v", ms)
	}
	m := ms[0]
	if m.Name != "qwen4-tiny:q8" || m.From != "ollama" || len(m.Files) != 2 || m.Files[0].SHA256 != strings.Repeat("1", 64) || !strings.HasSuffix(m.Path, "Qwen4-Tiny-Q8_0-00001-of-00002.gguf") {
		t.Fatalf("the model: %+v", m)
	}
	if m.InputBytes != (64+1024)*4 || m.GPUBytes != (256+64)*4 || m.ParamsB != 35 || m.Context != 262144 {
		t.Fatalf("its layout: %+v", m)
	}
	if target, _ := os.Readlink(strings.Replace(m.Path, "00001-of", "00002-of", 1)); target != filepath.Join(store, "blobs", "sha256-"+strings.Repeat("2", 64)) {
		t.Fatalf("its second part's link: %q", target)
	}
	// Its window is the model's own when asked for more; at most 32K by default.
	spec, err := ca.a.cable.AddPair(context.Background(), pairRequest{Model: m.Path, Peer: "b", Share: 30})
	if err != nil || spec.Context != 32768 || spec.ParamsB != 35 || spec.GPUBytes != m.GPUBytes {
		t.Fatalf("the pair: %+v %v", spec, err)
	}
}

// The page's part: computers of a pair drawn as one on the Network page, and the share each
// holds (testdata/web_cable_test.js, with Node).
func TestThePageDrawsCablePairs(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_cable_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
