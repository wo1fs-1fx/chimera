package main

// ollama_store.go: what Chimera sees to in Ollama's folder of models, for the Ollamas that share it. Ollama tidies that
// folder as it starts: it deletes every file in it that no model it knows of uses.
//
//   - Since 0.40.0 Ollama writes down what's in a model in manifests-v2. One from before reads manifests alone, and
//     would delete the files of all models that aren't in there. So for a model it downloads Ollama leaves a copy for
//     older ones; for one that's made on the computer (Hydra 1.0, ollama create) it doesn't, and Chimera does.
//   - A model that a newer Ollama wrote down in a way Chimera's own can't read would go the same way, and so would what
//     there is of a download that was broken off. Chimera's own is started without the tidying then.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// partKept is how long a download that was broken off is kept for going on with.
const partKept = 7 * 24 * time.Hour

var blobNameRe = regexp.MustCompile(`sha256[:-]([0-9a-f]{64})`)

// ollamaManifest is what Ollama 0.40.21 reads of a manifest.
type ollamaManifest struct {
	MediaType string `json:"mediaType"`
	Config    struct {
		Digest string `json:"digest"`
	} `json:"config"`
	Layers []struct {
		Digest string `json:"digest"`
	} `json:"layers"`
	Digest    string           `json:"digest"`
	Manifests []ollamaManifest `json:"manifests"`
}

// names are the files of the store it uses, as Ollama 0.40.21 sees it.
func (m ollamaManifest) names() map[string]bool {
	out := map[string]bool{m.Config.Digest: true, m.Digest: true}
	for _, l := range m.Layers {
		out[l.Digest] = true
	}
	for _, c := range m.Manifests {
		for d := range c.names() {
			out[d] = true
		}
	}
	return out
}

// lookAtStore is whyNotTidy; a test stands in a drive that doesn't answer.
var lookAtStore = whyNotTidy

// whyNotTidy is why Chimera's own Ollama mustn't tidy a folder of models as it starts ("": it may).
func whyNotTidy(store string, now time.Time) string {
	entries, _ := os.ReadDir(store)
	for _, e := range entries {
		if n := e.Name(); strings.HasPrefix(n, "manifests") && n != "manifests" && n != "manifests-v2" && e.IsDir() {
			return "a newer Ollama has written down models in " + n
		}
	}
	blobs, _ := os.ReadDir(filepath.Join(store, "blobs"))
	for _, e := range blobs {
		if strings.Contains(e.Name(), "-partial") {
			if st, err := e.Info(); err == nil && now.Sub(st.ModTime()) < partKept {
				return "a download that was broken off can still go on"
			}
		}
	}
	for _, data := range manifestsIn(store) {
		var m ollamaManifest
		if json.Unmarshal(data, &m) != nil {
			continue // Ollama tidies nothing by itself while there's one it can't read
		}
		known := m.names()
		for _, g := range blobNameRe.FindAllSubmatch(data, -1) {
			if !known["sha256:"+string(g[1])] {
				return "a newer Ollama has written down a model in another way"
			}
		}
	}
	return ""
}

// manifestsIn are what a store's models are written down in, by their paths.
func manifestsIn(store string) map[string][]byte {
	out := map[string][]byte{}
	defer func() { // a list of manifests names each as a file of the store
		for _, data := range slices.Collect(maps.Values(out)) {
			var m ollamaManifest
			if json.Unmarshal(data, &m) != nil {
				continue
			}
			for _, c := range m.Manifests {
				f := filepath.Join(store, "blobs", strings.Replace(c.Digest, ":", "-", 1))
				if st, err := os.Stat(f); err == nil && c.Digest != "" && st.Mode().IsRegular() && st.Size() < 4<<20 {
					if data, err := os.ReadFile(f); err == nil {
						out[f] = data
					}
				}
			}
		}
	}()
	for _, layout := range []string{"manifests", "manifests-v2"} {
		files, _ := filepath.Glob(filepath.Join(store, layout, "*", "*", "*", "*"))
		for _, f := range files {
			if st, err := os.Stat(f); err == nil && st.Mode().IsRegular() && st.Size() < 4<<20 {
				if data, err := os.ReadFile(f); err == nil {
					out[f] = data
				}
			}
		}
	}
	return out
}

// keepForOlder writes down the models that were made here in the old place too, as Ollama does for those it downloads:
// with the manifest itself among the files the model uses. how many it wrote.
func keepForOlder(store string) (n int) {
	newer := filepath.Join(store, "manifests-v2")
	files, _ := filepath.Glob(filepath.Join(newer, "*", "*", "*", "*"))
	for _, f := range files {
		rel, _ := filepath.Rel(newer, f)
		parts := strings.Split(rel, string(filepath.Separator))
		host := strings.NewReplacer("%3A", ":", "%3a", ":").Replace(parts[0])
		if strings.EqualFold(host, "ollama.com") {
			host = "registry.ollama.ai"
		}
		if strings.Contains(host, ":") && runtime.GOOS == "windows" { // it can't be a folder there
			continue
		}
		older := filepath.Join(store, "manifests", host, parts[1], parts[2], parts[3])
		if _, err := os.Lstat(older); err == nil {
			continue
		}
		at, err := filepath.EvalSymlinks(f) // a link to the manifest, kept as a file of the store
		if err != nil {
			continue
		}
		data, err := os.ReadFile(at)
		if err != nil || len(data) > 4<<20 {
			continue
		}
		copied, ok := olderManifest(store, data)
		if !ok {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(older), 0o755); err == nil {
			err = writeSaved(older, copied, 0o644)
		}
		if err != nil {
			log.Printf("ollama: %s couldn't be written down for older versions: %v", strings.Join(parts[1:], "/"), err)
			return n
		}
		n++
	}
	return n
}

const (
	manifestType     = "application/vnd.docker.distribution.manifest.v2+json"
	manifestListType = "application/vnd.ollama.manifest.list.v2+json" // one model for several programs
)

// olderManifest is a manifest as an older Ollama reads it, which keeps the manifest's own file as well. A list of them,
// which Ollama writes down in both places itself but for one that was copied (ollama cp), goes as the first of its
// models that's here, with the files of the others among those it keeps.
func olderManifest(store string, data []byte) ([]byte, bool) {
	kept := func(data []byte) map[string]any {
		return map[string]any{"mediaType": manifestType, "digest": "sha256:" + sumOf(data), "size": len(data)}
	}
	m, layers := manifestLayers(data)
	also := []any{kept(data)}
	switch t, _ := m["mediaType"].(string); t {
	case "", manifestType:
	case manifestListType:
		list, _ := m["manifests"].([]any)
		m = nil
		for _, c := range list {
			c, _ := c.(map[string]any)
			digest, _ := c["digest"].(string)
			if !blobNameRe.MatchString(digest) {
				continue
			}
			child, _ := os.ReadFile(filepath.Join(store, "blobs", strings.Replace(digest, ":", "-", 1)))
			cm, files := manifestLayers(child)
			if len(files) == 0 {
				continue // it wasn't downloaded
			}
			also = append(also, kept(child))
			if m == nil {
				m, layers = cm, files
				continue
			}
			for _, f := range append(slices.Clone(files), cm["config"]) {
				if f, ok := f.(map[string]any); ok {
					f["mediaType"] = manifestType // nothing an older one would load
					also = append(also, f)
				}
			}
		}
	default:
		return nil, false
	}
	if len(layers) == 0 {
		return nil, false
	}
	m["layers"] = append(slices.Clone(layers), also...)
	out, err := json.Marshal(m)
	return out, err == nil
}

// manifestLayers reads a manifest and the files it lists, their sizes as they are.
func manifestLayers(data []byte) (m map[string]any, layers []any) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if dec.Decode(&m) != nil {
		return nil, nil
	}
	layers, _ = m["layers"].([]any)
	return m, layers
}

// inTime runs f for at most d. ok is false when it took longer: it goes on by itself then, and nobody waits for it.
func inTime[T any](d time.Duration, f func() T) (v T, ok bool) {
	got := make(chan T, 1)
	go func() { got <- f() }()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case v = <-got:
		return v, true
	case <-t.C:
		return v, false
	}
}

// pullUnderWay says whether a model is being downloaded into the store just now.
func pullUnderWay(store string, now time.Time) bool {
	blobs, _ := os.ReadDir(filepath.Join(store, "blobs"))
	for _, e := range blobs {
		if strings.Contains(e.Name(), "-partial") {
			if st, err := e.Info(); err == nil && now.Sub(st.ModTime()) < time.Minute {
				return true
			}
		}
	}
	return false
}

// portClients is how many connections to a server on this computer come from other programs than this one: an
// "ollama run" in a terminal, an editor, another computer. Tests stand in their own number.
var portClients = func(port string, server int) int {
	var all, own map[string]bool // where each comes from, seen from the server, and from this program
	switch runtime.GOOS {
	case "darwin": // of these two programs alone: a look at all of them takes long
		out := runOut(3*time.Second, "/usr/sbin/lsof", "-nP", "-a", "-p", fmt.Sprintf("%d,%d", server, os.Getpid()), "-iTCP", "-sTCP:ESTABLISHED", "-Fpn")
		all, own = lsofPairs(out, port, server)
	case "linux":
		all, own = procPairs(port)
	case "windows":
		all, own = netstatPairs(runOut(5*time.Second, windowsTool("netstat"), "-ano", "-p", "TCP"), port, server, os.Getpid())
	}
	n := 0
	for from := range all {
		if !own[from] {
			n++
		}
	}
	return n
}

// lsofPairs reads lsof's list of connections: a line p with the program's number, then one n for each of its
// connections, as "127.0.0.1:11434->127.0.0.1:52144".
func lsofPairs(out, port string, server int) (all, own map[string]bool) {
	all, own = map[string]bool{}, map[string]bool{}
	theirs := false
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "p"):
			theirs = l[1:] == strconv.Itoa(server)
		case strings.HasPrefix(l, "n"):
			from, to, _ := strings.Cut(l[1:], "->")
			if theirs && strings.HasSuffix(from, ":"+port) {
				all[to] = true
			} else if !theirs && strings.HasSuffix(to, ":"+port) {
				own[from] = true
			}
		}
	}
	return all, own
}

// netstatPairs reads the list of Windows' netstat: TCP, its own end, the other end, the state (in the system's
// language) and the program's number.
func netstatPairs(out, port string, server, self int) (all, own map[string]bool) {
	all, own = map[string]bool{}, map[string]bool{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) != 5 || f[0] != "TCP" || strings.HasSuffix(f[2], ":0") {
			continue
		}
		if f[4] == strconv.Itoa(server) && strings.HasSuffix(f[1], ":"+port) {
			all[f[2]] = true
		} else if f[4] == strconv.Itoa(self) && strings.HasSuffix(f[2], ":"+port) {
			own[f[1]] = true
		}
	}
	return all, own
}

// procPairs reads Linux's own lists.
func procPairs(port string) (all, own map[string]bool) {
	mine := map[string]bool{}
	fds, _ := os.ReadDir("/proc/self/fd")
	for _, fd := range fds {
		if to, err := os.Readlink("/proc/self/fd/" + fd.Name()); err == nil && strings.HasPrefix(to, "socket:[") {
			mine[strings.TrimSuffix(strings.TrimPrefix(to, "socket:["), "]")] = true
		}
	}
	four, _ := os.ReadFile("/proc/net/tcp")
	six, _ := os.ReadFile("/proc/net/tcp6")
	return procNetPairs(string(four)+"\n"+string(six), port, mine)
}

// procNetPairs reads such a list: its own end and the other as hexadecimal numbers, the state (01: established) and,
// tenth, the number of the socket, of which mine are this program's.
func procNetPairs(list, port string, mine map[string]bool) (all, own map[string]bool) {
	all, own = map[string]bool{}, map[string]bool{}
	n, _ := strconv.Atoi(port)
	end := fmt.Sprintf(":%04X", n)
	for _, l := range strings.Split(list, "\n") {
		f := strings.Fields(l)
		if len(f) < 10 || f[3] != "01" {
			continue
		}
		if strings.HasSuffix(f[1], end) {
			all[f[2]] = true
		} else if strings.HasSuffix(f[2], end) && mine[f[9]] {
			own[f[1]] = true
		}
	}
	return all, own
}
