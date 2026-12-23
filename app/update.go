package main

// Updates for Chimera itself. An update is a manifest (which Chimera it is, when it was made, and
// every file of it by its SHA-256, for each system it was built for), the manifest's signature, made
// with a key that only the person who builds Chimera has (update_keys.go), and the files. It's put
// on one computer (update_store.go), which offers it to the others in its network (update_hub.go);
// each of them fetches the files, checks them, waits until nothing on it would be cut off
// (update_run.go) and puts the new build in its own place, going back to the one before if the new
// one doesn't come up (update_swap.go).
//
// Nothing here trusts what comes over the network, or out of a folder: a manifest counts only with a
// signature by a key this build accepts, for a build made after this one, and a file only when its
// bytes are the ones the manifest names.

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	updateFormat = 1
	// What's signed is this and then the manifest's bytes as they are, so the key's signature on
	// anything else never counts as an update.
	updateSigned = "chimera-update-v1\n"

	updateManifestMax = 1 << 20
	updateFilesMax    = 20000
	updateFileMax     = 2 << 30
	updateBytesMax    = 4 << 30 // of one system's files
)

type updateManifest struct {
	Format    int                       `json:"format"`
	App       string                    `json:"app"`
	Version   string                    `json:"version"`
	Built     string                    `json:"built"` // its build stamp (build_stamp.go)
	Platforms map[string]updatePlatform `json:"platforms"`
}

// updatePlatform is one system's Chimera, named as Go does: darwin/arm64, windows/amd64, linux/amd64.
// A Mac's is everything in Chimera.app; elsewhere Chimera is one program.
type updatePlatform struct {
	Program string       `json:"program"` // the file that is Chimera's program
	Bytes   int64        `json:"bytes"`
	Files   []updateFile `json:"files"`
}

type updateFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256,omitempty"`
	Size   int64  `json:"size,omitempty"`
	Run    bool   `json:"run,omitempty"`  // a program, so it may be started
	Link   string `json:"link,omitempty"` // a link to another file here, rather than a file
}

var (
	updateSumRe      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	updateVersionRe  = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,4}){1,3}$`)
	updatePlatformRe = regexp.MustCompile(`^[a-z0-9]{1,20}/[a-z0-9]{1,20}$`)
)

// updateHere is the system this build runs on, as a manifest names it. (Tests stand in others.)
var updateHere = runtime.GOOS + "/" + runtime.GOARCH

// errUnsigned is an update with no signature this build takes.
var errUnsigned = errors.New("it isn't signed with a key this Chimera takes updates from")

// openManifest reads a manifest whose signature is by one of keys, and says which. The signature is
// looked at first: nothing is made of the bytes of a manifest without one.
func openManifest(raw, sig []byte, keys []ed25519.PublicKey) (updateManifest, string, error) {
	var m updateManifest
	if len(raw) > updateManifestMax {
		return m, "", errors.New("its list of files is too long")
	}
	by := ""
	signed := append([]byte(updateSigned), raw...)
	for _, k := range keys {
		if len(sig) == ed25519.SignatureSize && ed25519.Verify(k, signed, sig) {
			by = updateKeyID(k)
			break
		}
	}
	if by == "" {
		return m, "", errUnsigned
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, "", errors.New("its list of files can't be read")
	}
	if err := m.check(); err != nil {
		return m, "", err
	}
	return m, by, nil
}

// builtTime is when the build was made. (check has made sure it says.)
func (m updateManifest) builtTime() time.Time { return stampTime(m.Built) }

// stampTime reads a build stamp: the zero time when it isn't one.
func stampTime(stamp string) time.Time {
	t, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return time.Time{}
	}
	return t
}

// updateName is the folder an update made at a time is kept in.
func updateName(built string) string { return stampTime(built).UTC().Format("20060102T150405Z") }

func (m updateManifest) name() string { return "Chimera " + m.Version }

// check looks over a signed manifest. The signature says who made it, not that nothing went wrong
// while it was made, and what follows from it is that files are written and started.
func (m updateManifest) check() error {
	switch {
	case m.Format > updateFormat:
		return errors.New("it's made for a later Chimera than this one can take")
	case m.Format != updateFormat || m.App != "chimera":
		return errors.New("it isn't an update for Chimera")
	case !updateVersionRe.MatchString(m.Version):
		return errors.New("it doesn't say which version it is")
	}
	t := stampTime(m.Built)
	if t.IsZero() || t.UTC().Format(time.RFC3339) != m.Built || t.Year() < 2020 {
		return errors.New("it doesn't say when it was built")
	}
	if len(m.Platforms) == 0 || len(m.Platforms) > 16 {
		return errors.New("it holds no Chimera")
	}
	files := 0
	for name, p := range m.Platforms {
		if !updatePlatformRe.MatchString(name) {
			return fmt.Errorf("it names a system that isn't one: %.40q", name)
		}
		if files += len(p.Files); files > updateFilesMax {
			return errors.New("it holds too many files")
		}
		if err := p.check(strings.HasPrefix(name, "darwin/")); err != nil {
			return fmt.Errorf("its files for %s aren't right: %w", name, err)
		}
	}
	return nil
}

func (p updatePlatform) check(mac bool) error {
	if len(p.Files) == 0 {
		return errors.New("there are none")
	}
	seen := map[string]bool{} // every path, in lower case: some disks don't tell them apart
	above := map[string]bool{}
	var total int64
	program := false
	for _, f := range p.Files {
		if !safeUpdatePath(f.Path) {
			return fmt.Errorf("%.80q isn't a name a file here can have", f.Path)
		}
		low := strings.ToLower(f.Path)
		if seen[low] {
			return fmt.Errorf("%.80q is there twice", f.Path)
		}
		seen[low] = true
		for d := path.Dir(low); d != "."; d = path.Dir(d) {
			above[d] = true
		}
		if f.Link != "" {
			if f.SHA256 != "" || f.Size != 0 || !mac || !insideLink(f.Path, f.Link) {
				return fmt.Errorf("%.80q is a link that leads out of it", f.Path)
			}
			continue
		}
		if !updateSumRe.MatchString(f.SHA256) || f.Size < 0 || f.Size > updateFileMax {
			return fmt.Errorf("%.80q has no size or sum", f.Path)
		}
		if total += f.Size; total > updateBytesMax {
			return errors.New("they're too big")
		}
		if f.Path == p.Program && f.Run {
			program = true
		}
	}
	for d := range above {
		if seen[d] { // a file, or a link, where another file's folder should be: nothing is written through a link
			return fmt.Errorf("%.80q is a file and a folder", d)
		}
	}
	switch {
	case total != p.Bytes:
		return errors.New("their size isn't what it says")
	case !program:
		return errors.New("Chimera's program isn't among them")
	case mac && (!strings.HasPrefix(p.Program, "Contents/MacOS/") || !seen["contents/info.plist"]):
		return errors.New("they aren't a Mac app's")
	case !mac && (len(p.Files) != 1 || strings.Contains(p.Program, "/")):
		return errors.New("Chimera is one program there")
	}
	return nil
}

// safeUpdatePath says whether p can be a file's path inside an update: relative, going only down, and
// the same path on every system.
func safeUpdatePath(p string) bool {
	if p == "" || len(p) > 400 || !utf8.ValidString(p) || strings.ContainsAny(p, "\\:*?\"<>|") {
		return false
	}
	if strings.ContainsFunc(p, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") || strings.HasPrefix(seg, " ") {
			return false
		}
	}
	return true
}

// insideLink says whether a link at p that points to target stays inside the update. A target goes up
// only at its start (path.Clean leaves it as it is): one that went up again after another link could
// come out somewhere else than it seems to.
func insideLink(p, target string) bool {
	return path.Clean(target) == target && !strings.HasPrefix(target, "/") && safeUpdatePath(path.Join(path.Dir(p), target))
}

// platforms is the systems the update was built for, in order.
func (m updateManifest) platforms() []string {
	var out []string
	for p := range m.Platforms {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

// newerThan says why an update can't take the place of a build with this version and stamp, or nil.
func (m updateManifest) newerThan(version, stamp string) error {
	mine := stampTime(stamp)
	switch {
	case mine.IsZero():
		return errors.New("this Chimera doesn't say when it was built, so nobody can tell which one is newer")
	case m.builtTime().Equal(mine):
		return errors.New("that's the Chimera that runs here already")
	case m.builtTime().Before(mine) || versionLess(m.Version, version):
		return errors.New("that's an older Chimera than the one here")
	}
	return nil
}
