package main

import (
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
)

// A page in UTF-16, as Windows PowerShell writes its reports, comes as it is: with a script of other letters in front nobody
// could read it.
func TestAPageInUTF16ComesAsItIs(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	dir, words := t.TempDir(), utf16.Encode([]rune("<!DOCTYPE html>\r\n<html><head><title>Report</title></head><body><p>C: 120 GB free</p></body></html>"))
	for name, x := range map[string]struct {
		mark  string
		order binary.AppendByteOrder
	}{"little.html": {"\xff\xfe", binary.LittleEndian}, "big.html": {"\xfe\xff", binary.BigEndian}} {
		page := []byte(x.mark)
		for _, u := range words {
			page = x.order.AppendUint16(page, u)
		}
		if err := os.WriteFile(filepath.Join(dir, name), page, 0o644); err != nil {
			t.Fatal(err)
		}
		for _, how := range [][2]string{{"", "document"}, {"?in=chat", "iframe"}} {
			req, _ := http.NewRequest("GET", srv.URL+"/preview/"+a.previews.addFile(name, dir)+"/"+name+how[0], nil)
			req.Header.Set("Sec-Fetch-Dest", how[1])
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if string(got) != string(page) {
				t.Errorf("%s in a %s: it begins with %.60q", name, how[1], got)
			}
		}
	}
}
