package main

import (
	"encoding/base64"
	"fmt"
	"image/png"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// qrReaderSwift reads QR codes with macOS's own reader (Core Image), one picture an
// argument, printing "OK <base64 of the text>" or "ERR <why>" for each.
const qrReaderSwift = `import CoreImage
import Foundation
let det = CIDetector(ofType: CIDetectorTypeQRCode, context: nil, options: [CIDetectorAccuracy: CIDetectorAccuracyHigh])!
for path in CommandLine.arguments.dropFirst() {
    guard let img = CIImage(contentsOf: URL(fileURLWithPath: path)) else { print("ERR load"); continue }
    let got = det.features(in: img).compactMap { ($0 as? CIQRCodeFeature)?.messageString }
    if let s = got.first { print("OK " + Data(s.utf8).base64EncodedString()) } else { print("ERR none") }
}
`

// TestQRCodesReadBack makes codes of every level at versions 1 to 14, each as full as
// it can be, and has macOS's QR reader read them: the tables, the error correction,
// the masks and the format and version bits all have to be right for that.
func TestQRCodesReadBack(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("reads the codes back with macOS's Core Image")
	}
	swiftc, err := exec.LookPath("swiftc")
	if err != nil {
		t.Skip("no swiftc to build the reader")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "read.swift")
	bin := filepath.Join(dir, "read")
	if err := os.WriteFile(src, []byte(qrReaderSwift), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(swiftc, "-O", "-o", bin, src).CombinedOutput(); err != nil {
		t.Skipf("couldn't build the reader: %v %s", err, out)
	}

	qrBoost = false
	defer func() { qrBoost = true }()
	rng := rand.New(rand.NewSource(7))
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789:/?=&.-_ "
	type made struct {
		text, file string
		ver, level int
	}
	var all []made
	for level := qrL; level <= qrH; level++ {
		for ver := 1; ver <= 14; ver++ {
			count := 8
			if ver >= 10 {
				count = 16
			}
			n := (qrDataCodewords(ver, level)*8 - 4 - count) / 8 // as full as this version gets
			b := make([]byte, n)
			for i := range b {
				b[i] = letters[rng.Intn(len(letters))]
			}
			text := strings.TrimSpace(string(b)) + "x" // no space at either end, which readers may trim
			if len(text) > n {
				text = text[:n]
			}
			q, err := qrEncode(text, level)
			if err != nil {
				t.Fatal(err)
			}
			if q.Version != ver || q.Level != level {
				t.Fatalf("%d bytes at level %d: version %d level %d, want version %d", len(text), level, q.Version, q.Level, ver)
			}
			file := filepath.Join(dir, fmt.Sprintf("v%02d-l%d.png", ver, level))
			f, err := os.Create(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, q.image(6)); err != nil {
				t.Fatal(err)
			}
			f.Close()
			all = append(all, made{text, file, ver, level})
		}
	}
	args := make([]string, len(all))
	for i, m := range all {
		args[i] = m.file
	}
	out, err := exec.Command(bin, args...).Output()
	if err != nil {
		t.Fatalf("the reader failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != len(all) {
		t.Fatalf("the reader gave %d answers for %d codes", len(lines), len(all))
	}
	for i, m := range all {
		got, ok := strings.CutPrefix(lines[i], "OK ")
		if !ok {
			t.Errorf("version %d level %d: not read (%s)", m.ver, m.level, lines[i])
			continue
		}
		b, _ := base64.StdEncoding.DecodeString(got)
		if string(b) != m.text {
			t.Errorf("version %d level %d: read %q, want %q", m.ver, m.level, b, m.text)
		}
	}
	t.Logf("macOS's reader read %d codes back", len(all))
}

// TestAPairingLinkIsASmallCode: the link a phone scans fits a small code, at M or better,
// and the SVG draws every dark module.
func TestAPairingLinkIsASmallCode(t *testing.T) {
	link := "http://studio.local:7477/pair?k=" + strings.Repeat("9f", 16)
	q, err := qrEncode(link, qrM)
	if err != nil {
		t.Fatal(err)
	}
	if q.Version > 5 || q.Level < qrM {
		t.Errorf("version %d level %d for a pairing link", q.Version, q.Level)
	}
	svg, err := qrSVG(link)
	if err != nil {
		t.Fatal(err)
	}
	dark := 0
	for _, row := range q.Modules {
		for _, d := range row {
			if d {
				dark++
			}
		}
	}
	drawn := 0
	for _, run := range strings.Split(svg, "M")[1:] {
		var x, y, w int
		if _, err := fmt.Sscanf(run, "%d %dh%d", &x, &y, &w); err == nil {
			drawn += w
		}
	}
	if drawn != dark {
		t.Errorf("the SVG draws %d dark modules of %d", drawn, dark)
	}
	if !strings.HasPrefix(svg, "<svg") || !strings.Contains(svg, `viewBox="0 0 `) {
		t.Errorf("not an SVG: %.80s", svg)
	}
	if _, err := qrEncode(strings.Repeat("x", 3000), qrM); err == nil {
		t.Error("3,000 bytes made a code")
	}
}
