package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// What a person may put in the field: a page however it's written, or a file's path, which isn't taken for one.
func TestAnAddressOnHuggingFace(t *testing.T) {
	for in, want := range map[string]bigPage{
		"https://huggingface.co/acme/Kolibri-90B-GGUF":                                           {Repo: "acme/Kolibri-90B-GGUF"},
		" huggingface.co/acme/Kolibri-90B-GGUF/ ":                                                {Repo: "acme/Kolibri-90B-GGUF"},
		"http://www.HuggingFace.co/acme/Kolibri_90B.GGUF?library=llama.cpp#files":                {Repo: "acme/Kolibri_90B.GGUF"},
		"https://huggingface.co/acme/Kolibri-90B-GGUF/tree/main":                                 {Repo: "acme/Kolibri-90B-GGUF"},
		"https://huggingface.co/acme/Kolibri-90B-GGUF/tree/main/UD-Q4_K_XL":                      {Repo: "acme/Kolibri-90B-GGUF", At: "UD-Q4_K_XL"},
		"https://huggingface.co/acme/Kolibri-90B-GGUF/blob/v2/some%20files/a.gguf?download=true": {Repo: "acme/Kolibri-90B-GGUF", Rev: "v2", At: "some files/a.gguf"},
		"hf.co/acme/Kolibri-90B-GGUF:Q4_K_M":                                                     {Repo: "acme/Kolibri-90B-GGUF", At: "Q4_K_M"},
		"acme/Kolibri-90B-GGUF":                                                                  {Repo: "acme/Kolibri-90B-GGUF"},
		"acme/Kolibri-90B-GGUF:IQ4_XS":                                                           {Repo: "acme/Kolibri-90B-GGUF", At: "IQ4_XS"},
	} {
		if got, is, err := bigPageOf(in); !is || err != nil || got != want {
			t.Errorf("%q: %+v, %v, %v", in, got, is, err)
		}
	}
	for _, in := range []string{"", "/Volumes/Fast/a.gguf", "~/Models/a.gguf", "models/a.gguf", "./acme/model", "../acme/model", "file:///Users/alex/a.gguf", `C:\Models\a.gguf`, "a.gguf", "/acme/model", "a/b/c"} {
		if got, is, err := bigPageOf(in); is || err != nil {
			t.Errorf("%q is taken for a page: %+v, %v", in, got, err)
		}
	}
	for _, in := range []string{"https://example.com/acme/model", "https://huggingface.co", "https://huggingface.co/acme", "https://huggingface.co/datasets/acme/words", "https://huggingface.co/acme/../etc", "https://huggingface.co.example.com/acme/model", "hf.co/acme/%2e%2e"} {
		if got, is, err := bigPageOf(in); !is || err == nil {
			t.Errorf("%q: %+v, %v, %v", in, got, is, err)
		}
	}
}

// The files of some real pages (Dec 2026), as "path size in GB", and the builds on them. What only goes beside a model
// isn't one, and one that isn't all there is left out.
func TestTheBuildsOnAPage(t *testing.T) {
	split := func(stem string, of int, gb float64) (out []string) {
		for i := 1; i <= of; i++ {
			out = append(out, fmt.Sprintf("%s-%05d-of-%05d.gguf %g", stem, i, of, gb/float64(of)))
		}
		return out
	}
	for _, c := range []struct {
		page  string
		files []string
		want  string // name and size of each, the smallest first
		torn  string
	}{
		{"builds in folders, and what goes beside them", slices.Concat(
			split("Qwen3.8-Flash-Next-IQ4_XS/Qwen3.8-Flash-Next-IQ4_XS", 3, 97.7), split("Qwen3.8-Flash-Next-Q4_K_M/Qwen3.8-Flash-Next-Q4_K_M", 4, 119.6),
			split("Qwen3.8-Flash-Next-Q8_0/Qwen3.8-Flash-Next-Q8_0", 6, 188.3), split("Qwen3.8-Flash-Next-bf16/Qwen3.8-Flash-Next-bf16", 9, 354),
			[]string{"Qwen3.8-Flash-Next-imatrix.gguf 0.6", "mmproj-Qwen3.8-Flash-Next-f16.gguf 0.9", "mtp-Qwen3.8-Flash-Next-Q4_0.gguf 2.2"}),
			"IQ4_XS 98, Q4_K_M 120, Q8_0 188, bf16 354", ""},
		{"whole files and split ones", slices.Concat(split("UD-Q4_K_XL/NemoChonk-Nano-95B-A7B-Preview-UD-Q4_K_XL", 2, 53.4),
			[]string{"NemoChonk-Nano-95B-A7B-Preview-UD-IQ2_XXS.gguf 26.8", "NemoChonk-Nano-95B-A7B-Preview-UD-Q3_K_XL.gguf 49.9", "mmproj-BF16.gguf 3.4", "mtp/mtp-NemoChonk-Nano-95B-A7B-Preview-BF16.gguf 5.1"}),
			"UD-IQ2_XXS 27, UD-Q3_K_XL 50, UD-Q4_K_XL 53", ""},
		{"a table that a build needs, kept apart", slices.Concat(split("DeepSeek-V4.1-Flash-1017-GSQ-RCO-IQ1_M", 6, 145)[:5], split("DeepSeek-V4.1-Flash-1017-GSQ-RCO-IQ2_XS", 6, 186)[:5],
			[]string{"DeepSeek-V4.1-Flash-Engram-IQ4_NL.gguf 110.6", "mmproj-DeepSeek-V4.1-Flash-1017-BF16.gguf 1"}), "", "part 6 of 6"},
		{"imatrix in a model's own name", []string{"DeepSeek-V4.1-Flash-1017-IQ2_XXS-Q2_K-imatrix.gguf 365.8", "DeepSeek-V4.1-Flash-Q2.gguf 365.7", "DeepSeek-V4.1-Flash-Vision.gguf 1"},
			"Q2 366, 1017-IQ2_XXS-Q2_K-imatrix 366", ""},
		{"builds with a smaller table", slices.Concat(split("IQ2_XS/DeepSeek-V4.1-Flash-1214-GSQ-RCO-IQ2_XS", 7, 292.2), split("IQ2_XS-Engram-Q2_K/DeepSeek-V4.1-Flash-1214-GSQ-RCO-IQ2_XS-Engram-Q2_K", 7, 246.1),
			[]string{"DeepSeek-V4.1-Flash-1214-DSpark.gguf 8.5"}), "IQ2_XS-Engram-Q2_K 246, IQ2_XS 292", ""},
		{"one build", split("Ergo-MXFP4", 7, 622), "MXFP4 622", ""},
		{"no model", []string{"mmproj-F16.gguf 1", "imatrix_unsloth.gguf 0.8"}, "", ""},
	} {
		var files []bigFileSpec
		for _, f := range c.files {
			name, gb, _ := strings.Cut(f, " ")
			n, _ := strconv.ParseFloat(gb, 64)
			files = append(files, bigFileSpec{Path: name, SaveAs: path.Base(name), Size: int64(n * 1e9)})
		}
		rand.Shuffle(len(files), func(i, j int) { files[i], files[j] = files[j], files[i] })
		got, torn := buildsOn(files)
		var said []string
		for _, b := range got {
			said = append(said, fmt.Sprintf("%s %.0f", b.Name, float64(b.Bytes)/1e9))
			if m := ggufSplitRe.FindStringSubmatch(b.files[0].SaveAs); m != nil && m[2] != "00001" {
				t.Errorf("%s: %s begins with %s", c.page, b.Name, b.files[0].SaveAs)
			}
		}
		if s := strings.Join(said, ", "); s != c.want || torn != c.torn {
			t.Errorf("%s: %q, torn %q; want %q, %q", c.page, s, torn, c.want, c.torn)
		}
	}
	if got := []int{bitsOf("UD-IQ1_S"), bitsOf("Q4_K_M"), bitsOf("bf16"), bitsOf("Q8_0"), bitsOf("MXFP4"), bitsOf("TQ1_0"), bitsOf("1017-IQ2_XXS-Q2_K-imatrix"), bitsOf("special")}; !slices.Equal(got, []int{1, 4, 16, 8, 4, 1, 2, 0}) {
		t.Errorf("bits: %v", got)
	}
	page := []bigFileSpec{{SaveAs: "mmproj-F32.gguf", Size: 3}, {SaveAs: "mmproj-BF16.gguf", Size: 2}, {SaveAs: "mmproj-F16.gguf", Size: 2}, {SaveAs: "mtp-a-shared-Q4_0.gguf", Size: 1}, {SaveAs: "mtp-a-BF16.gguf", Size: 7}, {SaveAs: "mtp-a-Q8_0.gguf", Size: 4}}
	if f, ok := goesWith(page, "mmproj", "f16", "bf16"); !ok || f.SaveAs != "mmproj-F16.gguf" {
		t.Errorf("its eyes: %+v", f)
	}
	if f, ok := goesWith(page, "mtp-", "q4_0", "q8_0"); !ok || f.SaveAs != "mtp-a-Q8_0.gguf" {
		t.Errorf("what writes ahead: %+v", f)
	}
	if _, ok := goesWith(page[3:4], "mtp-", "q4_0"); ok {
		t.Error("one that shares its words with the model")
	}
}

// Which of a page's builds is offered: what it keeps of the model is held against how fast it would write here. Four
// bits a number are as good as more; fewer are taken for speed, and one bit only where nothing else would run.
func TestWhichBuildIsOffered(t *testing.T) {
	var all []bigPageBuild
	var speeds []float64
	add := func(name string, gb, speed float64) {
		all, speeds = append(all, bigPageBuild{Name: name, Bytes: int64(gb * 1e9)}), append(speeds, speed)
	}
	pick := func(by float64) string {
		return all[pickOf(all, func(i int) float64 { return speeds[i] * by })].Name
	}
	add("IQ1_S", 66, 60)
	add("UD-Q2_K_XL", 80, 40)
	add("IQ3_XXS", 84, 33)
	add("IQ4_XS", 98, 23)
	add("Q4_K_M", 120, 14)
	add("Q8_0", 188, 11)
	add("BF16", 354, 4)
	for by, want := range map[float64]string{1: "IQ4_XS", 2: "Q4_K_M", 9: "Q4_K_M", 0.6: "IQ3_XXS", 0.2: "IQ3_XXS", 0: "IQ1_S"} {
		if got := pick(by); got != want {
			t.Errorf("%g times as quick: %s, want %s", by, got, want)
		}
	}
	speeds = []float64{4, 0, 0, 0, 0, 0, 0}
	if got := pick(1); got != "IQ1_S" {
		t.Errorf("the only one that runs: %s", got)
	}
	all, speeds = all[5:], []float64{30, 25} // there may be big ones only
	if got := pick(1); got != "BF16" {
		t.Errorf("of big ones only: %s", got)
	}
}

// How much of a file is its beginning, whatever is in it: cut anywhere it says that it goes on, and nonsense is refused.
func TestWhereAModelsBeginningEnds(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.gguf")
	data := testGGUF(t, file, "qwen4exp", "Kolibri 90B", "90B", 4096, 0, 3, []testTensor{{"token_embd.weight", 32}, {"blk.0.ffn_up_exps.weight", 100}})
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	n, err := ggufHeadLen(b)
	if err != nil || (n+31)/32*32 != len(b)-int(data) {
		t.Fatalf("%d of %d, %v", n, len(b), err)
	}
	for i := range n {
		if _, err := ggufHeadLen(b[:i]); !errors.Is(err, errBigShort) {
			t.Fatalf("cut at %d: %v", i, err)
		}
	}
	if m, err := ggufHeadLen(b[:n]); err != nil || m != n {
		t.Errorf("just all of it: %d, %v", m, err)
	}
	r := rand.New(rand.NewPCG(3, 4))
	for range 20_000 { // never a crash, nor a wait
		c := slices.Clone(b[:n])
		for range 1 + r.IntN(4) {
			c[4+r.IntN(n-4)] = byte(r.Uint32())
		}
		if m, err := ggufHeadLen(c); err == nil && (m < 24 || m > n) {
			t.Fatalf("%d", m)
		}
	}
	for what, c := range map[string][]byte{"another kind of file": append([]byte("PK\x03\x04"), b[4:]...), "more keys than any has": func() []byte { c := slices.Clone(b); binary.LittleEndian.PutUint64(c[16:], 1<<40); return c }(),
		"a word longer than any file": func() []byte { c := slices.Clone(b); binary.LittleEndian.PutUint64(c[24:], 1<<62); return c }()} {
		if _, err := ggufHeadLen(c); !errors.Is(err, errNotGGUF) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// put puts a file on the page: those bytes, and zeros after them when it's to be longer than that.
func (h *bigHub) put(repo, name string, b []byte, size int64) bigFileSpec {
	size = max(size, int64(len(b)))
	sum := sha256.Sum256(b)
	if size > int64(len(b)) { // nobody checks one like that
		sum = sha256.Sum256(fmt.Appendf(nil, "%s %s %d", repo, name, size))
	}
	f := bigFileSpec{Repo: repo, Rev: strings.Repeat("ab", 20), Path: name, Size: size, SHA256: hex.EncodeToString(sum[:]), Role: "model", SaveAs: path.Base(name)}
	h.mu.Lock()
	h.files["/"+repo+"/resolve/"+f.Rev+"/"+name], h.long["/"+repo+"/resolve/"+f.Rev+"/"+name] = b, size
	h.mu.Unlock()
	return f
}

// hfPage is what the stand-in's API says of a model's page. A page's branch has a key of its own: "acme/Model@v2".
type hfPage struct {
	about map[string]any // beside its commit, which is its files'
	files []bigFileSpec
}

// lists has its API say that of those pages. It gives a page's files in two parts, with other things among them.
func (h *bigHub) lists(pages map[string]hfPage) {
	h.api = func(at string) any {
		repo, tree, isTree := strings.Cut(at, "/tree/")
		name, branch, isBranch := strings.Cut(repo, "/revision/")
		if isBranch {
			name += "@" + branch
		}
		if !isTree {
			p, ok := pages[name]
			if !ok {
				return nil
			}
			out := maps.Clone(p.about)
			if out == nil {
				out = map[string]any{}
			}
			if out["sha"] = strings.Repeat("ab", 20); len(p.files) > 0 {
				out["sha"] = p.files[0].Rev
			}
			return out
		}
		sha, _, _ := strings.Cut(tree, "?")
		var all []bigFileSpec
		for key, p := range pages {
			if strings.HasPrefix(key+"@", name+"@") && len(p.files) > 0 && p.files[0].Rev == sha {
				all = p.files
			}
		}
		if half := (len(all) + 1) / 2; strings.Contains(tree, "cursor=2") {
			all = all[half:]
		} else {
			all = all[:half]
		}
		out := []map[string]any{{"type": "directory", "path": "a"}, {"type": "file", "path": "README.md", "size": 12},
			{"type": "file", "path": "../../evil.gguf", "lfs": map[string]any{"oid": strings.Repeat("cd", 32), "size": 5}},
			{"type": "file", "path": "two\nlines-Q4_0.gguf", "lfs": map[string]any{"oid": strings.Repeat("cd", 32), "size": 6}},
			{"type": "file", "path": "Endless-Q4_0.gguf", "lfs": map[string]any{"oid": strings.Repeat("cd", 32), "size": int64(1) << 61}}}
		for _, f := range all {
			out = append(out, map[string]any{"type": "file", "path": f.Path, "size": f.Size, "oid": "1234", "lfs": map[string]any{"oid": f.SHA256, "size": f.Size}})
		}
		return out
	}
}

// ggufBytes are a made-up model's file as it begins, with those keys beside the usual ones.
func ggufBytes(t *testing.T, arch string, no, of int, keys map[string]any, tensors ...testTensor) []byte {
	t.Helper()
	at := filepath.Join(t.TempDir(), "made.gguf")
	testGGUF(t, at, arch, "Kolibri 90B", "90B", 131072, no, of, tensors)
	b, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		more := append(binary.LittleEndian.AppendUint64(nil, uint64(len(k))), k...)
		if s, ok := keys[k].(string); ok {
			more = append(binary.LittleEndian.AppendUint64(binary.LittleEndian.AppendUint32(more, 8), uint64(len(s))), s...)
		} else {
			more = binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(more, 4), uint32(keys[k].(int)))
		}
		b = slices.Concat(b[:24], more, b[24:])
		binary.LittleEndian.PutUint64(b[16:], binary.LittleEndian.Uint64(b[16:])+1)
	}
	return b
}

func quickLooks(t *testing.T) {
	quickBig(t)
	was := bigLookWait
	bigLookWait = time.Millisecond
	t.Cleanup(func() { bigLookWait = was })
	t.Setenv("TMPDIR", t.TempDir()) // where a look keeps its stand-ins, for as long as it takes
}

const kolibriPage = "acme/Kolibri-90B-GGUF"

// kolibri is a page with four builds of one model, as big as real ones: 26, 39, 94 and 188 GB in two parts each, with
// its eyes and what writes ahead beside them. On the made-up Mac with 24 GB the first two are quick, the third is slow
// and the last too big.
func kolibri(t *testing.T, h *bigHub, ssd *fakeSSD) (files []bigFileSpec, made map[string][]bigFileSpec) {
	made = map[string][]bigFileSpec{}
	for _, b := range []struct {
		name  string
		facts ssdFacts
	}{
		{"IQ2_S", ssdFacts{Always: 2e9, Experts: 24e9, PerToken: 5e8}},
		{"IQ3_S", ssdFacts{Always: 3e9, Experts: 36e9, PerToken: 75e7}},
		{"Q4_K_M", ssdFacts{Always: 4e9, Experts: 90e9, PerToken: 45e8}},
		{"Q8_0", ssdFacts{Always: 8e9, Experts: 180e9, PerToken: 9e9}},
	} {
		b.facts.Kind, b.facts.Name, b.facts.Context, b.facts.Thinking = "qwen4exp", "Kolibri 90B", 131072, []string{"off", "high"}
		for i := range 2 {
			made[b.name] = append(made[b.name], h.put(kolibriPage, fmt.Sprintf("%s/Kolibri-90B-%s-%05d-of-00002.gguf", b.name, b.name, i+1),
				ggufBytes(t, "qwen4exp", i, 2, nil, testTensor{"blk.0.ffn_up_exps.weight", 64}), (b.facts.Always+b.facts.Experts)/2))
		}
		files = append(files, made[b.name]...)
		ssd.facts[made[b.name][0].SaveAs] = b.facts
	}
	made["eyes"] = []bigFileSpec{h.put(kolibriPage, "mmproj-F16.gguf", ggufBytes(t, "clip", 0, 0, map[string]any{"clip.projector_type": "qwen3vl_merger"}, testTensor{"v.weight", 8}), 9e8)}
	made["ahead"] = []bigFileSpec{h.put(kolibriPage, "mtp-Kolibri-90B-Q8_0.gguf", ggufBytes(t, "qwen4exp", 0, 0, nil, testTensor{"mtp.weight", 8}), 2e9)}
	return slices.Concat(files, made["eyes"], []bigFileSpec{h.put(kolibriPage, "mmproj-BF16.gguf", ggufBytes(t, "clip", 0, 0, nil, testTensor{"v.weight", 8}), 9e8)}, made["ahead"]), made
}

// A page's address gives a card: the build that does best on this computer, how it would do, and the page's other ones.
// Only the beginnings of some of its files are read for that.
func TestALookAtAPageOnHuggingFace(t *testing.T) {
	quickLooks(t)
	h, ssd := newBigHub(t), newFakeSSD(t, t.TempDir())
	theseOffers(t, h.offerOf("first-1b", "First 1B", 1, 1000, 1000))
	files, made := kolibri(t, h, ssd)
	second := []bigFileSpec{} // another branch, with one build and nothing beside it
	for _, f := range made["IQ2_S"] {
		b := h.bytesOf(f)
		f.Rev = strings.Repeat("cd", 20)
		h.files["/"+f.Repo+"/resolve/"+f.Rev+"/"+f.Path], h.long["/"+f.Repo+"/resolve/"+f.Rev+"/"+f.Path] = b, f.Size
		second = append(second, f)
	}
	about := map[string]any{"id": kolibriPage, "gated": false, "cardData": map[string]any{"license": "apache-2.0"}}
	h.lists(map[string]hfPage{kolibriPage: {about, files}, kolibriPage + "@v2": {map[string]any{"cardData": map[string]any{"license": "other", "license_name": strings.Repeat("our-own \n", 50)}}, second}, "acme/Words": {},
		"acme/Half": {nil, files[1:2]}, "acme/Closed": {map[string]any{"gated": "manual"}, files}})
	dir := t.TempDir()
	a := bigApp(t, dir, ssd)
	look := func(what, build string) bigLooked {
		t.Helper()
		got, err := a.bigs.Add(context.Background(), what, build, false)
		if err != nil || got.Look == nil || got.Name != got.Look.Card.Name || got.ID != "" {
			t.Fatalf("%s %s: %+v, %v", what, build, got, err)
		}
		return *got.Look
	}

	l := look("https://huggingface.co/"+kolibriPage, "")
	var names []string
	for _, b := range l.Builds {
		names = append(names, fmt.Sprintf("%s %d", b.Name, b.Bytes/1e9))
	}
	if l.Build != "IQ3_S" || !slices.Equal(names, []string{"IQ2_S 28", "IQ3_S 41", "Q4_K_M 96", "Q8_0 190"}) || l.Page != kolibriPage {
		t.Errorf("%s of %q on %s", l.Build, names, l.Page)
	}
	if c := l.Card; c.ID != "kolibri-90b" || c.Name != "Kolibri 90B" || c.Fit != "comfortable" || c.Licence != "Apache 2.0" || c.Repo != kolibriPage || c.Bytes != 39e9+9e8+2e9 ||
		c.About != "Takes 42 GB on your drive and up to 12 GB of memory while it runs, and writes about 14 words a second here." || math.Round(c.TokS) != 19 || c.Here != "" {
		t.Errorf("its card: %+v", c)
	}
	if n := h.sent.Load(); n > 8<<20 { // of 351 GB: a megabyte of each build it read, and less of what goes beside one
		t.Errorf("%d bytes were fetched for a look", n)
	}
	if left := inFolder(t, os.TempDir()); len(left) != 0 {
		t.Errorf("a look left %q behind", left)
	}
	if rows := a.bigs.Rows(); len(rows) != 0 || fileExists(filepath.Join(dir, "big-models.json")) {
		t.Errorf("a look set something up: %+v", rows)
	}
	m, err := a.bigs.planned(l.Card.ID)
	if err != nil || m.Page != kolibriPage || m.Build != "IQ3_S" || !slices.EqualFunc(m.Files, slices.Concat(made["IQ3_S"], made["eyes"], made["ahead"]), func(x bigFile, y bigFileSpec) bool { return x.SHA256 == y.SHA256 }) ||
		m.role("projector") == "" || m.role("draft") == "" {
		t.Errorf("what its Download gets: %+v, %v", m, err)
	}
	for range 5 { // the same one each time it's asked
		if again := look(kolibriPage, ""); again.Card.ID != l.Card.ID || again.Build != l.Build {
			t.Errorf("looked at again: %+v", again)
		}
	}

	// Another build, picked by its name, however it does here; the first one's card still gets the first.
	other := look(l.Page, "Q4_K_M")
	if other.Build != "Q4_K_M" || other.Card.Fit != "slow" || other.Card.ID != "kolibri-90b-2" || len(other.Builds) != 4 {
		t.Errorf("another build: %+v", other)
	}
	if most := look(l.Page, "Q8_0"); most.Card.Fit != "too_big" || most.Card.TokS != 0 || most.Card.About != "Takes 191 GB on your drive. Too big for this computer: it would write about a word a second." {
		t.Errorf("the biggest: %+v", most.Card)
	}
	if m, err := a.bigs.planned(l.Card.ID); err != nil || m.Build != "IQ3_S" {
		t.Errorf("the first one now: %+v, %v", m, err)
	}
	// It's kept for some hours, not for good.
	a.bigs.mu.Lock()
	old := a.bigs.looks[other.Card.ID]
	old.at = old.at.Add(-bigLookKeeps)
	a.bigs.looks[other.Card.ID] = old
	a.bigs.mu.Unlock()
	look(l.Page, "")
	if m, err := a.bigs.planned(other.Card.ID); err == nil || len(a.bigs.looks) != 2 {
		t.Errorf("a card from this morning: %+v, %d kept", m, len(a.bigs.looks))
	}
	// A file on the page is its build; a branch is read as it is, and looked at again as that.
	if one := look("https://huggingface.co/"+kolibriPage+"/blob/main/"+made["IQ2_S"][1].Path, ""); one.Build != "IQ2_S" || len(one.Builds) != 4 || one.Page != kolibriPage {
		t.Errorf("a file on the page: %+v", one)
	}
	branch := look("https://huggingface.co/"+kolibriPage+"/tree/v2", "")
	if m, err := a.bigs.planned(branch.Card.ID); err != nil || len(branch.Builds) != 1 || branch.Page != "https://huggingface.co/"+kolibriPage+"/tree/v2" || m.Files[0].Rev != second[0].Rev || len(m.Files) != 2 {
		t.Errorf("a branch: %+v, %+v, %v", branch, m, err)
	}
	if l := branch.Card.Licence; !strings.HasPrefix(l, "Our own our own ") || len(l) > 60 || strings.Contains(l, "\n") {
		t.Errorf("its licence: %q", l)
	}
	if again := look(branch.Page, "IQ2_S"); again.Page != branch.Page || len(again.Builds) != 1 {
		t.Errorf("the branch again: %+v", again)
	}
	// One that runs from the person's own engines.json already says so.
	if err := os.WriteFile(filepath.Join(dir, "engines.json"), []byte(`[{"id":"mine","name":"My Kolibri","command":["/nowhere/run"],"port":59991,"model_paths":["/nowhere/`+made["IQ3_S"][0].SaveAs+`"]}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if c := look(kolibriPage, "").Card; c.Here != "engines.json" || c.HereAs != "My Kolibri" {
		t.Errorf("one of theirs: %+v", c)
	}

	for in, want := range map[string]string{
		"acme/Secret":                    "There's no such page on Hugging Face, or it wants you to sign in first.",
		"acme/Closed":                    "This page wants you to sign in first. Download the files yourself, then add them from your drive.",
		"acme/Words":                     "There's no model on that page that Chimera can run. It needs files that end in .gguf: look for a page of the same model with GGUF in its name.",
		"acme/Half":                      "The model on that page isn't all there: part 1 of 2 is missing.",
		"https://example.com/acme/model": "Chimera gets models from Hugging Face only. Give a page there, or a file on this computer.",
		"hf.co/" + kolibriPage + ":Q5_K": "There's no such file on that page.",
	} {
		if _, err := a.bigs.Add(context.Background(), in, "", false); err == nil || err.Error() != want {
			t.Errorf("%s: %v", in, err)
		}
	}
	// A busy page is asked again; one that can't be reached says that.
	h.say.Store(http.StatusServiceUnavailable)
	h.refuse.Store(2)
	look(kolibriPage, "IQ2_S")
	h.down.Store(true)
	if _, err := a.bigs.Add(context.Background(), kolibriPage, "", false); !errors.Is(err, errBigNoHF) {
		t.Errorf("no internet: %v", err)
	}
	h.down.Store(false)
	// What InferSSD says of a kind it doesn't know is said, and nothing is offered.
	ssd.mu.Lock()
	delete(ssd.facts, made["IQ2_S"][0].SaveAs)
	ssd.mu.Unlock()
	if _, err := a.bigs.Add(context.Background(), kolibriPage, "IQ2_S", false); err == nil || err.Error() != "InferSSD doesn't know this kind of model yet (made-up)." {
		t.Errorf("a kind it doesn't know: %v", err)
	}
	if left := inFolder(t, os.TempDir()); len(left) != 0 {
		t.Errorf("left behind: %q", left)
	}
	ssd.mu.Lock()
	ssd.why = "Needs macOS 15 or newer"
	ssd.mu.Unlock()
	asked := len(h.times)
	if _, err := a.bigs.Add(context.Background(), kolibriPage, "", false); err == nil || err.Error() != "Needs macOS 15 or newer" || len(h.times) != asked {
		t.Errorf("a computer that can't run any: %v", err)
	}
}

// What a page's files say of themselves: a table that lies apart, a model that's no such one, eyes InferSSD can't use.
func TestWhatTheFilesOnAPageSay(t *testing.T) {
	quickLooks(t)
	h, ssd := newBigHub(t), newFakeSSD(t, t.TempDir())
	facts := ssdFacts{Kind: "qwen4exp", Name: "Kolibri 90B", Context: 131072, Always: 3e9, Experts: 36e9, PerToken: 75e7, ChatToken: 8000, Draft: true}
	up := testTensor{"blk.0.ffn_up_exps.weight", 64}
	ple := map[string]any{"qwen4exp.ple.layers": 2}
	page := func(repo string, parts map[string][]byte) hfPage {
		var files []bigFileSpec
		for _, name := range slices.Sorted(maps.Keys(parts)) {
			files = append(files, h.put(repo, name, parts[name], 5e9))
			ssd.facts[path.Base(name)] = facts
		}
		return hfPage{nil, files}
	}
	h.lists(map[string]hfPage{
		"acme/Apart":  page("acme/Apart", map[string][]byte{"Apart-IQ3_S.gguf": ggufBytes(t, "qwen4exp", 0, 0, ple, up)}),
		"acme/Within": page("acme/Within", map[string][]byte{"Within-IQ3_S-00001-of-00002.gguf": ggufBytes(t, "qwen4exp", 0, 2, ple, up), "Within-IQ3_S-00002-of-00002.gguf": ggufBytes(t, "qwen4exp", 1, 2, nil, testTensor{"per_layer_token_embd.weight", 64})}),
		"acme/Torn":   page("acme/Torn", map[string][]byte{"Torn-IQ1_M-00001-of-00002.gguf": ggufBytes(t, "qwen4exp", 0, 2, ple, up), "Torn-Engram-IQ4_NL.gguf": ggufBytes(t, "qwen4exp", 0, 0, nil, testTensor{"per_layer_token_embd.weight", 64})}),
		"acme/Blind":  page("acme/Blind", map[string][]byte{"Blind-Q4_0.gguf": ggufBytes(t, "deepseek41", 0, 0, nil, up), "mmproj-Blind-F16.gguf": ggufBytes(t, "clip", 0, 0, map[string]any{"clip.projector_type": "deepseek41v"}, up)}),
		"acme/Eyes":   page("acme/Eyes", map[string][]byte{"Eyes-Q4_0.gguf": ggufBytes(t, "qwen4exp", 0, 0, nil, up), "mmproj-Eyes-F16.gguf": ggufBytes(t, "clip", 0, 0, map[string]any{"clip.projector_type": "qwen3vl_merger"}, up), "mtp-Eyes-Q4_0.gguf": ggufBytes(t, "qwen4exp", 0, 0, nil, up)}),
		"acme/Tuned":  page("acme/Tuned", map[string][]byte{"Tuned-Q4_0.gguf": ggufBytes(t, "qwen4exp", 0, 0, map[string]any{"qwen4exp.embedding_length": 2048}, up)}), // trained further, without its maker's eyes
		"acme/Zip":    page("acme/Zip", map[string][]byte{"Zip-Q4_0.gguf": append([]byte("PK\x03\x04"), make([]byte, 100)...)}),
		"acme/Helper": page("acme/Helper", map[string][]byte{"Helper-F16.gguf": ggufBytes(t, "clip", 0, 0, map[string]any{"clip.projector_type": "qwen3vl_merger"}, up)}),
		"acme/Dense":  page("acme/Dense", map[string][]byte{"Dense-Q4_0.gguf": ggufBytes(t, "llama", 0, 0, nil, up)}),
	})
	dense := facts
	dense.Experts, dense.PerToken, dense.Always = 0, 0, 5e9
	ssd.facts["Dense-Q4_0.gguf"] = dense
	a := bigApp(t, t.TempDir(), ssd)
	for repo, want := range map[string]string{
		"acme/Apart":  errBigTable.Error(),
		"acme/Torn":   errBigTable.Error(),
		"acme/Zip":    errBigCutOff.Error(),
		"acme/Helper": errBigHelper.Error(),
		"acme/Dense":  "This model needs all of itself for every word, so the SSD can't help. It needs 7.5 GB of memory: try it in Ollama.",
		"acme/Within": "", "acme/Blind": "", "acme/Eyes": "", "acme/Tuned": "",
	} {
		got, err := a.bigs.Add(context.Background(), repo, "", false)
		if want != "" {
			if err == nil || err.Error() != want {
				t.Errorf("%s: %+v, %v", repo, got.Look, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", repo, err)
			continue
		}
		m, err := a.bigs.planned(got.Look.Card.ID)
		if got.Look.Card.Eyes != (m != nil && m.role("projector") != "") {
			t.Errorf("%s: its card says that it brings a vision file: %v", repo, got.Look.Card.Eyes)
		}
		if err != nil || (m.role("projector") != "") != (repo == "acme/Eyes" || repo == "acme/Tuned") || m.role("draft") != "" { // its draft head is inside, so none goes beside it
			t.Errorf("%s gets %+v, %v", repo, m, err)
		} else if i := len(m.Files) - 1; repo == "acme/Tuned" && (m.Files[i].SaveAs != "mmproj-Qwen4-35B-A3B-BF16.gguf" || m.Files[i].Repo == repo || len(m.Files[i].SHA256) != 64) {
			t.Errorf("%s gets other eyes than its maker's: %+v", repo, m.Files[i])
		} else if m.KVKB != 8 { // what its file says a chat takes decides how long one may get
			t.Errorf("%s: %+v", repo, m.bigTraits)
		}
	}
	if left := inFolder(t, os.TempDir()); len(left) != 0 {
		t.Errorf("left behind: %q", left)
	}
}

// The page of one that's in the list: its card is the list's own, so that nobody downloads it twice; and where only the
// list knows how its files go together, that's what the person is told.
func TestThePageOfOneInTheList(t *testing.T) {
	quickLooks(t)
	h, ssd := newBigHub(t), newFakeSSD(t, t.TempDir())
	up := testTensor{"blk.0.ffn_up_exps.weight", 64}
	apart := h.put("acme/Apart", "Apart-IQ3_S.gguf", ggufBytes(t, "qwen4exp", 0, 0, map[string]any{"qwen4exp.ple.layers": 2}, up), 0)
	whole := h.put("acme/Whole", "Whole-IQ3_S.gguf", ggufBytes(t, "qwen4exp", 0, 0, nil, up), 0)
	bigger := h.put("acme/Whole", "Whole-Q4_K_M.gguf", ggufBytes(t, "qwen4exp", 0, 0, nil, testTensor{"blk.0.ffn_up_exps.weight", 128}), 0)
	h.lists(map[string]hfPage{"acme/Apart": {nil, []bigFileSpec{apart}}, "acme/Whole": {nil, []bigFileSpec{whole, bigger}}})
	ssd.facts[whole.SaveAs] = ssdFacts{Kind: "qwen4exp", Name: "Whole", Context: 131072, Always: 2e9, Experts: 24e9, PerToken: 5e8}
	ssd.facts[bigger.SaveAs] = ssd.facts[whole.SaveAs]
	listed := func(id, name string, f bigFileSpec) bigOffer {
		o := h.offerOf(id, name, 1, 1000, 500)
		o.Builds[0].Files[0] = f // its eyes are from another page
		return o
	}
	theseOffers(t, listed("apart-1b", "Apart 1B", apart), listed("whole-1b", "The Whole One", whole))
	dir := t.TempDir()
	a := bigApp(t, dir, ssd)
	if _, err := a.bigs.Add(context.Background(), "acme/Apart", "", false); err == nil || err.Error() != "That page's model is Apart 1B, which is in the list above." {
		t.Errorf("one whose table lies apart: %v", err)
	}
	card := func(build string) BigCard {
		t.Helper()
		got, err := a.bigs.Add(context.Background(), "acme/Whole", build, false)
		if err != nil {
			t.Fatal(err)
		}
		if i := slices.IndexFunc(got.Look.Builds, func(b bigPageBuild) bool { return b.Name == build }); got.Name != got.Look.Card.Name || got.Look.Builds[i].Bytes != got.Look.Card.Bytes {
			t.Errorf("%s: %+v", build, got.Look)
		}
		return got.Look.Card
	}
	if c := card("IQ3_S"); c != a.bigs.View().Cards[1] || c.ID != "whole-1b" || c.Name != "The Whole One" || c.Here != "" || c.Bytes != whole.Size+500 {
		t.Errorf("the list's own: %+v", c)
	}
	if c := card("Q4_K_M"); c.ID != "whole" || c.Name != "Whole" || c.Bytes != bigger.Size {
		t.Errorf("another build of it: %+v", c)
	}
	if err := a.bigs.Download("whole-1b", ""); err != nil {
		t.Fatal(err)
	}
	if r := bigUntil(t, a, "whole-1b", "ready", isState("ready")); r.Offer != "whole-1b" || r.Bytes != whole.Size+500 {
		t.Errorf("what came: %+v", r)
	}
	if c := card("IQ3_S"); c != a.bigs.View().Cards[1] || c.ID != "whole-1b" {
		t.Errorf("once it's here: %+v", c)
	}
	if err := a.bigs.Download("whole", ""); err != nil { // and one that came from its page before it was in the list stays that one
		t.Fatal(err)
	}
	bigUntil(t, a, "whole", "ready", isState("ready"))
	theseOffers(t, listed("whole-1b", "The Whole One", whole), listed("later-1b", "Later", bigger))
	if c := card("Q4_K_M"); c.ID != "whole" || c.Name != "Whole" {
		t.Errorf("one that's in the list by now: %+v", c)
	}
	if err := os.WriteFile(filepath.Join(dir, "engines.json"), []byte(`[{"id":"mine","name":"Mine","command":["/nowhere/run"],"port":8080,"model_paths":["/nowhere/The-Whole-One/x.gguf"]}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.bigs.Remove("whole-1b"); err != nil {
		t.Fatal(err)
	}
	if c := card("IQ3_S"); c.ID != "whole-1b" || c.Here != "engines.json" || c.HereAs != "Mine" {
		t.Errorf("once it's in their engines.json: %+v", c)
	}
}

// The card's Download gets what's on it, and that's an engine like the others: with its eyes, its thinking, its size.
func TestAModelComesFromAPageOnHuggingFace(t *testing.T) {
	quickLooks(t)
	h, dir, ssd := newBigHub(t), t.TempDir(), newFakeSSD(t, t.TempDir())
	theseOffers(t, h.offerOf("first-1b", "First 1B", 1, 1000, 1000))
	var files []bigFileSpec
	for i := range 2 {
		files = append(files, h.put(kolibriPage, fmt.Sprintf("Q4_0/Kolibri-90B-Q4_0-%05d-of-00002.gguf", i+1), ggufBytes(t, "qwen4exp", i, 2, nil, testTensor{"blk.0.ffn_up_exps.weight", 300_000}), 0))
	}
	eyes := h.put(kolibriPage, "mmproj-Kolibri-90B-F16.gguf", ggufBytes(t, "clip", 0, 0, map[string]any{"clip.projector_type": "qwen3vl_merger"}, testTensor{"v.weight", 9000}), 0)
	ahead := h.put(kolibriPage, "mtp-Kolibri-90B-Q4_0.gguf", ggufBytes(t, "qwen4exp", 0, 0, nil, testTensor{"mtp.weight", 9000}), 0)
	h.lists(map[string]hfPage{kolibriPage: {map[string]any{"cardData": map[string]any{"license": "mit"}}, append(slices.Clone(files), eyes, ahead)}})
	ssd.facts[files[0].SaveAs] = ssdFacts{Kind: "qwen4exp", Name: "Kolibri 90B", Context: 131072, Always: 3e9, Experts: 36e9, PerToken: 75e7, ChatToken: 31000, Thinking: []string{"off", "low", "high"}, DefaultLevel: "low"}
	a := bigApp(t, dir, ssd)
	got, err := a.bigs.Add(context.Background(), "hf.co/"+kolibriPage, "", false)
	if err != nil {
		t.Fatal(err)
	}
	id, want := got.Look.Card.ID, files[0].Size+files[1].Size+eyes.Size+ahead.Size
	if need, places, err := a.bigs.places(context.Background(), id); err != nil || need != want || len(places) != 1 || places[0].Why != "" {
		t.Errorf("where it could go: %d, %+v, %v", need, places, err)
	}
	if err := a.bigs.Download(id, ""); err != nil {
		t.Fatal(err)
	}
	r := bigUntil(t, a, id, "ready", isState("ready"))
	if r.Page != kolibriPage || r.Offer != "" || r.Own || !r.Engine || r.Name != "Kolibri 90B" || r.Bytes != want {
		t.Errorf("its row: %+v", r)
	}
	o := bigOffer{Builds: []bigBuild{{Files: append(slices.Clone(files), eyes, ahead)}}}
	folder := filepath.Join(dir, "models", "Kolibri 90B")
	hasAll(t, h, o, folder)
	if s, _ := a.engines.Spec(id); s.Vision != filepath.Join(folder, eyes.SaveAs) || !slices.Equal(s.Thinking, []string{"off", "low", "high"}) || s.DefaultThinking != "low" || s.ParamsB != 90 || s.Context != 32768 || s.MaxContext != 65536 {
		t.Errorf("its engine: %+v", s)
	}
	if f := a.engines.Run(context.Background(), id, []ChatMessage{{Role: "user", Content: "hi"}}, "high", func(genEvent) {}); f.Type != "done" {
		t.Errorf("its answer: %+v", f)
	}
	// Its page again: the card is that of the one that's here, and Download on it does nothing more.
	again, err := a.bigs.Add(context.Background(), kolibriPage, "", false)
	if err != nil || again.Look.Card.ID != id || again.Look.Card.Name != "Kolibri 90B" || a.bigs.Download(id, "") != nil || len(a.bigs.Rows()) != 1 {
		t.Errorf("once more: %+v, %v", again.Look, err)
	}
	if gone, err := a.bigs.Remove(id); err != nil || gone.Freed < want || len(a.bigs.Rows()) != 0 {
		t.Errorf("%+v, %v", gone, err)
	}
	// Removed, it's looked at once more before it can come again; a card from long ago says so.
	a.bigs.mu.Lock()
	clear(a.bigs.looks)
	a.bigs.mu.Unlock()
	if err := a.bigs.Download(id, ""); err == nil || err.Error() != "Chimera has forgotten that one. Press Add to look at its page again." {
		t.Errorf("a card from long ago: %v", err)
	}
}

// Real pages, looked at as a person would have it done: their lists, and the beginnings of a few files (some megabytes).
// What InferSSD would say of them is made up.
func TestRealPagesOnHuggingFace(t *testing.T) {
	if os.Getenv("CHIMERA_TEST_NET") != "1" {
		t.Skip("looks at pages on Hugging Face; CHIMERA_TEST_NET=1 runs it")
	}
	quickLooks(t)
	bigLookWait, dlStall = time.Second, time.Minute
	ssd := newFakeSSD(t, t.TempDir())
	ssd.every = func(l ggufLayout) ssdFacts {
		t.Logf("%s (%s): %.1f GB in %d parts, %d tensors, made for %d tokens", l.Name, l.Arch, float64(l.Bytes)/1e9, l.Parts, l.Tensors, l.Context)
		return ssdFacts{Kind: l.Arch, Name: l.Name, Context: l.Context, Always: 3e9, Experts: l.Bytes - l.InputBytes - 3e9, Tables: l.InputBytes, PerToken: (l.Bytes - l.InputBytes - 3e9) / 32}
	}
	a := bigApp(t, t.TempDir(), ssd)
	look := func(page string) (*bigLooked, error) {
		began := time.Now()
		got, err := a.bigs.Add(context.Background(), page, "", false)
		t.Logf("%s after %.1f s: %+v, %v", page, time.Since(began).Seconds(), got.Look, err)
		return got.Look, err
	}
	l, err := look("https://huggingface.co/unsloth/Qwen4-35B-A3B-GGUF")
	if err != nil {
		t.Fatal(err)
	}
	m, err := a.bigs.planned(l.Card.ID)
	if err != nil || len(l.Builds) < 5 || !strings.Contains(l.Card.Name, "35B") || l.Card.Bytes < 20e9 || m.role("projector") == "" || !commitRe.MatchString(m.Files[0].Rev) {
		t.Errorf("%+v, %v", m, err)
	}
	if l, err := look("ISTA-DASLab/Qwen3.8-Flash-Next-GSQ-RCO-GGUF:IQ3_XXS"); err != nil || l.Card.ID != "qwen3.8-flash-next" || l.Card.Fit != "comfortable" { // the list's own
		t.Errorf("one of the list: %+v, %v", l, err)
	}
	for page, want := range map[string]string{"ISTA-DASLab/Qwen4-35B-A3B-GSQ-RCO-GGUF": "That page's model is Qwen 4 35B, which is in the list above.",
		"acme/there-is-no-such-page-GGUF": errBigNoPage.Error(), "meta-llama/Llama-3.1-8B-Instruct": errBigGated.Error()} {
		if _, err := look(page); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %s", page, err, want)
		}
	}
	if left := inFolder(t, os.TempDir()); len(left) != 0 {
		t.Errorf("left behind: %q", left)
	}
}
