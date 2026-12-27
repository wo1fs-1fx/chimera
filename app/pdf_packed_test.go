package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// packedReader compiles the PDF reader as build.sh does, into an app of its own in a folder with a space in its
// name, and has Chimera look for it there; there's no compiler then. It gives the app's folder.
func packedReader(t *testing.T) (app string) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("PDFs are read on a Mac only")
	}
	if _, err := exec.LookPath("swiftc"); err != nil {
		t.Skip("no swiftc here to make the packed reader with")
	}
	app = filepath.Join(t.TempDir(), "My Apps", "Chimera.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	plist, err := os.ReadFile("packaging/Info.plist") // with it, the folder is an app to macOS
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(strings.NewReplacer("__PROGRAM__", "ChimeraApp", "__VERSION__", Version, "__NODOCK__", "false").Replace(string(plist))), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("packaging/pdfread.sh", app).Output()
	if err != nil {
		t.Fatalf("packaging/pdfread.sh: %v %s", err, stderrOf(err))
	}
	dir := filepath.Join(app, "Contents", "Helpers")
	bin := filepath.Join(dir, "pdfread-"+pdfReadVersion)
	if got := strings.TrimSpace(string(out)); realDir(got) != realDir(bin) || !fileExists(bin) {
		t.Fatalf("it made %s, and Chimera looks for %s", got, bin)
	}
	packed, compiler := pdfReaderPacked, pdfCompiler
	t.Cleanup(func() { pdfReaderPacked, pdfCompiler = packed, compiler })
	pdfReaderPacked = func() string { return pdfHelpersOf(filepath.Join(app, "Contents", "MacOS", "chimera")) }
	pdfCompiler = func() string { return "" }
	return app
}

func stderrOf(err error) string {
	if e, ok := err.(*exec.ExitError); ok {
		return string(e.Stderr)
	}
	return ""
}

// tablePDF is a PDF of one page with a heading and a table of 3 columns, its lines drawn.
func tablePDF() []byte {
	var st strings.Builder
	st.WriteString("BT /F1 20 Tf 60 740 Td (Rental prices for March) Tj ET\n1.5 w\n")
	rows := [][3]string{{"Machine", "Day", "Week"}, {"Excavator", "310", "1240"}, {"Skid steer", "185", "740"}, {"Telehandler", "260", "1040"}}
	for i, r := range rows {
		y := 660 - 40*i
		for j, c := range r {
			x := 60 + 160*j
			fmt.Fprintf(&st, "%d %d 160 40 re S BT /F1 16 Tf %d %d Td (%s) Tj ET\n", x, y, x+10, y+14, c)
		}
	}
	return pdfOf(st.String())
}

// pdfOf is a PDF of one Letter page with the drawing given.
func pdfOf(draw string) []byte { return pdfPageOf(draw, 0, "") }

// pdfPageOf is one of a page turned by so many degrees, on which "/X0 Do" draws a form, if there is one.
func pdfPageOf(draw string, turned int, form string) []byte {
	const use = "/Resources << /Font << /F1 5 0 R >> /XObject << /X0 6 0 R >> >>"
	objs := []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Rotate %d /Contents 4 0 R %s >>", turned, use),
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(draw), draw), "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 612 792] %s /Length %d >>\nstream\n%s\nendstream", use, len(form), form)}
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	var offs []int
	for i, o := range objs {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, x)
	return []byte(b.String())
}

// PDFs are read on a Mac without Apple's command line tools: the app brings the reader compiled, wherever the
// app is (a folder with a space in its name), and read_file, look_at, a search and Docs all use that one,
// in the scripts' sandbox. Nothing is compiled then.
func TestTheMacAppBringsItsPDFReader(t *testing.T) {
	packedReader(t)
	a, _ := engineApp(t, nil)
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "spec.pdf"), linesPDF([]string{"The excavator digs a trench", "Its bucket holds half a cubic metre"}, []string{"Grease the pins every ten hours"}), 0o644); err != nil {
		t.Fatal(err)
	}
	scanOf(t, a.dataDir, filepath.Join(folder, "spec.pdf"), filepath.Join(folder, "scan.pdf")) // draws a page, too

	// read_file: a page's own text, and the words of a page that's a picture.
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	ts := &toolSet{app: a, engine: "Fake Flash", folder: folder, set: toolSetPDF, sees: true, pictures: a.picturesOf(sess.ID), limit: 1024}
	if res, shown, bad := toolCall(t, ts, "read_file", `{"path": "spec.pdf"}`); bad || !strings.Contains(res, "Grease the pins every ten hours") {
		t.Fatalf("read_file: %q (%s)", res, shown)
	}
	if res, shown, bad := toolCall(t, ts, "read_file", `{"path": "scan.pdf"}`); bad || !strings.Contains(res, "its words read from its picture ---\nThe excavator digs a trench") {
		t.Fatalf("a scan: %q (%s)", res, shown)
	}
	// look_at: a page drawn and shown.
	if res, shown, bad := toolCall(t, ts, "look_at", `{"path": "spec.pdf", "page": 2}`); bad || !strings.HasPrefix(res, "Above is page 2 of `spec.pdf`") || ts.lastPic == nil {
		t.Fatalf("look_at: %q (%s)", res, shown)
	}
	// A search in a PDF nobody has read yet.
	if doc, err := pdfOwnWords(context.Background(), t.TempDir(), filepath.Join(folder, "spec.pdf")); err != nil || !strings.Contains(strings.Join(doc.lines, "\n"), "half a cubic metre") {
		t.Fatalf("a search's words: %+v %v", doc, err)
	}
	// Docs.
	if pages, err := readDocFile(context.Background(), filepath.Join(folder, "scan.pdf"), a.dataDir); err != nil || len(pages) != 1 || !strings.Contains(pages[0].Text, "excavator digs a trench") {
		t.Fatalf("Docs: %+v %v", pages, err)
	}
	if fileExists(filepath.Join(a.dataDir, "pdf", "bin")) {
		t.Error("a reader was compiled into the data folder though the app brought one")
	}
}

// The reader the app brings gives what the one compiled on this Mac gives, tables in a scanned page
// included; and it asks macOS 13 for nothing that came later.
func TestThePackedPDFReaderDoesWhatACompiledOneDoes(t *testing.T) {
	compiled := t.TempDir()
	pdfHelperIn(t, compiled)
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "prices.pdf"), tablePDF(), 0o644); err != nil {
		t.Fatal(err)
	}
	scan := filepath.Join(folder, "scan.pdf")
	scanOf(t, compiled, filepath.Join(folder, "prices.pdf"), scan)
	read := func(data, file string) []pdfPage {
		t.Helper()
		var out []pdfPage
		if err := readPDFPages(context.Background(), data, file, 1, 0, func(p pdfPage) bool { out = append(out, p); return true }); err != nil {
			t.Fatal(err)
		}
		return out
	}
	want, wantText := read(compiled, scan), read(compiled, filepath.Join(folder, "prices.pdf"))
	app := packedReader(t)
	empty := t.TempDir()
	if got := read(empty, scan); fmt.Sprint(got) != fmt.Sprint(want) || len(got) != 1 || got[0].From != "picture" || !strings.Contains(got[0].Text, "Excavator") {
		t.Errorf("a scanned table: %+v, and the compiled one says %+v", got, want)
	}
	if got := read(empty, filepath.Join(folder, "prices.pdf")); fmt.Sprint(got) != fmt.Sprint(wantText) {
		t.Errorf("a page's own text: %+v, and the compiled one says %+v", got, wantText)
	}
	bin := filepath.Join(app, "Contents", "Helpers", "pdfread-"+pdfReadVersion)
	if out, err := exec.Command("xcrun", "vtool", "-show-build", bin).CombinedOutput(); err != nil || !strings.Contains(string(out), "minos 13.0") || !strings.Contains(string(out), "platform MACOS") {
		t.Errorf("made for: %v %s", err, out)
	}
	out, err := exec.Command("xcrun", "nm", "-m", "-u", bin).CombinedOutput()
	if err != nil {
		t.Fatalf("nm: %v %s", err, out)
	}
	for l := range strings.Lines(string(out)) {
		if strings.Contains(l, "_$s6Vision") && !strings.Contains(l, " weak external ") { // Vision's Swift part came after macOS 13
			t.Errorf("it doesn't start on an older macOS without %s", strings.TrimSpace(l))
		}
	}
}

// Wherever the app is, the sandbox lets its reader be read and started, and nothing else in a home folder.
func TestTheSandboxLetsTheAppsPDFReaderRun(t *testing.T) {
	for _, app := range []string{"/Users/alex/Applications/Chimera.app", "/Users/alex/My Apps/Chimera.app", "/Volumes/Alex's drive/Chimera.app",
		"/private/var/folders/ab/c0dc1b2x3y4z5w6v7u8t0000gn/X/1B2C3D4E-0000-4000-8000-000000000000/d/Chimera.app"} { // where macOS runs one that was opened in Downloads
		p := macScriptProfile(app+"/Contents/Helpers/pdfread-0123456789ab", "/private/tmp/chimera-pdf-1")
		if !strings.Contains(p, "(allow file-read* (subpath \"/private/tmp/chimera-pdf-1\") (subpath "+sbplQuote(app)+"))") {
			t.Errorf("%s: what it may read: %s", app, p)
		}
		if !strings.Contains(p, "(allow process-exec* (literal "+sbplQuote(app+"/Contents/Helpers/pdfread-0123456789ab")+")") {
			t.Errorf("%s: what may start: %s", app, p)
		}
	}
}

// A Chimera built without the reader, on a Mac that can't compile it, says what works: not a command
// for the Terminal.
func TestWithoutAPDFReaderTheWordsSayWhatWorks(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("PDFs are read on a Mac only")
	}
	defer func(b, c func() string) { pdfReaderPacked, pdfCompiler = b, c }(pdfReaderPacked, pdfCompiler)
	pdfReaderPacked, pdfCompiler = func() string { return t.TempDir() }, func() string { return "" }
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "spec.pdf"), linesPDF([]string{"The excavator digs a trench"}), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "Fake Flash", folder: folder, set: toolSetPDF}
	res, _, bad := toolCall(t, ts, "read_file", `{"path": "spec.pdf"}`)
	if !bad || res != "`spec.pdf` is a PDF whose words can't be read here: this copy of Chimera was built without its PDF reader. The Chimera app from its download page has it; until then, open the PDF in Preview and copy its words from there." {
		t.Errorf("read_file: %q", res)
	}
	if _, err := readDocFile(context.Background(), filepath.Join(folder, "spec.pdf"), t.TempDir()); err == nil || strings.Contains(err.Error(), "xcode-select") || !strings.Contains(err.Error(), "Preview") {
		t.Errorf("Docs: %v", err)
	}
}

// Compiling the reader goes on when whoever asked for it has stopped waiting: a folder's list waits for 4 seconds, and each
// one would have begun it anew.
func TestThePDFReaderIsCompiledToItsEnd(t *testing.T) {
	if !readsPDFs() {
		t.Skip("PDFs are read on a Mac only")
	}
	defer func(b, c func() string) { pdfReaderPacked, pdfCompiler = b, c }(pdfReaderPacked, pdfCompiler)
	dir := t.TempDir()
	slow := filepath.Join(dir, "swiftc")
	if err := os.WriteFile(slow, []byte("#!/bin/sh\nsleep 0.5\nwhile [ $# -gt 1 ]; do [ \"$1\" = -o ] && echo reader > \"$2\"; shift; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	pdfReaderPacked, pdfCompiler = func() string { return "" }, func() string { return slow }
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if bin, err := pdfReaderFor(ctx, dir); err != nil || !fileExists(bin) {
		t.Errorf("a compiler that takes longer than it was waited for: %q %v", bin, err)
	}
}
