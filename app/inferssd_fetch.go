package main

// inferssd_fetch.go: InferSSD on Windows, where it doesn't come with Chimera: the makers' own package is
// downloaded once, when the first big model is asked for, and held to its pinned size and hash. There are two:
// one for NVIDIA cards whose driver is new enough (740 MB), and one for everything else (57 MB).
//
// Nobody has run this on a Windows PC yet: tests stand in for the package.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	ssdNvidiaDriver = 576.57   // the oldest driver the package for NVIDIA cards runs with
	ssdUnpackMax    = 16 << 30 // far more than a package unpacks to
)

// nvidiaDriver is the version of this computer's NVIDIA driver (0: there's none). A variable, for tests.
var nvidiaDriver = sync.OnceValue(func() float64 {
	out, _, _ := strings.Cut(runOut(5*time.Second, "nvidia-smi", "--query-gpu=driver_version", "--format=csv,noheader"), "\n")
	n, _ := strconv.ParseFloat(strings.TrimSpace(out), 64)
	return n
})

// windowsRelease is which of the makers' packages this computer gets.
func (p *InferSSD) windowsRelease() string {
	if nvidiaDriver() >= ssdNvidiaDriver {
		return "windows-amd64-cuda"
	}
	return "windows-amd64-vulkan"
}

// fetch downloads the makers' package and unpacks it.
func (p *InferSSD) fetch(ctx context.Context, say func(string)) error {
	rel, ok := p.pins.Releases[p.windowsRelease()]
	if !ok {
		return errors.New("there's no InferSSD for this computer")
	}
	if err := os.MkdirAll(p.root, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(p.root, rel.Path)
	have := partSize(dst+".incomplete", rel.Size)
	if sizeIs(dst, rel.Size) {
		have = rel.Size
	}
	need := rel.Size - have + min(4*rel.Size, 1.1e9) // unpacked it's 178 MB, or 1.05 GB for NVIDIA cards
	if free := freeBytesAt(p.root); free > 0 && free < need {
		return fmt.Errorf("it needs about %s of free space, and this computer has %s", decimalBytes(need), decimalBytes(free))
	}
	if have < rel.Size || checkSum(dst, rel.Size, rel.SHA256, false) != nil {
		_ = os.Remove(dst)
		url := githubBase + "/wici-ai/inferssd/releases/download/" + p.pins.Version + "/" + rel.Path
		log.Printf("inferssd: downloading %s (%s)", url, decimalBytes(rel.Size))
		var prog dlProgress
		prog.reset(rel.Size)
		over := make(chan struct{})
		go func() {
			for tick := time.NewTicker(time.Second); ; {
				select {
				case <-over:
					tick.Stop()
					return
				case <-tick.C:
					done, _, _ := prog.get()
					say(fmt.Sprintf("Getting it ready: downloading the program that runs it, once (%s of %s)…", decimalBytes(done), decimalBytes(rel.Size)))
				}
			}
		}()
		err := fetchChecked(ctx, url, dst, rel.Size, rel.SHA256, false, &prog)
		close(over)
		if err != nil {
			return errors.New("it couldn't be downloaded: " + strings.TrimSuffix(firstOf(fetchWords(err), err.Error()), " (install again to fetch it again)"))
		}
	}
	say("Getting it ready: unpacking the program that runs it, once…")
	err := p.place(ctx, func(in string) error {
		all := filepath.Join(filepath.Dir(in), "all")
		if err := unzipAll(ctx, dst, all, ssdUnpackMax); err != nil {
			return fmt.Errorf("it couldn't be unpacked: %w", err)
		}
		if err := os.Remove(in); err != nil {
			return err
		}
		if err := os.Rename(filepath.Join(all, strings.TrimSuffix(rel.Path, ".zip")), in); err != nil {
			return errors.New("what was downloaded isn't laid out as it should be")
		}
		return p.startsHere(ctx, filepath.Join(in, "bin", "inferssd.exe"))
	})
	if err != nil {
		return err
	}
	_ = os.Remove(dst)
	return nil
}

// startsHere has a program say its version: a computer that lacks something it needs is told so here, not in
// the middle of a model's start.
func (p *InferSSD) startsHere(ctx context.Context, exe string) error {
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, exe, "--version")
	cmd.Env = engineEnv(p.env("")...)
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || !strings.Contains(string(out), p.pins.Version) {
		return fmt.Errorf("it doesn't start on this computer: %s", firstOf(lastLines(string(out), 2), fmt.Sprint(err)))
	}
	return nil
}
