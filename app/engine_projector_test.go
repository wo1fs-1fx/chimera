package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// An engine's vision projector as its starts go (engines.go: launch, projectorFor, serve): what
// a start found doesn't work is left out from its next starts, until engines.json or the files
// change; a projector Chimera couldn't read is read again; a server started outside Chimera that
// stops is let go of. These run the stand-in engine (TestFakeEngineServer), some inside /bin/sh.

// shWrapped runs an engine's stand-in command inside /bin/sh -c, after the script before (which
// may end it first), writing a line to count at each start.
func shWrapped(s *EngineSpec, count, before string) {
	q := make([]string, len(s.Command))
	for i, a := range s.Command {
		q[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	s.Command = []string{"/bin/sh", "-c", "echo start >> '" + count + "'; " + before + " exec " + strings.Join(q, " ")}
}

// startsIn is how many starts a shWrapped engine has had.
func startsIn(count string) int {
	b, _ := os.ReadFile(count)
	return strings.Count(string(b), "start\n")
}

// failsWithProjector is what llama.cpp's server does with a projector it can't load (one made
// for another model, or cut short): it says so, then that it's exiting, and stops as it starts.
const failsWithProjector = `if [ -n "$LLAMA_ARG_MMPROJ" ]; then echo "clip_model_loader: tensor 'mm.0.weight' has the wrong shape" >&2; ` +
	`echo "failed to load multimodal model, '$LLAMA_ARG_MMPROJ'" >&2; echo "main: exiting due to model loading error" >&2; exit 1; fi;`

// loadsThenRunsOut is how a server's log goes that loads its projector proj and then stops as it
// starts for another reason (its warmup out of GPU memory with the projector in): llama.cpp's lines
// as it loads the projector (one about it that isn't why among them), then telemetry, ggml's
// abort and its backtrace (the end: Metal's lines, ggml's, its three notes and seven frames, as on
// this Mac, so the ten lines InferSSD's launcher passes on are all backtrace).
func loadsThenRunsOut(proj string) (loading, end []string) {
	return []string{"clip_model_loader: model name:   Qwen3.8 Flash Next", "clip_model_loader: has vision encoder",
			"clip_ctx: failed to reserve the CLIP graph on MTL0, trying again with a smaller batch", "clip_ctx: CLIP using MTL0 backend",
			"srv    load_model: loaded multimodal model, '" + proj + "'", "srv    load_model: initializing slots, n_slots = 1",
			"[ssd_cpu_sink_cache] reason=retain epoch=1 token=0 decode=0 read_errors=0 failed=0"},
		[]string{"ggml_metal_graph_compute: command buffer 0 failed with status 5",
			"error: Insufficient Memory (00000008:kIOGPUCommandBufferCallbackErrorOutOfMemory)",
			"/Users/alex/inferssd/engine/ggml/src/ggml-metal/ggml-metal-context.m:229: fatal error",
			"WARNING: Using native backtrace. Set GGML_BACKTRACE_LLDB for more info.",
			"WARNING: GGML_BACKTRACE_LLDB may cause native MacOS Terminal.app to crash.",
			"See: https://github.com/ggml-org/llama.cpp/pull/17869",
			"0   libggml-base.0.10.0.dylib           0x0000000102e61380 ggml_print_backtrace + 276",
			"1   libggml-base.0.10.0.dylib           0x0000000102e6156c ggml_abort + 156",
			"2   libggml-metal.0.10.0.dylib          0x0000000102f1a2c4 ggml_metal_graph_compute + 1024",
			"3   libggml-base.0.10.0.dylib           0x0000000102e7b5a0 ggml_backend_sched_graph_compute_async + 812",
			"4   libllama.0.10.0.dylib               0x0000000103a1c3f8 _ZN13llama_context13graph_computeEP11ggml_cgraphb + 160",
			"5   libsystem_pthread.dylib             0x000000018a991c08 _pthread_start + 136",
			"6   libsystem_pthread.dylib             0x000000018a98cba8 thread_start + 8"}
}

// launcherFails is what InferSSD's launcher (inferssd serve, in all three of the Studio's builds)
// writes to the engine's log when its server ends by itself: its own line, launcherTailHeader and
// the last ten lines of the server's own log, as a /bin/sh command.
func launcherFails(run, serverLog string) string {
	return shPrint([]string{"inferssd: owned native execution failed: server exited before a requested stop; see " + run, launcherTailHeader}) +
		" >&2; tail -n 10 " + shQuote(serverLog) + " >&2;"
}

// statusesOf gathers a reply's status lines as it goes.
func statusesOf(gen *generation) func() string {
	var mu sync.Mutex
	var out []string
	replay, ch := gen.Subscribe()
	for _, ev := range replay {
		if ev.Type == "status" {
			out = append(out, ev.Reason)
		}
	}
	if ch == nil {
		return func() string { return strings.Join(out, " | ") }
	}
	go func() {
		for ev := range ch {
			if ev.Type == "status" {
				mu.Lock()
				out = append(out, ev.Reason)
				mu.Unlock()
			}
		}
	}()
	return func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(out, " | ") }
}

func runHi(t *testing.T, a *App) genEvent {
	t.Helper()
	return a.engines.Run(context.Background(), "fake", []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {})
}

// runHiSaying is runHi, with the status lines it said on the way.
func runHiSaying(t *testing.T, a *App) (genEvent, func() string) {
	t.Helper()
	var mu sync.Mutex
	var said []string
	f := a.engines.Run(context.Background(), "fake", []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(ev genEvent) {
		if ev.Type == "status" {
			mu.Lock()
			said = append(said, ev.Reason)
			mu.Unlock()
		}
	})
	return f, func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(said, " | ") }
}

// Moving the Context slider, or a model copied onto a drive (engine-settings.json), changes
// nothing about the projector: one its server didn't load stays left out, and a new chat isn't
// promised sight, until engines.json changes.
func TestTheSettingsKeepAProjectorThatDidntWork(t *testing.T) {
	noload := fakeProjector(t, "mmproj-noload.gguf", true)
	a, logPath := engineApp(t, func(s *EngineSpec) { s.Vision = noload })
	if f := runHi(t, a); f.Type != "done" || lastRequest(t, logPath)["_mmproj"] != noload {
		t.Fatalf("the first start: %+v", f)
	}
	a.engines.Stop("fake")
	const didnt = "its server says it can't see pictures: its vision projector didn't load"
	if sees, why := a.engines.Sees("fake"); sees || why != didnt {
		t.Fatalf("after its server said no: %v %q", sees, why)
	}
	if _, err := a.engines.SetContext("fake", 65536); err != nil {
		t.Fatal(err)
	}
	if sees, why := a.engines.Sees("fake"); sees || why != didnt {
		t.Fatalf("after the slider moved, a stopped engine promises sight again: %v %q", sees, why)
	}
	if v := engineView(t, a, "fake"); v.Sees || v.NoSight != didnt {
		t.Fatalf("after the slider moved, the view: %+v", v)
	}
	cp := filepath.Join(t.TempDir(), "copy.gguf")
	os.WriteFile(cp, []byte("GGUF"), 0o644)
	if err := a.engines.AddCopy("fake", cp); err != nil {
		t.Fatal(err)
	}
	if sees, why := a.engines.Sees("fake"); sees {
		t.Fatalf("after a copy was added: %v %q", sees, why)
	}
	// Its next start leaves it out.
	if f := runHi(t, a); f.Type != "done" || lastRequest(t, logPath)["_mmproj"] != nil {
		t.Fatalf("its next start: %+v, projector %v", f, lastRequest(t, logPath)["_mmproj"])
	}
	a.engines.Stop("fake")
	// engines.json changed: tried again.
	touch(t, filepath.Join(a.dataDir, "engines.json"))
	if sees, why := a.engines.Sees("fake"); !sees {
		t.Fatalf("after engines.json changed: %q", why)
	}
	if f := runHi(t, a); f.Type != "done" || lastRequest(t, logPath)["_mmproj"] != noload {
		t.Fatalf("after engines.json changed: %+v", f)
	}
}

// A projector whose header reads as one, but that its server can't load (made for another model,
// say), stops the server as it starts: the start goes on without it, so a chat is still answered
// (one that sees gets the line in place of its pictures, and why), and it's left out from then
// on, until engines.json or the projector changes. A server that fails without it too wasn't
// stopped by the projector: that's an error as before, and nothing is remembered.
func TestAProjectorItsServerCantLoadIsLeftOut(t *testing.T) {
	count := filepath.Join(t.TempDir(), "starts")
	a, logPath, proj, e, up := seeingApp(t, func(s *EngineSpec) { shWrapped(s, count, failsWithProjector) })
	gen, err := a.gens.Start(chatReq{Message: "what is this?", Model: "engine:fake", Thinking: "off",
		Attachments: []chatAttachment{up("red.png", pngOf(t, flat(100, 50, color.NRGBA{220, 20, 20, 255})))}})
	if err != nil {
		t.Fatal(err)
	}
	said := statusesOf(gen)
	waitSaved(t, a, gen)
	sess, _ := a.sessions.Get(gen.sessionID)
	why := "its server couldn't load its vision projector (failed to load multimodal model, '" + proj + "')"
	m, r := sess.Messages[0], sess.Messages[1]
	if !sess.Start.Sees || shownCount(m.Attached) != 1 || r.Content != "Hello there." ||
		r.Note != "Fake Flash couldn't see this chat's pictures in this reply: "+why+". A line saying so went in their place." {
		t.Fatalf("the first reply: sees %v, %q, note %q", sess.Start.Sees, r.Content, r.Note)
	}
	if !strings.Contains(said(), "Starting Fake Flash again without its vision projector, which its server couldn't load…") || startsIn(count) != 2 {
		t.Fatalf("%d starts: %s", startsIn(count), said())
	}
	req := lastRequest(t, logPath)
	if _, c := msgText(req["messages"].([]any)[1]); req["_mmproj"] != nil || !strings.HasPrefix(c, picturesGoneLine+"\n\nwhat is this?") {
		t.Fatalf("the request: projector %v, the message %q", req["_mmproj"], c)
	}
	if asked, _ := e.counts(); asked != 0 {
		t.Fatal("the vision model was asked")
	}
	if sees, w := a.engines.Sees("fake"); sees || w != why {
		t.Fatalf("after its start: %v %q", sees, w)
	}
	// The chat's next reply: no start again for the projector.
	g2, _ := a.gens.Start(chatReq{SessionID: sess.ID, Message: "and now?", Model: "engine:fake", Thinking: "off"})
	said2 := statusesOf(g2)
	waitSaved(t, a, g2)
	if startsIn(count) != 2 || strings.Contains(said2(), "Restarting") {
		t.Fatalf("its next reply started it again: %d starts, %s", startsIn(count), said2())
	}
	// Its next start leaves it out: one start.
	a.engines.Stop("fake")
	if f := runHi(t, a); f.Type != "done" || startsIn(count) != 3 || lastRequest(t, logPath)["_mmproj"] != nil {
		t.Fatalf("its next start: %+v, %d starts", f, startsIn(count))
	}
	// engines.json changed, or the projector: tried again (and left out again).
	a.engines.Stop("fake")
	touch(t, filepath.Join(a.dataDir, "engines.json"))
	if sees, w := a.engines.Sees("fake"); !sees {
		t.Fatalf("after engines.json changed: %q", w)
	}
	if f := runHi(t, a); f.Type != "done" || startsIn(count) != 5 {
		t.Fatalf("after engines.json changed: %+v, %d starts", f, startsIn(count))
	}
	a.engines.Stop("fake")
	if f, err := os.OpenFile(proj, os.O_APPEND|os.O_WRONLY, 0); err == nil {
		f.Write([]byte{0})
		f.Close()
	}
	if sees, w := a.engines.Sees("fake"); !sees {
		t.Fatalf("after the projector changed: %q", w)
	}
	if f := runHi(t, a); f.Type != "done" || startsIn(count) != 7 {
		t.Fatalf("after the projector changed: %+v, %d starts", f, startsIn(count))
	}

	// A server that can't start without it either: an error as before, and nothing remembered.
	count2 := filepath.Join(t.TempDir(), "starts")
	b, _ := engineApp(t, func(s *EngineSpec) {
		s.Vision = fakeProjector(t, "mmproj-fake.gguf", true)
		shWrapped(s, count2, `echo "the device lock is held by another process" >&2; exit 1;`)
	})
	if f := runHi(t, b); f.Type != "error" || f.Error != "Fake Flash didn't start: the device lock is held by another process" || startsIn(count2) != 2 {
		t.Fatalf("a server that can't start at all: %+v, %d starts", f, startsIn(count2))
	}
	if sees, w := b.engines.Sees("fake"); !sees {
		t.Fatalf("a server that can't start at all had its projector remembered: %q", w)
	}

	// Servers that stopped as they started with the projector for another reason (out of memory):
	// that was with the projector, so it's left out, but only a line saying the projector failed is
	// why, not one saying it loaded it, nor one about it before that, nor one about it that says
	// nothing failed; and one that loaded it isn't said to have been unable to.
	// Why quotes Metal's line saying it ran out, not ggml's backtrace after it; and the status line
	// as it starts again without the projector says which happened.
	proj3 := fakeProjector(t, "mmproj-fake.gguf", true)
	loading, end := loadsThenRunsOut(proj3)
	oom := end[1] // Metal's out-of-memory line, before ggml's fatal error and its backtrace
	for _, c := range []struct {
		name   string
		lines  []string
		want   string
		status string
	}{
		{"loaded it, then ran out as it warmed up", append(loading, end...), "its server stopped as it started with its vision projector (" + oom + ")",
			"Starting Fake Flash again without its vision projector, with which its server stopped as it started…"},
		{"ran out as it loaded it", append([]string{"clip_model_loader: has vision encoder", "clip_ctx: CLIP using MTL0 backend"}, end...),
			"its server couldn't load its vision projector (" + oom + ")", "Starting Fake Flash again without its vision projector, which its server couldn't load…"},
	} {
		d, _ := engineApp(t, func(s *EngineSpec) {
			s.Vision = proj3
			shWrapped(s, filepath.Join(t.TempDir(), "starts"), `if [ -n "$LLAMA_ARG_MMPROJ" ]; then `+shPrint(c.lines)+` >&2; exit 2; fi;`)
		})
		f, said := runHiSaying(t, d)
		if f.Type != "done" {
			t.Fatalf("%s: started again without its projector: %+v", c.name, f)
		}
		if sees, w := d.engines.Sees("fake"); sees || w != c.want {
			t.Fatalf("%s: %v %q", c.name, sees, w)
		}
		if !strings.Contains(said(), c.status) {
			t.Fatalf("%s: its status lines: %s", c.name, said())
		}
	}
}

// ggmlAbort is how a server ends on InferSSD #490's assert: ggml prints the assert, then a
// backtrace (on macOS three lines about it, then the stack's frames, the outermost last), with a
// line of the server's own among them, as InferSSD's own run of an old build ended.
var ggmlAbort = []string{
	"/Users/alex/inferssd/engine/tools/server/server-common.cpp:393: GGML_ASSERT(!has_mtmd) failed",
	"WARNING: Using native backtrace. Set GGML_BACKTRACE_LLDB for more info.",
	"WARNING: GGML_BACKTRACE_LLDB may cause native MacOS Terminal.app to crash.",
	"See: https://github.com/ggml-org/llama.cpp/pull/17869",
	"srv          save:  - saving prompt with length 96, total state size = 0.013 MiB",
	"0   libggml-base.0.10.0.dylib           0x0000000102e61380 ggml_print_backtrace + 276",
	"1   libggml-base.0.10.0.dylib           0x0000000102e6156c ggml_abort + 156",
	"2   llama-server                        0x000000010296a630 _ZNK13server_tokens15get_text_tokensEv + 0",
	"3   llama-server                        0x0000000102933de8 _ZN19server_prompt_cache4saveERK13server_promptbP13llama_contexti + 332",
	"4   llama-server                        0x00000001029ad790 _ZN19server_context_impl18get_available_slotER11server_task + 1288",
	"5   llama-server                        0x00000001029ab630 _ZN19server_context_impl19process_single_taskEO11server_task + 1960",
	"6   llama-server                        0x000000010295f84c _ZN12server_queue10start_loopEx + 396",
	"7   llama-server                        0x00000001028b0d38 _ZNSt3__114__thread_proxy + 52",
	"8   libsystem_pthread.dylib             0x000000018a991c08 _pthread_start + 136",
	"9   libsystem_pthread.dylib             0x000000018a98cba8 thread_start + 8",
}

// A server that crashed says why with its log's line about it, not the last frame of the backtrace
// written after it (ggml writes one as it aborts): an assert's line, a fatal error's with the error
// line ggml wrote with it (after it, or just before it, but not a telemetry line whose fields are
// named for errors), or the line before a backtrace with no abort line when that reads as a failure,
// else the last line, as before; a log with nothing else, or none, is said as before.
func TestALogsLastLineIsntItsBacktrace(t *testing.T) {
	_, end := loadsThenRunsOut("/x/mmproj.gguf")
	frames := end[6:] // seven of them
	notes := end[3:6]
	glibc := []string{"/home/alex/inferssd/ggml/src/ggml-cuda/ggml-cuda.cu:75: CUDA error",
		"./llama-server(+0x1a2b3)[0x55d0c1a2b3c4]", "/lib/x86_64-linux-gnu/libc.so.6(__libc_start_main+0xf3)[0x7f3b2c0d4083]"}
	gdb := []string{"/home/alex/inferssd/ggml/src/ggml.c:1834: unsupported op",
		"[New LWP 4021]", "[Thread debugging using libthread_db enabled]", `Using host libthread_db library "/lib/x86_64-linux-gnu/libthread_db.so.1".`,
		"0x00007f3b2c1a2b3c in __GI___wait4 (pid=4022) at ../sysdeps/unix/sysv/linux/wait4.c:30",
		"#0  0x00007f3b2c1a2b3c in __GI___wait4 (pid=4022) at ../sysdeps/unix/sysv/linux/wait4.c:30",
		"#1  0x00007f3b2c51f5c8 in ggml_print_backtrace () from libggml-base.so", "[Inferior 1 (process 4021) detached]"}
	lldb := []string{"/Users/alex/inferssd/engine/ggml/src/ggml-metal/ggml-metal-device.m:812: GGML_ASSERT(buf != NULL) failed",
		"* frame #0: 0x0000000180a5d8b0 libsystem_kernel.dylib`__pthread_kill + 8", "frame #1: 0x0000000180a95c1c libsystem_pthread.dylib`pthread_kill + 288"}
	with := func(head []string, tail ...[]string) []string {
		out := append([]string{}, head...)
		for _, x := range tail {
			out = append(out, x...)
		}
		return out
	}
	const fatal = "/Users/alex/inferssd/engine/ggml/src/ggml-metal/ggml-metal-device.cpp:72: fatal error"
	const terminating = "libc++abi: terminating due to uncaught exception of type std::bad_alloc: std::bad_alloc"
	const telemetry = "[ssd_cpu_sink_threads] decode_share tokens=2 other_cpus=0.54 error_cpus=5.44 over_s=1.8 reserve=1 cpus=32"
	const metalError = "ggml_metal_synchronize: error: command buffer 0 failed with status 3"
	const save = "srv          save:  - saving prompt with length 96, total state size = 0.013 MiB"
	for _, c := range []struct {
		name  string
		lines []string
		want  string
	}{
		{"a plain last line", []string{"main: loading model", "the device lock is held by another process"}, "the device lock is held by another process"},
		{"InferSSD #490's assert, a server line among the frames", ggmlAbort, ggmlAbort[0]},
		{"Metal out of memory, then ggml's fatal error", end, end[1]},
		{"glibc's frames", glibc, glibc[0]},
		{"gdb's backtrace", gdb, gdb[0]},
		{"lldb's backtrace", lldb, lldb[0]},
		{"an exception's line before frames", with([]string{"srv  load_model: loading model", terminating}, frames), terminating},
		{"an exception's line after them, as ggml's handler writes it", with([]string{"srv  load_model: loading model"}, notes, frames, []string{terminating}), terminating},
		{"a fatal error after a line that names an error", with([]string{"error: the model's file isn't there", fatal}, notes, frames), "error: the model's file isn't there"},
		{"a fatal error after a routine line", with([]string{"srv  update_slots: all slots are idle", fatal}, notes, frames), fatal},
		{"a fatal error after telemetry with error fields", with([]string{"srv  update_slots: all slots are idle", telemetry, fatal}, notes, frames), fatal},
		{"a fatal error, ggml's error line written after it among the notes", with([]string{telemetry, fatal, notes[0], metalError}, notes[1:], frames), metalError},
		{"a routine line among the frames, no abort line in reach", with([]string{save}, frames), frames[len(frames)-1]},
		{"nothing but frames", with(notes, frames), frames[len(frames)-1]},
	} {
		p := filepath.Join(t.TempDir(), "fake.log")
		if err := os.WriteFile(p, []byte("\n"+strings.Join(c.lines, "\n")+"\n\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := lastLogLine(p); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if got := endLine(p, time.Now()); got != c.want { // not the launcher's: the same
			t.Errorf("%s, endLine: %q, want %q", c.name, got, c.want)
		}
	}
	empty := filepath.Join(t.TempDir(), "empty.log")
	os.WriteFile(empty, []byte("\n \n"), 0o644)
	if got := lastLogLine(empty); got != "its log is empty" {
		t.Errorf("an empty log: %q", got)
	}
	if got := lastLogLine(filepath.Join(t.TempDir(), "none.log")); got != "no log" {
		t.Errorf("no log: %q", got)
	}
	long := filepath.Join(t.TempDir(), "long.log")
	os.WriteFile(long, []byte(strings.Repeat("x", 400)+"\n"), 0o644)
	if got := lastLogLine(long); got != strings.Repeat("x", 300)+"…" {
		t.Errorf("a long line: %d characters", len(got))
	}
	big := filepath.Join(t.TempDir(), "big.log") // tens of megabytes: only its end is read
	f, _ := os.Create(big)
	for range 200_000 {
		f.WriteString(telemetry + "\n")
	}
	f.WriteString(strings.Join(end, "\n") + "\n")
	f.Close()
	if got := lastLogLine(big); got != end[1] {
		t.Errorf("a long log: %q", got)
	}
}

// Through InferSSD's launcher (inferssd serve), which writes its server's output to the run's own
// server.log and, as the server ends by itself, only its own line, launcherTailHeader and that log's
// last ten lines to the engine's log: why is the abort's line from the server's own log (written
// since the start), else a failure among those ten lines, else the launcher's own line; never the
// header. A launcher's own error, without the header, is its last line as before.
func TestWhyAServerEndedThroughInferSSDsLauncher(t *testing.T) {
	_, end := loadsThenRunsOut("/x/mmproj.gguf")
	since := time.Now().Add(-time.Minute)
	type logs struct{ server, engine []string }
	failed := "inferssd: owned native execution failed: server exited before a requested stop; see "
	loadErr := []string{"llama_model_load: error loading model: tensor 'blk.0.ffn_down.weight' data is not within the file bounds",
		"srv    load_model: failed to load model, '/Volumes/EnvoyStripe/Qwen3.8-Flash-Next/q.gguf'", "srv    operator(): operator(): cleaning up before exit...",
		"main: exiting due to model loading error",
		"[ssd_cpu_sink_total] calls=0 read_requests=0 read_bytes=0 total_us=0 read_errors=0 fallback_count=0",
		"[ssd.settings] threads cannot be pinned on this platform",
		"[graph_lane] experts=0 routes=0 copied_bytes=0", "ggml_metal_free: deallocating", "ggml_metal_free: deallocating"}
	telemetry := []string{"srv  log_server_r: done request: POST /v1/chat/completions 127.0.0.1 200",
		"[ssd_cpu_sink_threads] decode_share tokens=2 other_cpus=0.54 error_cpus=5.44 over_s=1.8 reserve=1 cpus=32",
		"[ssd_cpu_sink_cache] reason=retain epoch=1 token=0 decode=0 read_errors=0 failed=0"}
	for _, c := range []struct {
		name   string
		server []string // the run's server.log; nil: none
		old    bool     // the run's log is from before the start
		head   []string // the engine's log, before the launcher's failure (nil: the launcher's form)
		want   string   // "LAUNCHER" is its own line
	}{
		{"an abort: its line from the server's log", append([]string{"srv  update_slots: all slots are idle"}, ggmlAbort...), false, nil, ggmlAbort[0]},
		{"Metal out of memory", append([]string{"srv  load_model: initializing slots, n_slots = 1"}, end...), false, nil, end[1]},
		{"the run's log is another start's", append([]string{"srv  load_model: initializing slots, n_slots = 1"}, end...), true, nil, "LAUNCHER"},
		{"no run's log", nil, false, nil, "LAUNCHER"},
		{"a model that won't load", loadErr, false, nil, "main: exiting due to model loading error"},
		{"killed with nothing said", telemetry, false, nil, "LAUNCHER"},
		{"the launcher's own error", nil, false, []string{"inferssd: cleanup is unconfirmed; guardian retains the device lock"}, "inferssd: cleanup is unconfirmed; guardian retains the device lock"},
	} {
		run := filepath.Join(t.TempDir(), "state", "runs", "5d0c41b7")
		os.MkdirAll(run, 0o755)
		serverLog := filepath.Join(run, "server.log")
		engine := []string{"Starting API at http://127.0.0.1:18085/v1",
			`{"settings": "` + filepath.Join(run, "settings.ssd") + `", "telemetry": "` + filepath.Join(run, "native-events.jsonl") + `"}`}
		if c.server != nil {
			os.WriteFile(serverLog, []byte(strings.Join(c.server, "\n")+"\n"), 0o644)
			if c.old {
				long := time.Now().Add(-time.Hour)
				os.Chtimes(serverLog, long, long)
			}
		}
		if c.head != nil {
			engine = append(engine, c.head...)
		} else {
			tail := c.server
			if len(tail) > 10 {
				tail = tail[len(tail)-10:]
			}
			if c.server == nil {
				tail = end[len(end)-10:]
			}
			engine = append(append(engine, failed+run, launcherTailHeader), tail...)
		}
		p := filepath.Join(t.TempDir(), "fake.log")
		os.WriteFile(p, []byte(strings.Join(engine, "\n")+"\n"), 0o644)
		want := c.want
		if want == "LAUNCHER" {
			want = failed + run
		}
		if got := endLine(p, since); got != want {
			t.Errorf("%s: %q, want %q", c.name, got, want)
		}
	}
}

// shQuote is s for /bin/sh, in single quotes.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// shPrint is a /bin/sh command that writes lines.
func shPrint(lines []string) string {
	q := make([]string, len(lines))
	for i, l := range lines {
		q[i] = shQuote(l)
	}
	return `printf '%s\n' ` + strings.Join(q, " ")
}

// standInWords is an engine's stand-in command as one /bin/sh word list, to run inside a script.
func standInWords(s *EngineSpec) string {
	q := make([]string, len(s.Command))
	for i, a := range s.Command {
		q[i] = shQuote(a)
	}
	return strings.Join(q, " ")
}

// The InferSSD builds without the disk prompt cache fix stop with a vision projector as they save
// a prompt with a picture (InferSSD #490), as they stop too: such a server has its projector left
// out from its next start, so it isn't stopped that way again, and says why. ggml writes a
// backtrace after the assert, so the assert is looked for in the log, not taken as its last line.
func TestAServerThatCantKeepItsCacheWithAProjectorHasItLeftOut(t *testing.T) {
	count := filepath.Join(t.TempDir(), "starts")
	proj := fakeProjector(t, "mmproj-fake.gguf", true)
	a, logPath := engineApp(t, func(s *EngineSpec) {
		s.Vision = proj
		// As it's stopped, with its projector, it aborts in its prompt cache's save.
		s.Command = []string{"/bin/sh", "-c", "echo start >> " + shQuote(count) + "; abort() { " + shPrint(ggmlAbort) + " >&2; }; " +
			`trap 'kill $pid 2>/dev/null; wait $pid; [ -n "$LLAMA_ARG_MMPROJ" ] && abort; exit 134' INT TERM; ` +
			standInWords(s) + " & pid=$!; wait $pid"}
	})
	if f := runHi(t, a); f.Type != "done" || lastRequest(t, logPath)["_mmproj"] != proj {
		t.Fatalf("the first start: %+v", f)
	}
	if sees, why := a.engines.Sees("fake"); !sees {
		t.Fatalf("its server said it sees: %q", why)
	}
	a.engines.Stop("fake")
	if sees, why := a.engines.Sees("fake"); sees || why != cacheAbortWhy {
		t.Fatalf("after it stopped in its cache's save: %v %q", sees, why)
	}
	if v := engineView(t, a, "fake"); v.Sees || v.NoSight != cacheAbortWhy {
		t.Fatalf("the view: %+v", v)
	}
	if f := runHi(t, a); f.Type != "done" || lastRequest(t, logPath)["_mmproj"] != nil || startsIn(count) != 2 {
		t.Fatalf("its next start: %+v, projector %v, %d starts", f, lastRequest(t, logPath)["_mmproj"], startsIn(count))
	}

	// The same abort by itself, while it's ready (its cache saved as a reply ends): it stopped by
	// itself, and says why with the assert's line, not the backtrace's last frame.
	count2, now := filepath.Join(t.TempDir(), "starts"), filepath.Join(t.TempDir(), "abort-now")
	b, logB := engineApp(t, func(s *EngineSpec) {
		s.Vision = proj
		s.Command = []string{"/bin/sh", "-c", "echo start >> " + shQuote(count2) + "; abort() { " + shPrint(ggmlAbort) + " >&2; }; " +
			`trap 'kill $pid 2>/dev/null; wait $pid; exit 0' INT TERM; ` + standInWords(s) + " & pid=$!; " +
			`if [ -n "$LLAMA_ARG_MMPROJ" ]; then while [ ! -e ` + shQuote(now) + ` ]; do sleep 0.05; done; kill $pid; wait $pid; abort; exit 134; fi; wait $pid`}
	})
	if f := runHi(t, b); f.Type != "done" || lastRequest(t, logB)["_mmproj"] != proj {
		t.Fatalf("the first start: %+v", f)
	}
	os.WriteFile(now, nil, 0o644)
	waitEngine(t, b, "fake", "error")
	if v := engineView(t, b, "fake"); v.Error != "Fake Flash stopped by itself: "+ggmlAbort[0]+` (this InferSSD build can't keep its prompt cache on disk with a vision projector: take "vision" out of engines.json until it has the fix)` {
		t.Fatalf("aborted by itself, it says: %q", v.Error)
	}
	if sees, why := b.engines.Sees("fake"); sees || why != cacheAbortWhy {
		t.Fatalf("after it stopped by itself in its cache's save: %v %q", sees, why)
	}
	if f := runHi(t, b); f.Type != "done" || lastRequest(t, logB)["_mmproj"] != nil || startsIn(count2) != 2 {
		t.Fatalf("its next start: %+v, projector %v, %d starts", f, lastRequest(t, logB)["_mmproj"], startsIn(count2))
	}

	// The same abort as it starts, before it's ready: why its start with the projector ended (in
	// Chimera's log, as it starts again without it) is the assert's line, with what it means, not the
	// backtrace's last frame.
	var logged lockedLog
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	c, _ := engineApp(t, func(s *EngineSpec) {
		s.Vision = proj
		shWrapped(s, filepath.Join(t.TempDir(), "starts"), `if [ -n "$LLAMA_ARG_MMPROJ" ]; then `+shPrint(ggmlAbort)+` >&2; exit 134; fi;`)
	})
	f, said := runHiSaying(t, c)
	if f.Type != "done" {
		t.Fatalf("started again without its projector: %+v", f)
	}
	if want := "engines: fake ended as it started with its vision projector (Fake Flash didn't start: " + ggmlAbort[0] +
		` (this InferSSD build can't keep its prompt cache on disk with a vision projector: take "vision" out of engines.json until it has the fix)); starting it again without`; !strings.Contains(logged.String(), want) {
		t.Fatalf("why its start with the projector ended, in Chimera's log: %s", logged.String())
	}
	// And why it's left out is the cache's, as when it stops that way while it runs: not that it
	// couldn't load its projector, though the assert's line names mtmd.
	if sees, why := c.engines.Sees("fake"); sees || why != cacheAbortWhy {
		t.Fatalf("after it stopped as it started in its cache's save: %v %q", sees, why)
	}
	if !strings.Contains(said(), "Starting Fake Flash again without its vision projector, since this InferSSD build can't keep its prompt cache on disk with one…") {
		t.Fatalf("its status lines: %s", said())
	}
}

// lockedLog keeps what's logged while a test runs: engines log from goroutines of their own.
type lockedLog struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lockedLog) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

// InferSSD's launcher (inferssd serve) writes only a few lines of its own to the engine's log while
// its server runs, one of JSON naming its run's settings, and keeps the server's own log beside
// them (server.log), printing only its last lines when the server ends: an abort or a projector the
// server couldn't load is looked for there too, when that log was written since the start.
func TestTheServersOwnLogBesideInferSSDsLauncherIsRead(t *testing.T) {
	proj := fakeProjector(t, "mmproj-fake.gguf", true)
	launcher := func(s *EngineSpec, run, onStop, withProj string) {
		s.Vision = proj
		s.Command = []string{"/bin/sh", "-c", launcherHead(s.Port, run) + `if [ -n "$LLAMA_ARG_MMPROJ" ]; then ` + withProj + " fi; " +
			"ended() { " + onStop + " }; " + `trap 'kill $pid 2>/dev/null; wait $pid; [ -n "$LLAMA_ARG_MMPROJ" ] && ended; exit 2' INT TERM; ` +
			standInWords(s) + " & pid=$!; wait $pid"}
	}
	newRun := func() (string, string) {
		run := filepath.Join(t.TempDir(), "state", "runs", "5d0c41b7")
		if err := os.MkdirAll(run, 0o755); err != nil {
			t.Fatal(err)
		}
		return run, filepath.Join(run, "server.log")
	}

	// It aborts as it's stopped: the assert is in the server's log, the engine's log has the last frames.
	run, serverLog := newRun()
	a, logA := engineApp(t, func(s *EngineSpec) {
		launcher(s, run, shPrint(ggmlAbort)+" >> "+shQuote(serverLog)+"; "+launcherFails(run, serverLog), ":;")
	})
	if f := runHi(t, a); f.Type != "done" || lastRequest(t, logA)["_mmproj"] != proj {
		t.Fatalf("the first start: %+v", f)
	}
	a.engines.Stop("fake")
	if sees, why := a.engines.Sees("fake"); sees || why != cacheAbortWhy {
		t.Fatalf("after it stopped in its cache's save, said only in its run's log: %v %q", sees, why)
	}
	if f := runHi(t, a); f.Type != "done" || lastRequest(t, logA)["_mmproj"] != nil {
		t.Fatalf("its next start: %+v", f)
	}

	// A run's log from before this start isn't this start's: its abort is another run's.
	run, serverLog = newRun()
	os.WriteFile(serverLog, []byte(strings.Join(ggmlAbort, "\n")+"\n"), 0o644)
	long := time.Now().Add(-time.Hour)
	os.Chtimes(serverLog, long, long)
	b, logB := engineApp(t, func(s *EngineSpec) {
		launcher(s, run, launcherFails(run, serverLog), ":;")
	})
	if f := runHi(t, b); f.Type != "done" {
		t.Fatalf("the first start: %+v", f)
	}
	b.engines.Stop("fake")
	if sees, why := b.engines.Sees("fake"); !sees {
		t.Fatalf("an older run's log was read: %q", why)
	}
	if f := runHi(t, b); f.Type != "done" || lastRequest(t, logB)["_mmproj"] != proj {
		t.Fatalf("its next start left its projector out: %+v", f)
	}

	// A projector its server can't load: why is the server log's line about it.
	run, serverLog = newRun()
	c, _ := engineApp(t, func(s *EngineSpec) {
		launcher(s, run, ":;", shPrint([]string{"clip_model_loader: tensor 'mm.0.weight' has the wrong shape",
			"srv    load_model: failed to load multimodal model, '" + proj + "'", "main: exiting due to model loading error"})+" >> "+shQuote(serverLog)+"; "+
			launcherFails(run, serverLog)+" exit 2;")
	})
	if f := runHi(t, c); f.Type != "done" {
		t.Fatalf("started again without its projector: %+v", f)
	}
	if sees, why := c.engines.Sees("fake"); sees || why != "its server couldn't load its vision projector (srv    load_model: failed to load multimodal model, '"+proj+"')" {
		t.Fatalf("its projector couldn't be loaded, said only in its run's log: %v %q", sees, why)
	}

	// A server that loaded its projector, then stopped as it started for another reason (its warmup
	// out of memory with it in), the launcher passing on only its last ten lines, all backtrace: its
	// log's line saying it loaded the projector isn't why, nor a line about the projector before it,
	// and it isn't said to have been unable to load it. Metal's line from the server's own log is
	// why, as for any other end (endLine).
	run, serverLog = newRun()
	loading, end := loadsThenRunsOut(proj)
	d, _ := engineApp(t, func(s *EngineSpec) {
		launcher(s, run, ":;", shPrint(append(loading, end...))+" >> "+shQuote(serverLog)+"; "+launcherFails(run, serverLog)+" exit 2;")
	})
	if f := runHi(t, d); f.Type != "done" {
		t.Fatalf("started again without its projector: %+v", f)
	}
	if sees, why := d.engines.Sees("fake"); sees || why != "its server stopped as it started with its vision projector ("+end[1]+")" { // Metal's line, not the backtrace's
		t.Fatalf("it loaded its projector, then stopped for another reason, said only in its run's log: %v %q", sees, why)
	}
}

// launcherHead is what InferSSD's launcher writes to the engine's log as it starts its server on
// port, for the run folder run (its line of JSON names the run's settings), as a /bin/sh command.
func launcherHead(port int, run string) string {
	return shPrint([]string{"Starting API at http://127.0.0.1:" + strconv.Itoa(port) + "/v1",
		`{"settings": "` + filepath.Join(run, "settings.ssd") + `", "telemetry": "` + filepath.Join(run, "native-events.jsonl") + `"}`}) + " >&2; "
}

// Every one of the Studio's engines starts through InferSSD's launcher: one whose server ends by
// itself, with no projector, says why from the server's own log, not the launcher's header or a
// backtrace's frame (a model that won't load: llama.cpp's line saying so, before its teardown; out
// of memory while it runs: Metal's line).
func TestAServerThatEndsThroughInferSSDsLauncherSaysWhy(t *testing.T) {
	newRun := func() (string, string) {
		run := filepath.Join(t.TempDir(), "state", "runs", "8e21f0aa")
		if err := os.MkdirAll(run, 0o755); err != nil {
			t.Fatal(err)
		}
		return run, filepath.Join(run, "server.log")
	}
	run, serverLog := newRun()
	loadErr := []string{"llama_model_load: error loading model: tensor 'blk.0.ffn_down.weight' data is not within the file bounds",
		"srv    load_model: failed to load model, '/Volumes/EnvoyStripe/q.gguf'", "srv    operator(): operator(): cleaning up before exit...",
		"main: exiting due to model loading error",
		"[ssd_cpu_sink_total] calls=0 read_requests=0 read_bytes=0 total_us=0 read_errors=0 fallback_count=0",
		"[graph_lane] experts=0 routes=0 copied_bytes=0", "ggml_metal_free: deallocating", "ggml_metal_free: deallocating"}
	a, _ := engineApp(t, func(s *EngineSpec) {
		s.Command = []string{"/bin/sh", "-c", launcherHead(s.Port, run) + shPrint(loadErr) + " >> " + shQuote(serverLog) + "; " + launcherFails(run, serverLog) + " exit 2"}
	})
	if f := runHi(t, a); f.Type != "error" || f.Error != "Fake Flash didn't start: main: exiting due to model loading error" {
		t.Fatalf("a model that won't load: %+v", f)
	}

	run, serverLog = newRun()
	_, end := loadsThenRunsOut("/x/mmproj.gguf")
	now := filepath.Join(t.TempDir(), "run-out-now")
	b, _ := engineApp(t, func(s *EngineSpec) {
		s.Command = []string{"/bin/sh", "-c", launcherHead(s.Port, run) + `trap 'kill $pid 2>/dev/null; wait $pid; exit 0' INT TERM; ` +
			standInWords(s) + " & pid=$!; while [ ! -e " + shQuote(now) + " ]; do sleep 0.05; done; kill $pid; wait $pid; " +
			shPrint(end) + " >> " + shQuote(serverLog) + "; " + launcherFails(run, serverLog) + " exit 2"}
	})
	if f := runHi(t, b); f.Type != "done" {
		t.Fatalf("the first start: %+v", f)
	}
	os.WriteFile(now, nil, 0o644)
	waitEngine(t, b, "fake", "error")
	if v := engineView(t, b, "fake"); v.Error != "Fake Flash stopped by itself: "+end[1] {
		t.Fatalf("out of memory while it ran: %q", v.Error)
	}
}

// An engine with "tools": false never sees (only a chat with tools does), so its server isn't
// given the projector at all, nor asked whether it sees.
func TestAnEngineWithoutToolsIsntGivenItsProjector(t *testing.T) {
	proj := fakeProjector(t, "mmproj-fake.gguf", true)
	a, logPath := engineApp(t, func(s *EngineSpec) { off := false; s.Tools, s.Vision = &off, proj })
	if f := runHi(t, a); f.Type != "done" {
		t.Fatalf("%+v", f)
	}
	if req, asked := lastRequest(t, logPath), readText(logPath+".props"); req["_mmproj"] != nil || asked != " \n" { // it's asked for its window and places alone
		t.Fatalf("an engine without tools: projector %v, asked %q", req["_mmproj"], asked)
	}
	if sees, why := a.engines.Sees("fake"); sees || why != noToolsSight {
		t.Fatalf("%v %q", sees, why)
	}
}

// A projector Chimera can't open (macOS refusing it the drive, or a file's permissions) isn't the
// file's own word: the start goes without it and says why (and how to let Chimera read it), it's
// read again while that's so (no restart of the server for it each reply), and once it can be
// read the engine is predicted to see again and the next reply starts its server with it.
func TestAProjectorChimeraCantReadIsReadAgain(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads a file whatever its mode")
	}
	defer func(d time.Duration) { projectorRereadEvery = d }(projectorRereadEvery)
	projectorRereadEvery = 0
	folder, _ := toolFolder(t)
	a, logPath, proj, _, up := seeingApp(t, nil)
	t.Cleanup(func() { os.Chmod(proj, 0o644) })
	gen, err := a.gens.Start(chatReq{Message: "look", Model: "engine:fake", Thinking: "off", Folder: folder,
		Attachments: []chatAttachment{up("red.png", pngOf(t, flat(100, 50, color.NRGBA{220, 20, 20, 255})))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	first, _ := json.Marshal(lastRequest(t, logPath)["messages"].([]any)[1])
	if lastRequest(t, logPath)["_mmproj"] != proj {
		t.Fatal("the chat's first reply had no projector")
	}
	a.engines.Stop("fake")
	if err := os.Chmod(proj, 0); err != nil {
		t.Fatal(err)
	}
	// Its next reply: the server starts without it, and the pictures go as the line.
	sid := gen.sessionID
	g2, _ := a.gens.Start(chatReq{SessionID: sid, Message: "and now?", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g2)
	sess, _ := a.sessions.Get(sid)
	r2 := sess.Messages[3]
	const hint = ": if macOS asked whether Chimera may access its drive and was told no, allow Chimera in System Settings, Privacy & Security, Files and Folders"
	if lastRequest(t, logPath)["_mmproj"] != nil || !strings.Contains(r2.Note, "couldn't see this chat's pictures in this reply: its vision projector couldn't be opened (open "+proj+": permission denied)"+hint+". A line saying so went in their place.") {
		t.Fatalf("its reply while the projector can't be read: projector %v, note %q", lastRequest(t, logPath)["_mmproj"], r2.Note)
	}
	if sees, why := a.engines.Sees("fake"); sees || why != "its vision projector couldn't be opened (open "+proj+": permission denied)"+hint {
		t.Fatalf("while it can't be read: %v %q", sees, why)
	}
	// Two more replies while it can't be read: its server isn't started again for it.
	pid := enginePID(a, "fake")
	for _, m := range []string{"still?", "and still?"} {
		g, _ := a.gens.Start(chatReq{SessionID: sid, Message: m, Model: "engine:fake", Thinking: "off"})
		said := statusesOf(g)
		waitSaved(t, a, g)
		if strings.Contains(said(), "Restarting") || enginePID(a, "fake") != pid {
			t.Fatalf("restarted for a projector it can't read: %s", said())
		}
	}
	// Readable again: predicted to see again with no start, and the next reply starts its server
	// again with it, and the pictures go again, the same bytes.
	if err := os.Chmod(proj, 0o644); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if sees, _ := a.engines.Sees("fake"); sees {
			break
		}
		if time.Now().After(end) {
			t.Fatal("it isn't predicted to see once its projector can be read")
		}
	}
	if enginePID(a, "fake") != pid {
		t.Fatal("it was started again to read its projector")
	}
	g, _ := a.gens.Start(chatReq{SessionID: sid, Message: "and now?", Model: "engine:fake", Thinking: "off"})
	said := statusesOf(g)
	waitSaved(t, a, g)
	req := lastRequest(t, logPath)
	got, _ := json.Marshal(req["messages"].([]any)[1])
	if req["_mmproj"] != proj || string(got) != string(first) || !strings.Contains(said(), "Restarting Fake Flash with its vision projector…") {
		t.Fatalf("once it can be read: projector %v, statuses %s", req["_mmproj"], said())
	}
}

// A server for an engine started outside Chimera, without its projector, is used as it is: the
// model is told only that it can't see (a look's result), the person also what to do about it.
// Once it stops, the next message starts Chimera's own, with the projector, rather than failing
// on and on; while it runs it's left alone.
func TestAServerStartedOutsideChimeraIsLetGoOfWhenItStops(t *testing.T) {
	folder, _ := toolFolder(t)
	a, logPath, proj, _, up := seeingApp(t, nil)
	spec, _ := a.engines.Spec("fake")
	gen, err := a.gens.Start(chatReq{Message: "look", Model: "engine:fake", Thinking: "off", Folder: folder,
		Attachments: []chatAttachment{up("red.png", pngOf(t, flat(100, 50, color.NRGBA{220, 20, 20, 255})))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sid := gen.sessionID
	first, _ := json.Marshal(lastRequest(t, logPath)["messages"].([]any)[1])
	a.engines.Stop("fake")
	outside := exec.Command(os.Args[0], "-test.run=^TestFakeEngineServer$", "--", "fake-engine", strconv.Itoa(spec.Port), logPath)
	outside.Env = engineEnv() // no projector
	if err := outside.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { outside.Process.Kill(); outside.Wait() })
	for end := time.Now().Add(20 * time.Second); !portBusy(spec.Port); time.Sleep(25 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the outside server didn't start")
		}
	}
	fix := ": stop the server on port " + strconv.Itoa(spec.Port) + ", and Chimera starts its own, with its projector, at your next message"
	g2, _ := a.gens.Start(chatReq{SessionID: sid, Message: "use look_at logo.png", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g2)
	sess, _ := a.sessions.Get(sid)
	r2 := sess.Messages[3]
	if len(r2.Rounds) == 0 || len(r2.Rounds[0].Calls) == 0 {
		t.Fatalf("no look: %+v", r2)
	}
	if c := r2.Rounds[0].Calls[0]; c.Result != "`logo.png` can't be shown to you in this reply: "+outsideBlind+". Go on without what it shows, and say in your answer that you couldn't see it." {
		t.Fatalf("the model was told %q", c.Result)
	}
	if r2.Note != "Fake Flash couldn't see this chat's pictures in this reply: "+outsideBlind+fix+". A line saying so went in their place." {
		t.Fatalf("the person was told %q", r2.Note)
	}
	if sees, why := a.engines.Sees("fake"); sees || why != outsideBlind+fix {
		t.Fatalf("its sight: %v %q", sees, why)
	}
	// While it runs it's the one used.
	g3, _ := a.gens.Start(chatReq{SessionID: sid, Message: "still there?", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g3)
	if v := engineView(t, a, "fake"); !v.External || v.Status != "ready" || !portBusy(spec.Port) {
		t.Fatalf("while it runs: %+v", v)
	}
	// Stopped: the next message starts Chimera's own, with the projector, and the pictures go again.
	outside.Process.Kill()
	outside.Wait()
	for end := time.Now().Add(10 * time.Second); portBusy(spec.Port); time.Sleep(25 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the outside server's port is still busy")
		}
	}
	g4, _ := a.gens.Start(chatReq{SessionID: sid, Message: "and now?", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g4)
	sess, _ = a.sessions.Get(sid)
	req := lastRequest(t, logPath)
	got, _ := json.Marshal(req["messages"].([]any)[1])
	if r := sess.Messages[len(sess.Messages)-1]; r.Status == "error" || r.Content != "Hello there." || req["_mmproj"] != proj || string(got) != string(first) {
		t.Fatalf("after it stopped: %+v, projector %v, the message with its picture the same %v", r, req["_mmproj"], string(got) == string(first))
	}
	if v := engineView(t, a, "fake"); v.External || v.Status != "ready" || !v.Sees {
		t.Fatalf("after it stopped: %+v", v)
	}
}

// A server started outside Chimera that stops answering a request is let go of, so the next
// message starts Chimera's own rather than going to it again; the error says so.
func TestAServerStartedOutsideChimeraThatStopsAnsweringIsLetGoOf(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			w.Write([]byte("ok"))
		case "/v1/chat/completions":
			if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
				c.Close() // as a server that stopped mid-way
			}
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	port, _ := strconv.Atoi(srv.URL[strings.LastIndex(srv.URL, ":")+1:])
	a, _ := engineApp(t, func(s *EngineSpec) { s.Port = port; s.Command = []string{"/nonexistent/should-not-run"} })
	f := runHi(t, a)
	if f.Type != "error" || !strings.HasPrefix(f.Error, "Fake Flash didn't answer: ") ||
		!strings.HasSuffix(f.Error, ". Its server was started outside Chimera: if it has stopped, Chimera starts its own at your next message.") {
		t.Fatalf("%+v", f)
	}
	if v := engineView(t, a, "fake"); v.External || v.Status != "stopped" {
		t.Fatalf("after it stopped answering: %+v", v)
	}
}

// A server started outside Chimera that stops while a reply's tool runs is let go of at the next
// look at the state (Sees looks at its port): the reply's next request, which then can't reach it,
// still says its server was started outside Chimera, and that Chimera starts its own at your next
// message.
func TestAServerStartedOutsideChimeraThatStopsWhileAToolRunsIsNamed(t *testing.T) {
	arrived, release := make(chan struct{}, 1), make(chan struct{})
	var once sync.Once
	free := func() { once.Do(func() { close(release) }) }
	var mu sync.Mutex
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Connection", "close") // no connection kept for a later request
		switch r.URL.Path {
		case "/health":
			w.Write([]byte("ok"))
		case "/props":
			w.Write([]byte(`{"modalities":{"vision":true}}`))
		case "/v1/chat/completions":
			mu.Lock()
			asked++
			n := asked
			mu.Unlock()
			if n > 1 {
				w.WriteHeader(500) // it has stopped by then
				return
			}
			arrived <- struct{}{}
			<-release
			// Its first answer asks for a tool.
			w.Header().Set("Content-Type", "text/event-stream")
			for _, l := range []string{`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"list_files","arguments":"{}"}}]}}]}`,
				`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`} {
				fmt.Fprintf(w, "data: %s\n\n", l)
			}
			fmt.Fprint(w, "data: [DONE]\n\n")
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	defer free()
	port, _ := strconv.Atoi(srv.URL[strings.LastIndex(srv.URL, ":")+1:])
	proj := fakeProjector(t, "mmproj-fake.gguf", true) // so the state's look asks after its port
	a, _ := engineApp(t, func(s *EngineSpec) {
		s.Port, s.Vision = port, proj
		s.Command = []string{"/nonexistent/should-not-run"}
	})
	done := make(chan genEvent, 1)
	go func() {
		done <- a.engines.Run(context.Background(), "fake", []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {})
	}()
	select {
	case <-arrived:
	case <-time.After(30 * time.Second):
		t.Fatal("the reply never asked")
	}
	if v := engineView(t, a, "fake"); !v.External || v.Status != "ready" {
		t.Fatalf("not used as a server started outside Chimera: %+v", v)
	}
	// It stops, its answer still on its way: nothing answers on its port any more.
	srv.Listener.Close()
	for end := time.Now().Add(10 * time.Second); portBusy(port); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("its port is still busy")
		}
	}
	a.engines.Views() // the page's next look at the state
	if v := engineView(t, a, "fake"); v.External || v.Status != "stopped" {
		t.Fatalf("the look didn't let go of it: %+v", v)
	}
	free()
	var f genEvent
	select {
	case f = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the reply never ended")
	}
	if f.Type != "error" || !strings.HasPrefix(f.Error, "Fake Flash didn't answer: ") ||
		!strings.HasSuffix(f.Error, ". Its server was started outside Chimera: if it has stopped, Chimera starts its own at your next message.") {
		t.Fatalf("the reply's error: %+v", f)
	}
}

// outsideServer starts the stand-in engine on port the way someone would outside Chimera, with the
// environment env (a projector in it, or none), and waits until it answers there; stopOutside ends
// it and waits until nothing does.
func outsideServer(t *testing.T, port int, logPath string, env []string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestFakeEngineServer$", "--", "fake-engine", strconv.Itoa(port), logPath)
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	for end := time.Now().Add(20 * time.Second); !portBusy(port); time.Sleep(25 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the outside server didn't start")
		}
	}
	return cmd
}

func stopOutside(t *testing.T, cmd *exec.Cmd, port int) {
	t.Helper()
	cmd.Process.Kill()
	cmd.Wait()
	for end := time.Now().Add(10 * time.Second); portBusy(port); time.Sleep(25 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the outside server's port is still busy")
		}
	}
}

// The advice given for a server started outside Chimera that doesn't see (stop it, and Chimera
// starts its own, with its projector, at your next message) holds for whatever message comes next:
// once that server has stopped, Chimera lets go of it before the message's sight is decided, so a
// new picture in a chat that sees is shown, and a new chat begins seeing. The advice promises the
// projector only when engines.json and the files have one.
func TestTheAdviceForAServerStartedOutsideChimeraHoldsForTheNextMessage(t *testing.T) {
	folder, _ := toolFolder(t)
	a, logPath, proj, _, up := seeingApp(t, nil)
	spec, _ := a.engines.Spec("fake")
	port := strconv.Itoa(spec.Port)
	red := pngOf(t, flat(100, 50, color.NRGBA{220, 20, 20, 255}))
	gen, err := a.gens.Start(chatReq{Message: "look", Model: "engine:fake", Thinking: "off", Folder: folder, Attachments: []chatAttachment{up("red.png", red)}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sid := gen.sessionID
	a.engines.Stop("fake")
	outside := outsideServer(t, spec.Port, logPath, engineEnv()) // no projector
	g2, _ := a.gens.Start(chatReq{SessionID: sid, Message: "still there?", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g2)
	fix := ": stop the server on port " + port + ", and Chimera starts its own, with its projector, at your next message"
	if sees, why := a.engines.Sees("fake"); sees || why != outsideBlind+fix {
		t.Fatalf("its server started outside Chimera, without its projector: %v %q", sees, why)
	}
	// Its projector's drive away: the advice doesn't promise it.
	if err := os.Rename(proj, proj+".away"); err != nil {
		t.Fatal(err)
	}
	if _, why := a.engines.Sees("fake"); why != outsideBlind+": stop the server on port "+port+", and Chimera starts its own at your next message, but that one won't see pictures either: its vision projector isn't at "+proj+" (is the drive plugged in?)" {
		t.Fatalf("its projector away, the advice: %q", why)
	}
	os.Rename(proj+".away", proj)
	// Stopped, as the advice says: let go of once Chimera looks, before any message.
	stopOutside(t, outside, spec.Port)
	if sees, why := a.engines.Sees("fake"); !sees || why != "" {
		t.Fatalf("its server stopped: %v %q", sees, why)
	}
	if v := engineView(t, a, "fake"); v.External || v.Status != "stopped" || !v.Sees || v.NoSight != "" {
		t.Fatalf("its server stopped, the view: %+v", v)
	}
	// A new picture in the chat that sees: shown to Chimera's own server, with its projector.
	g3, _ := a.gens.Start(chatReq{SessionID: sid, Message: "and this one?", Model: "engine:fake", Thinking: "off",
		Attachments: []chatAttachment{up("blue.png", pngOf(t, flat(80, 40, color.NRGBA{20, 20, 220, 255})))}})
	waitSaved(t, a, g3)
	sess, _ := a.sessions.Get(sid)
	if m, r := sess.Messages[4], sess.Messages[5]; shownCount(m.Attached) != 1 || r.Content != "Hello there. I see 1 picture." || r.Note != "" || lastRequest(t, logPath)["_mmproj"] != proj {
		t.Fatalf("a new picture once its server stopped: %d shown, the reply %q, its note %q", shownCount(m.Attached), r.Content, r.Note)
	}

	// The same with a new chat.
	a.engines.Stop("fake")
	outside = outsideServer(t, spec.Port, logPath, engineEnv())
	if f := runHi(t, a); f.Type != "done" {
		t.Fatalf("%+v", f)
	}
	if sees, why := a.engines.Sees("fake"); sees || why != outsideBlind+fix {
		t.Fatalf("its server started outside Chimera again: %v %q", sees, why)
	}
	stopOutside(t, outside, spec.Port)
	g4, err := a.gens.Start(chatReq{Message: "what is this?", Model: "engine:fake", Thinking: "off", Attachments: []chatAttachment{up("red.png", red)}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g4)
	s4, _ := a.sessions.Get(g4.sessionID)
	parts, _ := lastRequest(t, logPath)["messages"].([]any)[1].(map[string]any)["content"].([]any)
	if !s4.Start.Sees || len(parts) != 2 || parts[0].(map[string]any)["type"] != "image_url" || s4.Messages[1].Content != "Hello there. I see 1 picture." {
		t.Fatalf("a new chat once its server stopped: sees %v, %d parts, the reply %q", s4.Start.Sees, len(parts), s4.Messages[1].Content)
	}
}

// A server started outside Chimera is asked whether it sees for the projector engines.json names
// now: one adopted before engines.json named it (or turned tools on) is asked at the next reply,
// and meanwhile a new chat is promised what engines.json promises, as for a stopped engine. One that
// sees then shows a new chat its pictures; one that doesn't says so, with what to do about it.
func TestAServerStartedOutsideChimeraIsAskedAboutTheProjectorNamedNow(t *testing.T) {
	for _, c := range []struct {
		name           string
		sees, toolsOff bool
	}{{"a projector named later, a server that sees", true, false}, {"a projector named later, a server that doesn't", false, false},
		{"tools turned on later, a server that doesn't", false, true}} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
			t.Setenv("HOME", home)
			proj := fakeProjector(t, "mmproj-fake.gguf", true)
			off := false
			a, logPath := engineApp(t, func(s *EngineSpec) {
				if c.toolsOff {
					s.Vision, s.Tools = proj, &off
				}
			})
			spec, _ := a.engines.Spec("fake")
			env := engineEnv()
			if c.sees {
				env = engineEnv(spec.visionEnv(proj)...)
			}
			outsideServer(t, spec.Port, logPath, env)
			// It's asked for its window and its places as it's adopted, and once more about its sight, for the projector.
			asked := func() int { return strings.Count(readText(logPath+".props"), "\n") - 1 }
			if f := runHi(t, a); f.Type != "done" || asked() != 0 {
				t.Fatalf("adopted: %+v, asked %d times", f, asked())
			}
			// engines.json names its projector now, with tools on.
			spec.Vision, spec.Tools = proj, nil
			b, _ := json.Marshal([]EngineSpec{spec})
			ej := filepath.Join(a.dataDir, "engines.json")
			os.WriteFile(ej, b, 0o644)
			touch(t, ej)
			if sees, why := a.engines.Sees("fake"); !sees || why != "" {
				t.Fatalf("named since it was adopted, a new chat is promised: %v %q", sees, why)
			}
			if v := engineView(t, a, "fake"); !v.External || !v.Sees || v.NoSight != "" || asked() != 0 {
				t.Fatalf("named since it was adopted, the view: %+v, asked %d times", v, asked())
			}
			up := uploader(t, a)
			gen, err := a.gens.Start(chatReq{Message: "what is this?", Model: "engine:fake", Thinking: "off",
				Attachments: []chatAttachment{up("red.png", pngOf(t, flat(100, 50, color.NRGBA{220, 20, 20, 255})))}})
			if err != nil {
				t.Fatal(err)
			}
			waitSaved(t, a, gen)
			sess, _ := a.sessions.Get(gen.sessionID)
			r := sess.Messages[1]
			content := lastRequest(t, logPath)["messages"].([]any)[1].(map[string]any)["content"]
			fix := ": stop the server on port " + strconv.Itoa(spec.Port) + ", and Chimera starts its own, with its projector, at your next message"
			if c.sees {
				if parts, _ := content.([]any); !sess.Start.Sees || len(parts) != 2 || r.Content != "Hello there. I see 1 picture." || r.Note != "" || asked() != 1 {
					t.Fatalf("a server that sees: chat sees %v, sent %v, the reply %q (%q), asked %d times", sess.Start.Sees, content, r.Content, r.Note, asked())
				}
				if sees, why := a.engines.Sees("fake"); !sees || why != "" {
					t.Fatalf("its own word: %v %q", sees, why)
				}
			} else {
				if s, _ := content.(string); !sess.Start.Sees || !strings.HasPrefix(s, picturesGoneLine+"\n\nwhat is this?") || asked() != 1 ||
					r.Note != "Fake Flash couldn't see this chat's pictures in this reply: "+outsideBlind+fix+". A line saying so went in their place." {
					t.Fatalf("a server that doesn't see: chat sees %v, sent %v, the note %q, asked %d times", sess.Start.Sees, content, r.Note, asked())
				}
				if sees, why := a.engines.Sees("fake"); sees || why != outsideBlind+fix {
					t.Fatalf("its own word: %v %q", sees, why)
				}
			}
			// Asked once for that projector.
			g2, _ := a.gens.Start(chatReq{SessionID: sess.ID, Message: "and now?", Model: "engine:fake", Thinking: "off"})
			waitSaved(t, a, g2)
			if asked() != 1 {
				t.Fatalf("asked %d times", asked())
			}
		})
	}
}

// A Stop by hand while a reply waits to read its engine's projector again (macOS holding the read
// until the person answers its prompt) holds: the reply ends at once, while its server is still
// stopping, without the engine started again for it, and typing doesn't start it either, as after
// any Stop by hand. Nor does a start for a reply that has ended, once the engine has stopped.
func TestAStopByHandWhileAReplyReadsTheProjectorHolds(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads a file whatever its mode")
	}
	folder, _ := toolFolder(t)
	slow := filepath.Join(t.TempDir(), "slow")
	a, _, proj, _, up := seeingApp(t, func(s *EngineSpec) {
		// Slow to stop once slow is there, as InferSSD saving its cache as it stops.
		s.Command = []string{"/bin/sh", "-c", "slow() { [ -e " + shQuote(slow) + " ] && sleep 4; }; " +
			`trap 'slow; kill $pid 2>/dev/null; wait $pid; exit 0' INT TERM; ` + standInWords(s) + " & pid=$!; wait $pid"}
	})
	t.Cleanup(func() { os.Chmod(proj, 0o644) })
	gen, err := a.gens.Start(chatReq{Message: "look", Model: "engine:fake", Thinking: "off", Folder: folder,
		Attachments: []chatAttachment{up("red.png", pngOf(t, flat(100, 50, color.NRGBA{220, 20, 20, 255})))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sid := gen.sessionID
	// Started again while its projector couldn't be read: that's remembered.
	a.engines.Stop("fake")
	if err := os.Chmod(proj, 0); err != nil {
		t.Fatal(err)
	}
	g2, _ := a.gens.Start(chatReq{SessionID: sid, Message: "and now?", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g2)
	spec, _ := a.engines.Spec("fake")
	key := visionKey(spec, proj)
	// Its next read is held up, as macOS holds it until the person answers.
	hold := make(chan struct{})
	a.engines.mu.Lock()
	b, known := a.engines.blind[key]
	a.engines.rereads[key] = hold
	a.engines.mu.Unlock()
	t.Cleanup(func() {
		a.engines.mu.Lock()
		delete(a.engines.rereads, key)
		a.engines.mu.Unlock()
		close(hold)
	})
	if !known || !b.unread {
		t.Fatalf("not remembered as unread: %v %+v", known, b)
	}
	os.Chmod(proj, 0o644)
	g3, _ := a.gens.Start(chatReq{SessionID: sid, Message: "and again?", Model: "engine:fake", Thinking: "off"})
	said := statusesOf(g3)
	for end := time.Now().Add(10 * time.Second); !strings.Contains(said(), "Reading Fake Flash's vision projector"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("it didn't wait to read its projector: %s", said())
		}
	}
	os.WriteFile(slow, nil, 0o644)
	began, stopped := time.Now(), make(chan struct{})
	go func() { a.engines.StopByHand("fake"); close(stopped) }()
	waitFinal(t, g3)
	if took := time.Since(began); took > 2*time.Second {
		t.Fatalf("the reply ended only once its server had stopped, %.1f s after the Stop by hand", took.Seconds())
	}
	<-stopped
	waitSaved(t, a, g3)
	if v := engineView(t, a, "fake"); !v.HandStop || v.Status != "stopped" {
		t.Fatalf("after its Stop by hand: %+v", v)
	}
	if why := a.engines.TypingStartBlocked("fake"); why == "" {
		t.Fatal("typing would start it again after its Stop by hand")
	}
	// A start for a reply that has ended meanwhile, once the engine has stopped: it claims nothing.
	done, cancel := context.WithCancel(context.Background())
	cancel()
	if err := a.engines.Start(done, "fake", nil); err == nil {
		t.Fatal("a start for a reply that had ended went on")
	}
	if v := engineView(t, a, "fake"); !v.HandStop || v.Status != "stopped" || a.engines.TypingStartBlocked("fake") == "" {
		t.Fatalf("a start for a reply that had ended undid the Stop by hand: %+v", v)
	}
}
