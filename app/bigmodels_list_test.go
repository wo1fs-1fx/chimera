package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Every line of the list is what the download, the store and InferSSD need of it: an address that can't change,
// a size, a SHA-256, and names that lie side by side in one folder.
func TestTheListOfBigModelsIsRight(t *testing.T) {
	offers := bigOffers()
	ids := []string{}
	for _, o := range offers {
		ids = append(ids, o.ID)
	}
	if want := []string{"qwen3.8-flash-next", "qwen4-35b", "deepseek-v4.1-flash", "mistral-5-nano"}; !slices.Equal(ids, want) {
		t.Fatalf("%v, want %v", ids, want)
	}
	repo, rev, sum := regexp.MustCompile(`^[A-Za-z0-9][\w.-]*/[A-Za-z0-9][\w.-]*$`), regexp.MustCompile(`^[0-9a-f]{40}$`), regexp.MustCompile(`^[0-9a-f]{64}$`)
	name := regexp.MustCompile(`^[A-Za-z0-9][\w.-]*\.gguf$`)
	for _, o := range offers {
		if _, err := time.Parse("2006-01-02", o.Released); err != nil {
			t.Errorf("%s: released %q", o.ID, o.Released)
		}
		if o.Name == "" || o.Licence == "" || len(o.Same) == 0 || !strings.HasSuffix(o.About, ".") || o.LicenceNote != "" && !strings.HasSuffix(o.LicenceNote, ".") ||
			strings.ContainsAny(o.Name+o.About+o.LicenceNote, "—–<>") {
			t.Errorf("%s's words: %+v", o.ID, o)
		}
		if !slices.ContainsFunc(o.Same, func(s string) bool { return strings.Contains(lettersOf(o.Name), s) }) {
			t.Errorf("%s isn't known by its own name: %v", o.ID, o.Same)
		}
		for _, ram := range []float64{4, 8, 16, 24, 32, 36, 48, 64, 95.9, 96, 128, 512} {
			n := 0
			for _, b := range o.Builds {
				if (b.UnderGB == 0 || ram < b.UnderGB) && ram >= b.FromGB {
					n++
				}
			}
			if n != 1 {
				t.Errorf("%s has %d builds for a computer with %v GB", o.ID, n, ram)
			}
		}
		for _, b := range o.Builds {
			at := o.ID + " " + b.Build
			if b.Context < 32768 || b.KVKB <= 0 || b.Experts <= 0 || b.Uses <= 0 || b.Uses >= b.Experts || !slices.Contains(b.Thinking, b.Start) {
				t.Errorf("%s: %+v", at, b)
			}
			weighs, model, roles, names := b.AlwaysGB+b.ExpertsGB+b.TablesGB, int64(0), map[string]int{}, map[string]bool{}
			for i, f := range b.Files {
				if !repo.MatchString(f.Repo) || !rev.MatchString(f.Rev) || !sum.MatchString(f.SHA256) || f.Size < 1<<20 || !name.MatchString(f.SaveAs) ||
					!strings.HasSuffix(f.Path, ".gguf") || strings.Contains(f.Path, "..") || strings.HasPrefix(f.Path, "/") {
					t.Errorf("%s, file %d: %+v", at, i+1, f)
				}
				if low := strings.ToLower(f.SaveAs); names[low] {
					t.Errorf("%s: two files of the name %s", at, f.SaveAs)
				} else {
					names[low] = true
				}
				roles[f.Role]++
				switch f.Role {
				case "model", "table":
					model += f.Size
				case "projector":
					if !strings.HasPrefix(f.SaveAs, "mmproj") {
						t.Errorf("%s: a projector called %s", at, f.SaveAs)
					}
				case "draft":
					if !strings.HasPrefix(f.SaveAs, "mtp-") { // InferSSD finds it by that
						t.Errorf("%s: a draft head called %s", at, f.SaveAs)
					}
				default:
					t.Errorf("%s: a file for %q", at, f.Role)
				}
			}
			if b.Files[0].Role != "model" || roles["projector"] > 1 || roles["draft"] > 1 || roles["table"] > 1 {
				t.Errorf("%s: its files are %v", at, roles)
			}
			if ratio := float64(model) / 1e9 / weighs; ratio < 0.97 || ratio > 1.03 {
				t.Errorf("%s weighs %.1f GB, its files %.1f", at, weighs, float64(model)/1e9)
			}
			// All its parts are there under the names that belong together, the first one first.
			if m := ggufSplitRe.FindStringSubmatch(b.Files[0].SaveAs); m != nil {
				n, _ := strconv.Atoi(m[3])
				for i := 1; i <= n; i++ {
					if want := fmt.Sprintf("%s-%05d-of-%s.gguf", m[1], i, m[3]); !names[strings.ToLower(want)] || i == 1 && want != b.Files[0].SaveAs {
						t.Errorf("%s: no %s", at, want)
					}
				}
				if roles["model"]+roles["table"] != n {
					t.Errorf("%s has %v files for %d parts", at, roles, n)
				}
			} else if roles["model"] != 1 || roles["table"] != 0 {
				t.Errorf("%s: its files are %v and its name says one", at, roles)
			}
		}
	}
}

// Hugging Face has each file at its address, with the size and the SHA-256 of the list. A few hundred bytes of each
// are fetched, none whole.
func TestHuggingFaceHasTheBigModels(t *testing.T) {
	if os.Getenv("CHIMERA_TEST_NET") != "1" {
		t.Skip("asks Hugging Face about each file; CHIMERA_TEST_NET=1 runs it")
	}
	pages := map[string]map[string]bigFileSpec{}
	page := func(f bigFileSpec) map[string]bigFileSpec {
		key := f.Repo + "@" + f.Rev
		if p, ok := pages[key]; ok {
			return p
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "GET", hfBase+"/api/models/"+f.Repo+"/tree/"+f.Rev+"?recursive=1", nil)
		res, err := bigClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var list []struct {
			Path string `json:"path"`
			Size int64  `json:"size"`
			LFS  struct {
				OID string `json:"oid"`
			} `json:"lfs"`
		}
		if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
			t.Fatalf("%s: %s, %v", key, res.Status, err)
		}
		p := map[string]bigFileSpec{}
		for _, e := range list {
			p[e.Path] = bigFileSpec{Size: e.Size, SHA256: e.LFS.OID}
		}
		pages[key] = p
		return p
	}
	seen := map[string]bool{}
	for _, o := range bigOffers() {
		for _, b := range o.Builds {
			for _, f := range b.Files {
				if seen[f.url()] {
					continue
				}
				seen[f.url()] = true
				if has := page(f)[f.Path]; has.Size != f.Size || has.SHA256 != f.SHA256 {
					t.Errorf("%s: the page has %d bytes with %s, the list %d with %s", f.Path, has.Size, has.SHA256, f.Size, f.SHA256)
				}
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				s := span{0, 512}
				res, err := bigAsk(ctx, f.url(), s, false)
				if err == nil {
					err = bigAnswerOK(res, f.url(), s, false, f.Size)
					head := make([]byte, 4)
					if _, rerr := res.Body.Read(head); err == nil && (rerr != nil || string(head) != "GGUF") {
						err = fmt.Errorf("it begins with %q (%v)", head, rerr)
					}
					res.Body.Close()
				}
				cancel()
				if err != nil {
					t.Errorf("%s: %v", f.url(), err)
				}
			}
		}
	}
	t.Logf("%d files asked for", len(seen))
}
