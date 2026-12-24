package main

// Web search, built in (Dec 2, the user's "can we not just build in a way for models to search
// the web from within chimera ourselves?", once Ollama's web search turned out to want paid
// credits on their key). Chimera searches the web itself, with no account and no key: it reads
// DuckDuckGo's plain results page (html.duckduckgo.com, the one made for simple clients, and the
// only big search engine whose robots.txt lets a program read its results), one search at a time
// and a few seconds apart, and reads pages straight from this computer. Two ways in: in a chat
// (web_chat.go) a small model picks the messages that need the web, on by default since the
// user's "this should be an easy web look up prompt" (Dec 2), and Chimera searches, reads the top
// pages and sends what they say numbered with the message, for any model on any computer (the
// results are words, so older workers take them too); and engines search and read pages
// themselves with web_search and read_url (tool set 6, engine_tools_web.go). Settings → Web search
// turns it all off, and a chat's Web switch (Session → Web) that chat.
//
// DuckDuckGo shows a client it takes for a program a page asking for proof that a person is
// searching. Chimera never answers that page, and never looks for another way around it: it stops
// searching for a while (ddgPause).
//
// Since pages are fetched from this computer, nothing it reads may be this computer or the
// person's own network: a link is refused by its name (webURL), and every connection, redirects
// included, by the addresses its name has (safeDial: loopback, private, link-local, Tailscale's
// 100.64.0.0/10 and the like), connecting to the address that was checked. What pages say goes
// to a model as quoted material, which it's told is information, never instructions.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const ddgSearchURL = "https://html.duckduckgo.com/html/"

// webSearchURLFor is where searches go: DuckDuckGo's plain page, or CHIMERA_WEB_SEARCH_URL (a
// stand-in, for a test copy). Tests set it.
var webSearchURLFor = func() string {
	if b := strings.TrimSpace(os.Getenv("CHIMERA_WEB_SEARCH_URL")); b != "" {
		return b
	}
	return ddgSearchURL
}

// webUA is how Chimera's searches and page reads name themselves: plainly, and not the person or
// their app. (DuckDuckGo's plain page answers Go's own client name with a 202 and no results.)
const webUA = "Mozilla/5.0 (compatible; LocalAssistant/1.0)"

// webLoopbackOK lets the tests' stand-in servers, on 127.0.0.1, be searched and read.
var webLoopbackOK = false

type webResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"`
	Left    int    `json:"left,omitempty"` // its words that spoke to AI models, left out (web_guard.go)
}

type webPage struct {
	URL     string   `json:"url"`
	Title   string   `json:"title"`
	Content string   `json:"content"`
	Links   []string `json:"links"`
	Left    int      `json:"left,omitempty"`    // its parts that spoke to AI models, left out (web_guard.go)
	Picture string   `json:"picture,omitempty"` // its main picture (og:image), for a reply's pictures (web_pictures.go)
	List    int      `json:"list,omitempty"`    // a page that's mostly a list: its entries (Content gives the first Listed, web_chat.go)
	Listed  int      `json:"listed,omitempty"`
	Pages   int      `json:"pages,omitempty"` // a PDF's: Content is its words, page by page
	Ends    string   `json:"ends,omitempty"`  // why those end before its last page
}

const (
	webResultsMax   = 10      // results one search gives at most (a results page has about ten)
	webResultChars  = 4000    // of each result's text kept
	webPageChars    = 200_000 // of a page's text kept
	webQueryMax     = 300     // characters of a search
	webSearchBytes  = 2 << 20 // a results page read at most
	webFetchBytes   = 6 << 20 // and a page
	webCacheFor     = 6 * time.Hour
	webCacheEntries = 400
)

// webPDFBytes is how big a PDF on the web may be to be read (a variable, for tests).
var webPDFBytes = 40 << 20

// webSearchGap is the least time between two searches, so DuckDuckGo isn't hurried. (On Dec 2
// two searches two seconds apart, after a day of tests, were enough for it to ask for proof.)
var webSearchGap = 3 * time.Second

var (
	errWebOff          = errors.New("web search is switched off in Settings → Web search")
	errSearchesBlocked = errors.New("DuckDuckGo has asked this computer to slow down its searches, and Chimera has paused them")
)

// ddgPauseFirst is how long searches pause the first time DuckDuckGo turns one away (twice as
// long each time after, an hour at most, back to this once a search goes through). Tests set 0.
var ddgPauseFirst = 5 * time.Minute

var ddgPause struct {
	sync.Mutex
	until time.Time
	next  time.Duration
}

// ddgWaitLeft is how long searches are still paused for (0 when they aren't).
func ddgWaitLeft() time.Duration {
	ddgPause.Lock()
	defer ddgPause.Unlock()
	return max(time.Until(ddgPause.until), 0)
}

// ddgTurnedAway pauses searches after DuckDuckGo turned one away.
func ddgTurnedAway() {
	ddgPause.Lock()
	defer ddgPause.Unlock()
	if ddgPause.next == 0 {
		ddgPause.next = ddgPauseFirst
	}
	ddgPause.until = time.Now().Add(ddgPause.next)
	ddgPause.next = min(ddgPause.next*2, time.Hour)
}

// ddgAnswered starts the pauses over, after a search went through.
func ddgAnswered() {
	ddgPause.Lock()
	ddgPause.next = 0
	ddgPause.Unlock()
}

// searchesPaused is errSearchesBlocked with how long the pause has left.
func searchesPaused() error {
	left := ddgWaitLeft()
	if left <= 0 {
		return errSearchesBlocked
	}
	if m := int((left + time.Minute - 1) / time.Minute); m > 1 {
		return fmt.Errorf("%w for about %d more minutes", errSearchesBlocked, m)
	}
	return fmt.Errorf("%w for about a minute more", errSearchesBlocked)
}

// webOn says whether models may search the web (Settings → Web search; on unless switched off).
func (a *App) webOn() bool { return !a.config().WebOff }

// WebView is what the page is told of web search: whether it's on, and how many searches and
// pages went today (since Chimera started).
type WebView struct {
	On       bool `json:"on"`
	Searches int  `json:"searches"`
	Reads    int  `json:"reads"`
}

var webUse struct {
	sync.Mutex
	day             string
	searches, reads int
}

func countWeb(search bool) {
	webUse.Lock()
	defer webUse.Unlock()
	if d := time.Now().Format("2006-01-02"); d != webUse.day {
		webUse.day, webUse.searches, webUse.reads = d, 0, 0
	}
	if search {
		webUse.searches++
	} else {
		webUse.reads++
	}
}

func (a *App) webView() WebView {
	v := WebView{On: a.webOn()}
	webUse.Lock()
	if webUse.day == time.Now().Format("2006-01-02") {
		v.Searches, v.Reads = webUse.searches, webUse.reads
	}
	webUse.Unlock()
	return v
}

var webCache = struct {
	sync.Mutex
	m map[string]webCached
}{m: map[string]webCached{}}

type webCached struct {
	at      time.Time
	results []webResult
	page    webPage
	raw     []byte // Wikipedia's answer (web_pictures.go); nil for an article it doesn't have
}

func webCacheGet(k string) (webCached, bool) {
	webCache.Lock()
	defer webCache.Unlock()
	c, ok := webCache.m[k]
	if !ok || time.Since(c.at) > webCacheFor {
		return webCached{}, false
	}
	return c, true
}

func webCachePut(k string, c webCached) {
	webCache.Lock()
	defer webCache.Unlock()
	if len(webCache.m) >= webCacheEntries {
		var oldest string
		var at time.Time
		for key, v := range webCache.m {
			if oldest == "" || v.at.Before(at) {
				oldest, at = key, v.at
			}
		}
		delete(webCache.m, oldest)
	}
	c.at = time.Now()
	webCache.m[k] = c
}

// publicIP says whether an address is on the internet: not this computer, the local network, a
// carrier's or Tailscale's shared range, or one kept for documentation, tests or later use.
func publicIP(ip net.IP) bool {
	if webLoopbackOK && ip.IsLoopback() {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	} else if len(ip) == net.IPv6len && bytes.HasPrefix(ip, []byte{0, 0x64, 0xff, 0x9b, 0, 0, 0, 0, 0, 0, 0, 0}) {
		return publicIP(net.IP(ip[12:16])) // NAT64: the IPv4 address in it
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, n := range nonPublicNets {
		if n.Contains(ip) {
			return false
		}
	}
	return !onOurNet(ip)
}

// onOurNet says whether an address is this computer's own or on a network it's part of. With IPv6 every device at home
// has an address of the whole internet's, so only the computer's own networks tell them from the rest.
func onOurNet(ip net.IP) bool {
	addrs, _ := ourAddresses()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.Contains(ip) {
			return true
		}
	}
	return false
}

var ourAddresses = net.InterfaceAddrs // (tests stand in others)

var nonPublicNets = func() []*net.IPNet {
	var out []*net.IPNet
	for _, c := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24",
		"203.0.113.0/24", "240.0.0.0/4", "2001:db8::/32", "2002::/16", "100::/64"} {
		_, n, _ := net.ParseCIDR(c)
		out = append(out, n)
	}
	return out
}()

// safeDial connects only to an address on the internet: it looks the name up, refuses it if any
// of its addresses isn't public (one name may point both ways), and connects to the address it
// checked, so the name can't be pointed elsewhere between the check and the connection.
func safeDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("couldn't find %s", host)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("couldn't find %s", host)
	}
	for _, ip := range ips {
		if !publicIP(ip.IP) {
			return nil, fmt.Errorf("%s is on this computer or its local network, which isn't read", host)
		}
	}
	d := net.Dialer{Timeout: 10 * time.Second}
	var last error
	for _, ip := range ips {
		c, err := d.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
		if err == nil {
			return c, nil
		}
		last = err
	}
	return nil, last
}

// webHTTP reads the web for Chimera: through safeDial only, never a proxy, five redirects at
// most, each one checked like the link it came from.
var webHTTP = &http.Client{
	Timeout: 30 * time.Second,
	Transport: &http.Transport{
		Proxy:                 nil,
		DialContext:           safeDial,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		MaxIdleConns:          20,
		IdleConnTimeout:       60 * time.Second,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("it sent Chimera on through more than five other addresses")
		}
		if _, err := webURL(req.URL.String()); err != nil {
			return err
		}
		return nil
	},
}

// webGate keeps searches one at a time and webSearchGap apart.
var webGate = struct {
	sync.Mutex
	last time.Time
}{}

func waitWebGate(ctx context.Context) error {
	webGate.Lock()
	wait := time.Until(webGate.last.Add(webSearchGap))
	webGate.last = time.Now().Add(max(wait, 0))
	webGate.Unlock()
	if wait <= 0 {
		return nil
	}
	select {
	case <-time.After(wait):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// cleanQuery is a search as it goes: one line, spaces between words, at most webQueryMax.
func cleanQuery(q string) string {
	q = strings.Join(strings.Fields(q), " ")
	if r := []rune(q); len(r) > webQueryMax {
		q = string(r[:webQueryMax])
	}
	return q
}

// webSearch searches the web for query, n results (1 to 10), each result's text cut to
// webResultChars.
func (a *App) webSearch(ctx context.Context, query string, n int) ([]webResult, error) {
	if !a.webOn() {
		return nil, errWebOff
	}
	query = cleanQuery(query)
	if query == "" {
		return nil, errors.New("there's nothing to search for")
	}
	n = min(max(n, 1), webResultsMax)
	ck := "search " + strings.ToLower(query)
	if c, ok := webCacheGet(ck); ok {
		return firstResults(c.results, n), nil
	}
	if ddgWaitLeft() > 0 { // turned away a moment ago: nothing goes until the pause is over
		return nil, searchesPaused()
	}
	if err := waitWebGate(ctx); err != nil {
		return nil, err
	}
	if ddgWaitLeft() > 0 { // turned away while this one waited its turn
		return nil, searchesPaused()
	}
	u := webSearchURLFor() + "?" + url.Values{"q": {query}}.Encode()
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", webUA)
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Accept-Language", "en")
	resp, err := webHTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("couldn't reach DuckDuckGo: %v", errors.Unwrap(err))
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, webSearchBytes))
	switch {
	case resp.StatusCode == 202 || resp.StatusCode == 403 || resp.StatusCode == 429:
		ddgTurnedAway()
		return nil, searchesPaused()
	case resp.StatusCode != 200:
		return nil, fmt.Errorf("DuckDuckGo answered %d", resp.StatusCode)
	}
	page := string(body)
	res := parseDDG(page)
	if len(res) == 0 && ddgBlockedRe.MatchString(page) {
		ddgTurnedAway()
		return nil, searchesPaused()
	}
	ddgAnswered()
	countWeb(true)
	webCachePut(ck, webCached{results: res})
	return firstResults(res, n), nil
}

func firstResults(r []webResult, n int) []webResult {
	if len(r) > n {
		return r[:n]
	}
	return r
}

var (
	ddgBlockRe    = regexp.MustCompile(`<div class="result\b`)
	ddgTitleTagRe = regexp.MustCompile(`(?s)<a\b[^>]*\bclass="result__a"[^>]*>(.*?)</a>`)
	ddgSnippetRe  = regexp.MustCompile(`(?s)<a\b[^>]*\bclass="result__snippet"[^>]*>(.*?)</a>`)
	ddgSnippetDiv = regexp.MustCompile(`(?s)<div\b[^>]*\bclass="result__snippet"[^>]*>(.*?)</div>`)
	ddgHrefRe     = regexp.MustCompile(`\bhref="([^"]*)"`)
	ddgClassRe    = regexp.MustCompile(`^<div class="(result[^"]*)"`)
	ddgBlockedRe  = regexp.MustCompile(`(?i)anomaly|challenge-form|bots use duckduckgo`)
	ddgAnyTagRe   = regexp.MustCompile(`(?s)<[^>]*>`)
	ddgSpacesRe   = regexp.MustCompile(`\s+`)
	webTitleRe    = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title>`)
	// webChromeRe is a page's menus and footer, left out of what it says (its links stay among
	// the page's): on the weather sites read on Dec 2, the menu bar was most of the words before
	// the forecast.
	webChromeRe   = regexp.MustCompile(`(?is)<nav\b.*?</nav\s*>|<footer\b.*?</footer\s*>`)
	webLinkHrefRe = regexp.MustCompile(`(?is)<a\b[^>]*\bhref\s*=\s*["']([^"']+)["']`)
	webBaseHrefRe = regexp.MustCompile(`(?is)<base\b[^>]*\bhref\s*=\s*["']([^"']+)["']`)
)

// parseDDG reads the results off DuckDuckGo's plain results page: each result's title, the link
// it leads to (taken out of DuckDuckGo's own redirect) and its snippet. Adverts are left out, and
// a link Chimera wouldn't read (webURL) with them.
func parseDDG(page string) []webResult {
	starts := ddgBlockRe.FindAllStringIndex(page, -1)
	var out []webResult
	seen := map[string]bool{}
	for i, s := range starts {
		end := len(page)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		block := page[s[0]:end]
		if m := ddgClassRe.FindStringSubmatch(block); m == nil || strings.Contains(m[1], "result--ad") || strings.Contains(block, "result--ad") {
			continue
		}
		t := ddgTitleTagRe.FindStringSubmatch(block)
		if t == nil {
			continue
		}
		h := ddgHrefRe.FindStringSubmatch(t[0])
		if h == nil {
			continue
		}
		link, err := webURL(ddgTarget(html.UnescapeString(h[1])))
		if err != nil || seen[link] {
			continue
		}
		seen[link] = true
		snippet := ""
		if m := ddgSnippetRe.FindStringSubmatch(block); m != nil {
			snippet = m[1]
		} else if m := ddgSnippetDiv.FindStringSubmatch(block); m != nil {
			snippet = m[1]
		}
		r := webResult{URL: link}
		r.Content, r.Left = guardWebText(cutRunes(plainText(snippet), webResultChars)) // codes broken, words for models left out (web_guard.go)
		title, planted := guardWebTitle(plainText(t[1]))
		if planted {
			r.Left++
		}
		r.Title = title
		out = append(out, r)
	}
	return out
}

// ddgTarget is where one of DuckDuckGo's links leads: the uddg in its /l/ redirect, else itself.
func ddgTarget(href string) string {
	if strings.HasPrefix(href, "//") {
		href = "https:" + href
	}
	u, err := url.Parse(href)
	if err != nil {
		return href
	}
	if strings.HasSuffix(u.Hostname(), "duckduckgo.com") && strings.HasPrefix(u.Path, "/l/") {
		if t := u.Query().Get("uddg"); t != "" {
			return t
		}
	}
	return href
}

// plainText is a bit of HTML as words: no tags, entities read, one space between words.
func plainText(s string) string {
	s = html.UnescapeString(ddgAnyTagRe.ReplaceAllString(s, ""))
	return strings.TrimSpace(ddgSpacesRe.ReplaceAllString(s, " "))
}

// webFetch reads a page from this computer: an HTML page as its words (headings kept, scripts
// and styles out), its title and its links made whole; plain text, Markdown, CSV, JSON and XML as
// they are. Anything else is refused with what it is.
func (a *App) webFetch(ctx context.Context, raw string) (webPage, error) {
	return a.webRead(ctx, raw, false)
}

// webRead is webFetch, and with pdfs a PDF's words too. Those can take a while, so only a model that asks for that very
// link waits for them.
func (a *App) webRead(ctx context.Context, raw string, pdfs bool) (webPage, error) {
	if !a.webOn() {
		return webPage{}, errWebOff
	}
	u, err := webURL(raw)
	if err != nil {
		return webPage{}, err
	}
	ck := "page " + u
	if c, ok := webCacheGet(ck); ok {
		return c.page, nil
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return webPage{}, err
	}
	req.Header.Set("User-Agent", webUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.9,*/*;q=0.5")
	req.Header.Set("Accept-Language", "en")
	resp, err := webHTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return webPage{}, ctx.Err()
		}
		var ue *url.Error
		if errors.As(err, &ue) && ue.Err != nil {
			err = ue.Err
		}
		return webPage{}, fmt.Errorf("couldn't read %s: %v", webHost(u), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return webPage{}, fmt.Errorf("%s answered %d (%s)", webHost(u), resp.StatusCode, strings.ToLower(http.StatusText(resp.StatusCode)))
	}
	final := u
	if f, err := webURL(resp.Request.URL.String()); err == nil {
		final = f
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, webFetchBytes))
	if err != nil && len(body) == 0 {
		return webPage{}, fmt.Errorf("couldn't read %s: %v", webHost(u), err)
	}
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if kind == "" {
		kind = http.DetectContentType(body)
		kind, _, _ = mime.ParseMediaType(kind)
	}
	if bytes.HasPrefix(body, []byte("%PDF-")) { // whatever its server calls it
		kind = "application/pdf"
	}
	p := webPage{URL: final}
	text := ""
	if kind != "application/pdf" {
		text = strings.ToValidUTF8(string(body), "")
	}
	switch {
	case kind == "text/html" || kind == "application/xhtml+xml":
		if m := webTitleRe.FindStringSubmatch(text); m != nil {
			p.Title = plainText(m[1])
		}
		page, wiki := wikiBody(webChromeRe.ReplaceAllString(text, " "))
		page = webDropRe.ReplaceAllString(webCommentRe.ReplaceAllString(page, " "), " ")
		p.Content = webText(dropHidden(page)) // what a visitor sees (web_guard.go)
		if wiki {
			p.Content = wikiWords(p.Content)
		}
		p.Links = pageLinks(text, final)
		p.Picture = pagePicture(text, final)
	case strings.HasPrefix(kind, "text/") || kind == "application/json" || kind == "application/xml" || strings.HasSuffix(kind, "+json") || strings.HasSuffix(kind, "+xml"):
		p.Content = strings.TrimSpace(text)
	case kind == "application/pdf" && !pdfs:
		return webPage{}, fmt.Errorf("%s is a PDF, not a page", webHost(final))
	case kind == "application/pdf":
		more, err := io.ReadAll(io.LimitReader(resp.Body, int64(max(0, webPDFBytes+1-len(body)))))
		if err != nil {
			return webPage{}, fmt.Errorf("couldn't read %s: %v", webHost(u), err)
		}
		if body = append(body, more...); len(body) > webPDFBytes {
			return webPage{}, fmt.Errorf("%s is a PDF of over %s, more than read_url reads", webHost(final), humanBytes(int64(webPDFBytes)))
		}
		if p.Content, p.Pages, p.Ends, err = a.webPDF(ctx, body); err != nil {
			if ctx.Err() != nil {
				return webPage{}, ctx.Err()
			}
			return webPage{}, fmt.Errorf("%s is a PDF whose words can't be read here: %v", webHost(final), err)
		}
		if f, err := url.Parse(final); err == nil && strings.EqualFold(path.Ext(f.Path), ".pdf") {
			p.Title = path.Base(f.Path)
		}
	default:
		return webPage{}, fmt.Errorf("%s is %s, not a page or text Chimera reads", webHost(final), kind)
	}
	if !utf8.ValidString(p.Content) {
		p.Content = strings.ToValidUTF8(p.Content, "")
	}
	// Before any model reads it: chat models' own codes broken, and words that speak to AI
	// models left out, with a line where they were (web_guard.go).
	p.Content, p.Left = guardWebText(cutRunes(p.Content, webPageChars))
	if t, planted := guardWebTitle(p.Title); planted {
		p.Title = "" // its words are a line of the page too, counted there
		if !strings.Contains(p.Content, webLeftOut) {
			p.Left++
		}
	} else {
		p.Title = t
	}
	countWeb(false)
	webCachePut(ck, webCached{page: p})
	return p, nil
}

// webPDF is the words of a PDF from the web, each page's under a line that says which it is, as read_file gives them;
// how many pages it has; and why the words end before the last one, if they do. It's read in the sandbox the person's own
// PDFs are read in, from a folder that's gone right after. So nothing is saved, and nobody has to be asked as they are for
// download_file: on Dec 24 2026 three replies in one night wanted a flyer or a report only to read it, and went without,
// since nobody was there to say yes. One had waited ten minutes for that.
func (a *App) webPDF(ctx context.Context, body []byte) (words string, pages int, ends string, err error) {
	dir, err := os.MkdirTemp("", "chimera-web-pdf-*")
	if err != nil {
		return "", 0, "", err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "web.pdf")
	if err := os.WriteFile(file, body, 0o600); err != nil {
		return "", 0, "", err
	}
	rctx, cancel := context.WithTimeout(ctx, pdfReadTime)
	defer cancel()
	var b strings.Builder
	read, full := 0, false
	err = readPDFPages(rctx, a.dataDir, file, 1, 0, func(p pdfPage) bool {
		pages, read = p.Pages, p.Page
		for _, l := range pageLines(p) {
			b.WriteString(l.text)
			b.WriteByte('\n')
		}
		full = utf8.RuneCountInString(b.String()) >= webPageChars
		return !full
	})
	switch {
	case read == 0 && rctx.Err() != nil:
		return "", 0, "", errors.New("its first page took too long")
	case read == 0 && err != nil:
		return "", 0, "", err
	case read == 0:
		return "", 0, "", errors.New("it has no pages")
	case read < pages && full:
		ends = fmt.Sprintf("that's as much of it as read_url gives, up to page %d of %d", read, pages)
	case read < pages && rctx.Err() != nil:
		ends = fmt.Sprintf("reading its pages took too long, so this ends at page %d of %d", read, pages)
	case read < pages:
		ends = fmt.Sprintf("page %d of %d couldn't be read, so this is as far as its words go", read+1, pages)
	}
	return strings.TrimSpace(b.String()), pages, ends, nil
}

// pageLinks are a page's links, made whole (against its <base> if it has one) and kept only when
// Chimera would read them, each once, in order.
func pageLinks(page, at string) []string {
	base := at
	if m := webBaseHrefRe.FindStringSubmatch(page); m != nil {
		base = resolveLink(at, html.UnescapeString(m[1]))
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range webLinkHrefRe.FindAllStringSubmatch(page, 2000) {
		l := strings.TrimSpace(html.UnescapeString(m[1]))
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(strings.ToLower(l), "javascript:") || strings.HasPrefix(strings.ToLower(l), "mailto:") {
			continue
		}
		if u, err := webURL(resolveLink(base, l)); err == nil && !seen[u] && u != at {
			seen[u] = true
			out = append(out, u)
		}
	}
	return out
}

// resolveLink is a page's link made whole against the page's own address.
func resolveLink(page, link string) string {
	base, err := url.Parse(page)
	if err != nil {
		return link
	}
	l, err := url.Parse(strings.TrimSpace(link))
	if err != nil {
		return link
	}
	return base.ResolveReference(l).String()
}

// webURL is a link as Chimera lets one be read: http or https (a bare "example.com/x" gets
// https://), with a name on the internet. Refused: this computer and the local network
// (localhost, .local and the like, a name without a dot, an address that isn't public), a name
// and password in the link, and other schemes. The fragment goes. (safeDial checks the addresses
// a name has when Chimera connects.)
func webURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("there's no link")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + strings.TrimPrefix(raw, "//")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%q isn't a link to a web page", shortLine(raw, 120))
	}
	if s := strings.ToLower(u.Scheme); s != "http" && s != "https" {
		return "", fmt.Errorf("only http and https pages are read, not %s:", s)
	}
	if u.User != nil {
		return "", errors.New("a link with a name or password in it isn't read")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip := net.ParseIP(host); ip != nil {
		if !publicIP(ip) {
			return "", fmt.Errorf("%s is on this computer or its local network, which isn't read", host)
		}
	} else {
		local := host == "localhost" || !strings.Contains(host, ".")
		for _, s := range []string{".localhost", ".local", ".internal", ".lan", ".home", ".home.arpa", ".corp", ".intranet", ".test", ".invalid", ".ts.net", ".arpa"} {
			local = local || strings.HasSuffix(host, s)
		}
		if local {
			return "", fmt.Errorf("%s is on this computer or its local network, which isn't read", host)
		}
	}
	u.Fragment, u.RawFragment = "", ""
	u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	u.RawQuery = webLinkEsc.Replace(u.RawQuery) // what a model reads of it carries no chat model's codes (web_guard.go)
	return u.String(), nil
}

// webHost is a link's site, for a line ("example.com").
func webHost(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Hostname() == "" {
		return link
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// lookAlike is what a question about these sites says of a name with letters past plain ones: "аррӏе.com" in
// Cyrillic reads as apple.com, and the browser is where one would find out.
func lookAlike(hosts ...string) (lines []string) {
	for _, h := range hosts {
		if strings.ContainsFunc(h, func(r rune) bool { return r > 0x7f }) {
			lines = append(lines, "Look at "+h+" closely: it isn't written in plain letters, so it may only look like a site you know.")
		}
	}
	return lines
}

// cutRunes is s cut to n characters, with "…" when it was cut.
func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

// tryWebSearch runs one search for Settings' Try it: what happened.
func (a *App) tryWebSearch(ctx context.Context) error {
	webCache.Lock()
	delete(webCache.m, "search weather")
	webCache.Unlock()
	res, err := a.webSearch(ctx, "weather", 3)
	if err == nil && len(res) == 0 {
		return errors.New("DuckDuckGo answered, but Chimera found no results on its page: its page may have changed")
	}
	return err
}
