//go:build !windows

package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// ggufWithWindow is the start of a GGUF file that says its model takes n tokens.
func ggufWithWindow(n uint32) []byte {
	var b bytes.Buffer
	w := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	str := func(s string) { w(uint64(len(s))); b.WriteString(s) }
	b.WriteString("GGUF")
	w(uint32(3))
	w(uint64(0)) // tensors
	w(uint64(1)) // key-values
	str("deepseek41.context_length")
	w(uint32(4))
	w(n)
	return b.Bytes()
}

// On Nov 11, after a rebuild, macOS held Chimera's open() of DeepSeek's file on
// EnvoyStripe until the person answered its prompt to let Chimera read the drive,
// and the whole window waited with it: the engines' view read the file's window
// with their lock held. A named pipe opens the same way (open() doesn't return
// until something opens it to write), so here it stands in for that file.
func TestAModelFileThatWontOpenDoesntHoldUpTheWindow(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "m.gguf")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Fatal(err)
	}
	spec := []map[string]any{{"id": "slow", "name": "Slow Model", "command": []string{"/bin/sleep", "600"}, "port": 59995, "model_paths": []string{fifo}}}
	b, _ := json.Marshal(spec)
	if err := os.WriteFile(filepath.Join(dir, "engines.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	oldWait, oldNote := modelReadWait, modelWaitNote
	modelReadWait, modelWaitNote = 100*time.Millisecond, 400*time.Millisecond
	t.Cleanup(func() { modelReadWait, modelWaitNote = oldWait, oldNote })
	a := &App{dataDir: dir, subs: map[chan struct{}]struct{}{}, quit: make(chan struct{})}
	a.engines = NewEngineManager(a, dir)
	var writer *os.File
	t.Cleanup(func() { // let the reader go, whatever happened
		if writer == nil {
			if w, err := os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
				w.Close()
			}
		}
	})

	start := time.Now()
	v := a.engines.Views()
	if took := time.Since(start); took > time.Second {
		t.Fatalf("the window waited %s for the model file", took)
	}
	if v[0].MaxContext != 0 || v[0].Waiting != "" {
		t.Fatalf("at first: %+v", v[0])
	}
	// Everything else goes on meanwhile, and the file isn't read twice at once.
	done := make(chan bool, 1)
	go func() {
		a.engines.Running("slow")
		a.engines.Name("slow")
		a.engines.Models()
		a.engines.Views()
		done <- true
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the engines were held up by the model file")
	}
	a.engines.mu.Lock()
	n := len(a.engines.reading)
	a.engines.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d reads of the file under way", n)
	}

	// A while later the window says what it's waiting for.
	time.Sleep(500 * time.Millisecond)
	if w := a.engines.Views()[0].Waiting; !strings.Contains(w, "if macOS asks whether Chimera may access it, click Allow") {
		t.Fatalf("waiting: %q", w)
	}
	if w := a.engines.WaitingFor(fifo); w == "" {
		t.Fatal("the start line wouldn't say it")
	}

	// It opens (the person said yes): its window is known, and the note goes.
	var err error
	if writer, err = os.OpenFile(fifo, os.O_WRONLY, 0); err != nil {
		t.Fatal(err)
	}
	writer.Write(ggufWithWindow(65536))
	writer.Close()
	deadline := time.Now().Add(3 * time.Second)
	for {
		v := a.engines.Views()[0]
		if v.MaxContext == 65536 && v.Waiting == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("after it opened: %+v", v)
		}
		time.Sleep(50 * time.Millisecond)
	}
	// And a file that opens at once is read before the window is answered.
	quick := filepath.Join(dir, "q.gguf")
	os.WriteFile(quick, ggufWithWindow(32768), 0o644)
	a.engines.mu.Lock()
	got := a.engines.modelMaxLocked(quick)
	a.engines.mu.Unlock()
	if got != 32768 {
		t.Fatalf("a file that opens at once: %d", got)
	}
}
