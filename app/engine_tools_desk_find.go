package main

// search_files past plain text (tool set 13): the words of PDF, Word, Excel, PowerPoint, OpenDocument, EPUB and
// RTF files, and the names of files and folders. Each document's words are read once and kept a while
// (docKeep), a few at a time and ahead of the search, so the second search through a folder of leases takes no
// time. A PDF is searched by its own text: one that's a scan, with its words only in pictures, is named, and
// read_file reads it.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const (
	searchDocMax   = 256 << 20 // a document looked in at most: one full of pictures still has few words
	searchNamesMax = 20        // names given beside the lines
	searchAtOnce   = 4         // documents read at once
)

// searchedDocument says whether search_files looks in a file as a document.
func searchedDocument(full string, head []byte) bool {
	if bytes.HasPrefix(head, []byte("%PDF-")) {
		return true
	}
	return isDocument(head) && documentExt[strings.ToLower(filepath.Ext(full))]
}

// docRead is one document being read, for whoever else wants it meanwhile.
type docRead struct {
	done chan struct{}
	t    *docText
	err  error
}

var docReads = struct {
	mu  sync.Mutex
	now map[string]*docRead
}{now: map[string]*docRead{}}

// documentSearched is a document's words for a search, read once however many ask for them.
func (ts *toolSet) documentSearched(ctx context.Context, full string, st os.FileInfo, head []byte) (*docText, error) {
	pdf := bytes.HasPrefix(head, []byte("%PDF-"))
	key := docKey(full, st)
	if t, err, ok := docKeep.get(key + fmt.Sprint(false)); ok {
		return t, err
	}
	docReads.mu.Lock()
	if r := docReads.now[key]; r != nil {
		docReads.mu.Unlock()
		select {
		case <-r.done:
			if r.err == nil || !errors.Is(r.err, context.Canceled) && !errors.Is(r.err, context.DeadlineExceeded) || ctx.Err() != nil {
				return r.t, r.err
			}
			return nil, r.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	r := &docRead{done: make(chan struct{})}
	docReads.now[key] = r
	docReads.mu.Unlock()
	if pdf {
		if r.t, r.err = pdfOwnWords(ctx, ts.dataDir(), full); ctx.Err() == nil {
			docKeep.put(key+fmt.Sprint(false), r.t, r.err)
		}
	} else {
		r.t, r.err = documentWords(ctx, full, st, head, false)
	}
	docReads.mu.Lock()
	delete(docReads.now, key)
	docReads.mu.Unlock()
	close(r.done)
	return r.t, r.err
}

func (ts *toolSet) dataDir() string {
	if ts.app == nil {
		return ""
	}
	return ts.app.dataDir
}

// pdfOwnWords is a PDF's words for a search: the ones read_file has read already, when it read them all, else
// each page's own text, with none of its pictures read.
func pdfOwnWords(ctx context.Context, dataDir, full string) (*docText, error) {
	if dataDir == "" {
		return nil, errPDFMacOnly
	}
	out := &docLines{}
	pics, pages := 0, 0
	take := func(p pdfPage) bool {
		pages = p.Pages
		if p.Text == "" && p.Page > 0 {
			pics++
		}
		out.marks = append(out.marks, docMark{len(out.lines), fmt.Sprintf("page %d", p.Page)})
		for _, l := range pageLines(p) {
			out.add(l.text)
		}
		return !out.full
	}
	if sum := fileSum(full); sum != "" {
		if w := loadPDFWords(dataDir, sum); w.complete() {
			for _, p := range w.Read {
				take(p)
			}
			t := out.text("a PDF")
			return t, nil
		}
	}
	if err := pdfPages(ctx, dataDir, full, take, "text"); err != nil {
		return nil, err
	}
	t := out.text("a PDF")
	t.pictures = pages > 0 && pics*2 > pages
	return t, nil
}

// searchAhead reads the documents among paths a few at a time, so the search that comes after finds them read.
// done waits for what it began to end.
func (ts *toolSet) searchAhead(ctx context.Context, paths []string, skip func(string, os.FileInfo) bool) (done func()) {
	next := make(chan string)
	var all sync.WaitGroup
	readers := min(searchAtOnce, max(runtime.NumCPU()/2, 1))
	all.Add(readers + 1)
	for range readers {
		go func() {
			defer all.Done()
			for p := range next {
				st, err := os.Stat(p)
				if err != nil || !st.Mode().IsRegular() || st.Size() > searchDocMax || skip(p, st) {
					continue
				}
				if head := readHead(p, 8<<10); searchedDocument(p, head) {
					_, _ = ts.documentSearched(ctx, p, st, head)
				}
			}
		}()
	}
	go func() {
		defer all.Done()
		defer close(next)
		for _, p := range paths {
			if ext := strings.ToLower(filepath.Ext(p)); ext != ".pdf" && !documentExt[ext] {
				continue
			}
			select {
			case next <- p:
			case <-ctx.Done():
				return
			}
		}
	}()
	return all.Wait
}

// docsFound is what a search says of the documents among the files, beside the lines it found.
type docsFound struct {
	looked  int
	scans   []string // PDFs whose words are only in pictures
	locked  []string
	unread  int // that couldn't be read, or not here
	macOnly int // PDFs, on a computer that reads none
}

func (f *docsFound) add(name string, t *docText, err error) {
	switch {
	case errors.Is(err, errPDFMacOnly):
		f.macOnly++
	case errors.Is(err, errPDFLocked), errors.Is(err, errDocLocked):
		f.locked = append(f.locked, name)
	case err != nil || t == nil:
		f.unread++
	case t.pictures:
		f.scans = append(f.scans, name)
		f.looked++
	default:
		f.looked++
	}
}

// words is that, a sentence for each kind ("" for none).
func (f *docsFound) words() string {
	some := func(names []string) string {
		more := ""
		if len(names) > 5 {
			more, names = fmt.Sprintf(" and %d more", len(names)-5), names[:5]
		}
		return "`" + strings.Join(names, "`, `") + "`" + more
	}
	s := ""
	if n := len(f.scans); n > 0 {
		s += fmt.Sprintf(" %s only pictures of pages, so the search can't see the words: read_file reads %s: %s.", map[bool]string{true: "1 PDF is", false: fmt.Sprintf("%d PDFs are", n)}[n == 1],
			map[bool]string{true: "it", false: "them"}[n == 1], some(f.scans))
	}
	if n := len(f.locked); n > 0 {
		s += fmt.Sprintf(" %s locked with a password: %s.", map[bool]string{true: "1 document is", false: fmt.Sprintf("%d documents are", n)}[n == 1], some(f.locked))
	}
	if f.unread > 0 {
		s += fmt.Sprintf(" %s couldn't be read.", countOf(f.unread, "document", "documents"))
	}
	if f.macOnly > 0 {
		s += fmt.Sprintf(" %s searched: Chimera reads PDFs on a Mac.", map[bool]string{true: "1 PDF wasn't", false: fmt.Sprintf("%d PDFs weren't", f.macOnly)}[f.macOnly == 1])
	}
	return s
}

// nameSearch says whether a name has every word looked for in it, however it's written; nil for what no name
// would have.
func nameSearch(text string) func(string) bool {
	words := strings.Fields(foldName(text))
	if len(words) == 0 || len(words) > 6 {
		return nil
	}
	return func(name string) bool {
		n := foldName(name)
		for _, w := range words {
			if !strings.Contains(n, w) {
				return false
			}
		}
		return true
	}
}

// namesToo is what a search says of the names that have what was looked for ("" for none).
func namesToo(names []string, more int) string {
	if len(names) == 0 {
		return ""
	}
	s := "`" + strings.Join(names, "`, `") + "`"
	if more > 0 {
		s += fmt.Sprintf(" and %d more", more)
	}
	return s
}

// folderName is a folder's name as names are given, with a slash.
func folderName(name string, dir bool) string {
	if dir {
		return strings.TrimSuffix(name, "/") + "/"
	}
	return path.Clean(name)
}
