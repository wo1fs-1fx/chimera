package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func randomID(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// randInt returns a random int in [0, n). Used for jitter.
func randInt(n int) int {
	if n <= 0 {
		return 0
	}
	b := make([]byte, 2)
	_, _ = rand.Read(b)
	return (int(b[0])<<8 | int(b[1])) % n
}

const inviteAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

func randomInvite() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	var sb strings.Builder
	for i, v := range b {
		if i == 4 {
			sb.WriteByte('-')
		}
		sb.WriteByte(inviteAlphabet[int(v)%len(inviteAlphabet)])
	}
	return sb.String()
}

func normalizeInvite(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func ownerKey(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func sameOwner(a, b string) bool { return ownerKey(a) != "" && ownerKey(a) == ownerKey(b) }

// normModel makes "qwen3" and "qwen3:latest" compare equal.
func normModel(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s != "" && !strings.Contains(s, ":") {
		s += ":latest"
	}
	return s
}

// parseParamsB turns Ollama's parameter_size ("8.0B", "567.8M") into billions.
func parseParamsB(s string) float64 {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		return 0
	}
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "B"):
		s = strings.TrimSuffix(s, "B")
	case strings.HasSuffix(s, "M"):
		s = strings.TrimSuffix(s, "M")
		mult = 0.001
	case strings.HasSuffix(s, "K"):
		s = strings.TrimSuffix(s, "K")
		mult = 0.000001
	case strings.HasSuffix(s, "T"):
		s = strings.TrimSuffix(s, "T")
		mult = 1000
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	return v * mult
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any, limit int64) error {
	body := io.LimitReader(r.Body, limit)
	dec := json.NewDecoder(body)
	if err := dec.Decode(v); err != nil && err != io.EOF {
		return err
	}
	return nil
}

// readKept reads one of Chimera's own lists into v. Of one that's there but can't be read, say cut short as the computer
// went down, a copy is kept beside it as <name>.unreadable: the next save writes over the list.
func readKept(path string, v any) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if err := json.Unmarshal(b, v); err != nil {
		if was, e := os.ReadFile(path + ".unreadable"); e == nil && bytes.Equal(was, b) {
			return // kept already: some lists are read again and again
		}
		log.Printf("%s can't be read, so a copy is kept as %s.unreadable: %v", path, filepath.Base(path), err)
		_ = os.WriteFile(path+".unreadable", b, 0o600)
	}
}

// writeFileAtomic writes a file whole: beside its place first, then into it in one step. The one beside it is always a
// new file, never one that's there: in a chat's folder that could be a link a command left, to be written through.
func writeFileAtomic(path string, data []byte) error {
	return writeFileFirst(path, data, vmcSyncSoon)
}

// writeFileFirst hands the words to the drive before they get the file's name. When the power goes or the system
// crashes, that name may be on the drive before the words are, and a chat was then an empty file.
func writeFileFirst(path string, data []byte, toDrive func(*os.File) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if st, err := os.Lstat(tmp); err == nil && !st.IsDir() {
		_ = os.Remove(tmp)
	}
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		_ = toDrive(f)
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = renameOver(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// holdsOpen says that a file somebody has open can't be moved or replaced, as on Windows. (Tests say so elsewhere.)
var holdsOpen = runtime.GOOS == "windows"

// renameOver gives a file its name, where another may be. On Windows a virus scanner, a backup or a search index may have
// one of the two open for a moment: then it's tried again for about a second.
func renameOver(from, to string) error {
	err := rename(from, to)
	for wait := 10 * time.Millisecond; err != nil && holdsOpen && wait < time.Second; wait *= 2 {
		time.Sleep(wait)
		err = rename(from, to)
	}
	return err
}

// fileURL is a file or a folder as an address: file:///Users/alex/go, and file:///C:/Users/alex/go for Windows' C:\….
// (In file://C:/… the C: is a computer's name.)
func fileURL(p string) string {
	if p = filepath.ToSlash(p); !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// filePath is the path in a file's address (file:///Users/alex/a%20b.pdf, file:///C:/Users/alex/a.pdf); ok is false for
// anything else, which comes back as it is.
func filePath(addr string) (p string, ok bool) {
	if len(addr) < 7 || !strings.EqualFold(addr[:7], "file://") {
		return addr, false
	}
	p = percentByte.ReplaceAllStringFunc(addr[7:], func(x string) string { b, _ := hex.DecodeString(x[1:]); return string(b) })
	p = strings.TrimPrefix(p, "localhost")
	if len(p) > 2 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return p, true
}

var percentByte = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// friendlyNetErr turns low-level network errors into something readable.
func friendlyNetErr(err error, what string) string {
	if err == nil {
		return ""
	}
	var ae *apiError
	if errors.As(err, &ae) {
		return ae.Msg
	}
	var ne net.Error
	if errors.Is(err, syscall.ECONNREFUSED) || strings.Contains(err.Error(), "connection refused") {
		return "Nothing is answering at " + what + ". Check the address and that the host has Chimera open with hosting on."
	}
	if errors.As(err, &ne) && ne.Timeout() {
		return "Timed out reaching " + what + ". Are you on the same network (or Tailscale) as the host?"
	}
	if strings.Contains(err.Error(), "no such host") {
		return "Couldn't find " + what + ". Check the address."
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) {
		return "The connection to " + what + " broke off."
	}
	if strings.Contains(err.Error(), "no route to host") || strings.Contains(err.Error(), "network is unreachable") {
		return "No route to " + what + ". On a Mac, allow Chimera under System Settings → Privacy & Security → Local Network."
	}
	return err.Error()
}
