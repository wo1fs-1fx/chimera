package main

import (
	"bytes"
	"encoding/binary"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// writeTestGGUF writes a GGUF v3 file of the named tensors, each `size` bytes of its own fill byte, and returns
// each tensor's absolute offset.
func writeTestGGUF(t *testing.T, path string, layers int, names []string, size int) map[string]int64 {
	t.Helper()
	var b bytes.Buffer
	le := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	str := func(s string) { le(uint64(len(s))); b.WriteString(s) }
	b.WriteString("GGUF")
	le(uint32(3))
	le(uint64(len(names)))
	le(uint64(3))
	str("general.architecture")
	le(uint32(8))
	str("test")
	str("test.block_count")
	le(uint32(4))
	le(uint32(layers))
	str("general.alignment")
	le(uint32(4))
	le(uint32(32))
	for i, n := range names {
		str(n)
		le(uint32(1))
		le(uint64(size))
		le(uint32(0))
		le(uint64(i * size))
	}
	start := (b.Len() + 31) / 32 * 32
	b.Write(make([]byte, start-b.Len()))
	offs := map[string]int64{}
	for i, n := range names {
		offs[n] = int64(b.Len())
		b.Write(bytes.Repeat([]byte{byte(i + 1)}, size))
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return offs
}

func TestAStageFetchesOnlyWhatItReads(t *testing.T) {
	src := t.TempDir()
	const size = 4 << 20 // tensors far enough apart that the stage's ranges don't merge across the ones it skips
	names := []string{"token_embd.weight", "blk.0.ffn.weight", "blk.1.ffn.weight", "blk.2.ffn.weight", "output.weight"}
	shard := filepath.Join(src, "m.gguf")
	offs := writeTestGGUF(t, shard, 3, names, size)
	runner := filepath.Join(src, "runner")
	if err := os.WriteFile(runner, []byte("#!/bin/sh\necho stage\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	m, err := buildPoolManifest(shard, 2, 0, []string{runner})
	if err != nil {
		t.Fatal(err)
	}
	if m.First != 2 || m.Last != 3 || m.Layers != 3 {
		t.Fatalf("stage [%d, %d) of %d, want [2, 3) of 3", m.First, m.Last, m.Layers)
	}
	srv := httptest.NewServer(poolServeHandler("tok", m, map[string]string{"m.gguf": shard}, map[string]string{"runner": runner}))
	defer srv.Close()

	out := t.TempDir()
	moved, err := poolFetch(srv.URL+"/tok", out, 2, func(string, ...any) {})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(out, "m.gguf"))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile(shard)
	if len(got) != len(want) {
		t.Fatalf("the shard is %d bytes, want its full %d", len(got), len(want))
	}
	// the header, layer 2 and the output head as they are; the embedding and layers 0 and 1 never sent
	if !bytes.Equal(got[:offs["token_embd.weight"]], want[:offs["token_embd.weight"]]) {
		t.Error("the header differs")
	}
	for _, n := range []string{"blk.2.ffn.weight", "output.weight"} {
		if !bytes.Equal(got[offs[n]:offs[n]+size], want[offs[n]:offs[n]+size]) {
			t.Errorf("%s differs", n)
		}
	}
	for _, n := range []string{"token_embd.weight", "blk.0.ffn.weight", "blk.1.ffn.weight"} {
		if !bytes.Equal(got[offs[n]:offs[n]+size], make([]byte, size)) {
			t.Errorf("%s was sent: a stage of layer 2 never reads it", n)
		}
	}
	if r, err := os.ReadFile(filepath.Join(out, "runner")); err != nil || string(r) != "#!/bin/sh\necho stage\n" {
		t.Fatalf("the runner: %q %v", r, err)
	}
	if st, _ := os.Stat(filepath.Join(out, "runner")); st.Mode()&0o111 == 0 {
		t.Error("the runner isn't executable")
	}
	if wantMoved := m.Bytes; moved != wantMoved {
		t.Errorf("moved %d bytes, the manifest says %d", moved, wantMoved)
	}
	if moved >= int64(len(want)) {
		t.Errorf("moved %d bytes of a %d-byte model", moved, len(want))
	}
	// again: everything is there, nothing moves
	again, err := poolFetch(srv.URL+"/tok", out, 2, func(string, ...any) {})
	if err != nil || again != 0 {
		t.Fatalf("a second fetch moved %d bytes (%v)", again, err)
	}
	// a wrong token finds nothing
	if _, err := poolFetch(srv.URL+"/nope", t.TempDir(), 1, func(string, ...any) {}); err == nil {
		t.Error("a wrong token fetched")
	}
}

func TestStageWantsTheRightTensors(t *testing.T) {
	cases := []struct {
		name        string
		first, last int
		want        bool
	}{
		{"blk.0.attn.weight", 0, 20, true},
		{"blk.19.ffn_up_exps.weight", 0, 20, true},
		{"blk.20.ffn_up_exps.weight", 0, 20, false},
		{"token_embd.weight", 0, 20, true},
		{"token_embd.weight", 20, 40, false},
		{"output.weight", 20, 40, true},
		{"output_norm.weight", 0, 20, false},
		{"blk.1.engram_embd.weight", 20, 40, false},
		{"blk.14.engram_embd.weight", 0, 20, true},
	}
	for _, c := range cases {
		if got := poolStageWants(c.name, c.first, c.last, 40); got != c.want {
			t.Errorf("%s in [%d, %d): %v, want %v", c.name, c.first, c.last, got, c.want)
		}
	}
}
