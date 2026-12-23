package main

// What the blind judges of Dec 22's afternoon found on nine websites that the walk had passed over, each measured
// (page_walk.go says why only what's measured is told): a phone's menu that falls apart once the page has been
// scrolled (three of the nine, the best one among them), words hard against the window's edge or their box's, a
// heading left out of its kind's style, pictures that end before their places in a gallery do, a box to tick that
// signs one up whether they like it or not, and a game that's out now and sold ahead.

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type walkBoxes struct {
	W      int        `json:"w"`
	Flush  []walkPart `json:"flush"`  // words hard against the window's edge; by: how many lines of them there are
	Boxed  []walkBox  `json:"boxed"`  // and against the side of a box that's seen as one
	Odd    []walkBox  `json:"odd"`    // a heading much smaller than the others of its kind
	Stuck  []walkBox  `json:"stuck"`  // told to stay beside the words, with no room to
	Ends   []walkBox  `json:"ends"`   // a wide button with its words at one end
	Inline []walkBox  `json:"inline"` // drawn inline around blocks
	Short  []walkBox  `json:"short"`  // pictures that end before their places in a gallery do
	NoPlay string     `json:"noplay"` // a film to play, and nothing that could show one
}

type walkBox struct {
	At  string `json:"at"`
	Key string `json:"key"`
	On  string `json:"on"`
	In  string `json:"in"`
	Way string `json:"way"`
	Px  int    `json:"px"`
	Of  int    `json:"of"`
	By  int    `json:"by"`
	N   int    `json:"n"`
	All int    `json:"all"`
}

// faults is what one look at the page's boxes found; phone says it was a phone's.
func (b walkBoxes) faults(phone bool, add addFault) {
	where := map[bool]string{true: " on a phone", false: ""}[phone]
	if len(b.Flush) > 0 {
		x, more := b.Flush[0], ""
		if x.By > 1 {
			more = fmt.Sprintf(", with %s of its words", countOf(x.By-1, "more piece", "more pieces"))
		}
		add("flush", 2, "", "%s stands hard against the window's edge%s%s: they're outside the page's container, or it has no padding there. Give them the page's margin at both sides", x.At, where, more)
	}
	for _, x := range b.Boxed {
		add("boxed", 2, x.On, "words in `%s` touch its side%s, %s for one: it has a ground or a line of its own, and no padding. Give it some", x.On, where, x.At)
	}
	for _, x := range b.Inline {
		add("inline", 2, x.Key, "`%s` is drawn inline around blocks (`%s`), so its ground and its padding fall apart into pieces: give it display: block", x.Key, x.On)
	}
	for _, x := range b.Odd {
		why := ""
		if x.In != "" && x.On != "" {
			why = fmt.Sprintf(": it stands in `%s`, the others in `%s`, which their style hangs on", x.In, x.On)
		}
		add("odd", 2, x.At, "the heading %s is %d pixels high, and the %d others of its kind are %d%s", x.At, x.Px, x.N, x.Of, why)
	}
	for _, x := range b.Short {
		add("short", 2, x.Key, "the pictures in `%s` end before their places do, in %d of %d: the largest leaves %d of %d pixels empty under it. Let each fill its place (width and height 100%%, object-fit: cover, and no aspect-ratio of the tile's own)", x.Key, x.N, x.All, x.Px, x.Of)
	}
	for _, x := range b.Stuck {
		add("stuck", 3, x.Key, "%s is meant to stay beside the words as they're read (position: sticky), and can't: the box around it (`%s`) is only as tall as it is, so %d pixels under it stay empty. Let that box fill its row (align-self: stretch)", x.At, x.On, x.By)
	}
	for _, x := range b.Ends {
		add("ends", 3, x.Key, "the words of %s stand at its %s end%s, though it's %d pixels wide: put them in its middle (justify-content: center)", x.At, x.Way, where, x.Px)
	}
	if b.NoPlay != "" {
		add("noplay", 2, "", "offers a film to play (“%s”), and nothing on the page can play one: with no film, show it as the picture it is, or leave it out", b.NoPlay)
	}
}

// menuBelow opens a phone's menu at the top of the page and again further down, as most visitors do. One that's fixed
// to the window and lies inside the bar is measured from the bar as soon as that gets a backdrop-filter, a filter or a
// transform of its own, which is what bars get once the page is scrolled: its links are off the window then, and the
// page shows through it.
func (w *pageWalk) menuBelow(ctx context.Context, h *pageHands, add addFault) error {
	var v struct {
		At    string   `json:"at"`
		N     int      `json:"n"`
		Lost  []string `json:"lost"`
		Many  int      `json:"many"`
		Above int      `json:"above"`
		Menu  string   `json:"menu"`
		By    string   `json:"by"`
		How   string   `json:"how"`
	}
	if err := h.eval(ctx, walkMenuBelowJS, &v, 20*time.Second); err != nil || v.Many == 0 {
		return err
	}
	names := make([]string, 0, 5)
	for _, l := range v.Lost {
		names = append(names, "“"+l+"”")
	}
	if n := v.Many - len(v.Lost); n > 0 {
		names = append(names, fmt.Sprintf("%d more", n))
	}
	lost := andList(names)
	how := map[bool]string{true: "above the window's top", false: "out of reach"}[v.Above == v.Many]
	say := fmt.Sprintf("on a phone its menu opens broken once the page has been scrolled: of its %d links, %s %s %s", v.N, lost, map[bool]string{true: "is", false: "are"}[v.Many == 1], how)
	if v.By != "" {
		say += fmt.Sprintf(". `%s` has a %s by then, and that makes the menu fixed inside it (`%s`) measure from the bar instead of the window: put the bar's %s on its ::before (position: absolute, inset: 0, z-index: -1), or take the menu out of the bar", v.By, v.How, v.Menu, v.How)
	}
	add("menubelow", 1, "", "%s", say)
	return nil
}

var (
	outNowRe   = regexp.MustCompile(`(?i)\b(out|available|now) (now|today|available)\b`)
	preOrderRe = regexp.MustCompile(`(?i)\bpre-?order(s|ing)?\b`)
	notItRe    = regexp.MustCompile(`(?i)\b(pre-?orders?|beta|demo|soundtrack|score|album|trailer|issue|episode|devlog|wallpapers?|tickets?|wishlist)\b`)
	toTopRe    = regexp.MustCompile(`(?i)^\W*(back |return )?(to )?(the )?top( of (the |this )?page)?\W*$`)
)

// soldTwice says when a site's first screen has its thing out now and its menu sells it ahead.
func soldTwice(all []pageWalk) (out []walkFault) {
	for _, w := range all {
		ahead := ""
		for _, n := range w.Facts.Nav {
			if preOrderRe.MatchString(n[0]) {
				ahead = n[0]
			}
		}
		if ahead == "" {
			continue
		}
		heads := 0
		for _, l := range w.Facts.Lines {
			if strings.HasPrefix(l, "#") {
				heads++
			}
			if heads > 1 { // past the first screen
				break
			}
			if len([]rune(l)) <= 90 && outNowRe.MatchString(l) && !notItRe.MatchString(l) {
				return append(out, walkFault{Page: w.Rel, Kind: "sold", At: l, Rank: 2, Say: fmt.Sprintf("its first screen says “%s”, and its menu leads to “%s”: what's out is bought, and what isn't has a date. Say one of the two everywhere", strings.TrimLeft(l, "# "), ahead)})
			}
		}
	}
	return nil
}

// walkBoxesJS measures how a page's words and pictures sit in their boxes, at the window's width now.
const walkBoxesJS = `(() => {
  const K = window.__chimeraWalk, W = innerWidth, body = document.body, out = { w: W, flush: [], boxed: [], odd: [], stuck: [], ends: [], inline: [], short: [], noplay: "" };
  scrollTo({ top: 0, behavior: "instant" }); K.layers.clear();
  const rgba = K.rgba, n = (v) => parseFloat(v) || 0, words = (e) => K.tidy(e.innerText);
  const line = (cs, s) => cs["border" + s + "Style"] !== "none" && n(cs["border" + s + "Width"]) > 0 && rgba(cs["border" + s + "Color"])[3] > .12;
  // Whether a box is seen as one from its left side on: a line there, or a ground that isn't what's behind it.
  const seen = (e) => {
    const cs = getComputedStyle(e); if (line(cs, "Left")) return true;
    const c = rgba(cs.backgroundColor); if (c[3] < .3) return false;
    const under = e.parentElement && K.behind(e.parentElement); if (!under) return c[3] > .6;
    return [0, 1, 2].reduce((s, k) => s + Math.abs(under[k] - (c[k] * c[3] + under[k] * (1 - c[3]))), 0) >= 18;
  };
  const reads = (e) => { // where each line of its own words is; none when it moves, scrolls or stays with the window
    if (![...e.childNodes].some((t) => t.nodeType === 3 && t.data.trim().length > 1) || !K.shows(e) || K.opacity(e) < .35 || !K.kept(e) || e.closest("svg,pre,code,table,nav,button,select,textarea,marquee,[aria-hidden=true],[hidden]")) return null;
    for (let p = e; p && p !== body; p = p.parentElement) { const c = getComputedStyle(p); if (/fixed|sticky/.test(c.position) || c.animationName !== "none" || p !== e && /auto|scroll/.test(c.overflowX) || c.transform !== "none" && c.transform !== "matrix(1, 0, 0, 1, 0, 0)") return null; }
    const g = document.createRange(), l = [];
    for (const t of e.childNodes) if (t.nodeType === 3 && t.data.trim()) { g.selectNodeContents(t); l.push(...[...g.getClientRects()].filter((r) => r.width > 3 && r.height > 5)); }
    return l.length ? l : null;
  };
  const flush = new Map(), boxed = new Map();
  for (const e of body.querySelectorAll("p,h1,h2,h3,h4,h5,li,dd,dt,blockquote,figcaption,span,strong,em,small,label,a,div")) {
    const l = reads(e); if (!l) continue;
    const left = Math.min(...l.map((r) => r.left)), right = Math.max(...l.map((r) => r.right)), t = words(e), cs = getComputedStyle(e);
    if (t.length < 8 || /right|end|center/.test(cs.textAlign)) continue;
    if (left < 5 && left > -4 && t.length >= 16) { const k = K.name(e); flush.set(k, { e, px: Math.max(0, Math.round(left)), n: (flush.get(k) || { n: 0 }).n + 1 }); continue; }
    for (let b = /^inline$/.test(cs.display) ? e.parentElement : e, k = 0; b && b !== body && k < 7; b = b.parentElement, k++) {
      const r = b.getBoundingClientRect(), c = getComputedStyle(b);
      if (c.display === "inline" || r.width < 160 || r.height < 44) continue;
      if (left - r.left > 40 || r.width > W - 4) break;
      if (!seen(b)) continue;
      const gap = left - r.left - n(c.borderLeftWidth);
      if (gap < 3 && gap > -3 && right <= r.right + 2) { const key = K.name(b); const h = boxed.get(key) || { b, e, n: 0, px: Math.max(0, Math.round(gap)) }; h.n++; boxed.set(key, h); }
      break;
    }
  }
  out.flush = [...flush.values()].sort((a, b) => b.n - a.n).slice(0, 1).map((x) => ({ at: K.called(x.e), key: K.name(x.e), by: [...flush.values()].reduce((s, y) => s + y.n, 0) }));
  out.boxed = [...boxed.entries()].slice(0, 3).map(([key, x]) => ({ at: K.called(x.e), on: key, px: x.px, n: x.n }));
  // Drawn inline around blocks, its ground and its padding fall apart into pieces.
  for (const e of body.querySelectorAll("span,a,em,strong,b,i,small,label,cite")) {
    const cs = getComputedStyle(e); if (cs.display !== "inline" || out.inline.length >= 3 || !K.shows(e) || e.closest("svg,[aria-hidden=true]")) continue;
    if (!(rgba(cs.backgroundColor)[3] > .1 || cs.backgroundImage !== "none" || n(cs.paddingLeft) > 3 || line(cs, "Left"))) continue;
    const kid = [...e.children].find((k) => /^(block|flex|grid|list-item|table)$/.test(getComputedStyle(k).display) && !/absolute|fixed/.test(getComputedStyle(k).position) && K.shows(k) && words(k).length > 1);
    if (kid && !out.inline.some((x) => x.key === K.name(e))) out.inline.push({ at: K.called(e), key: K.name(e), on: K.name(kid) });
  }
  // A heading much smaller than the others of its kind: a rule it hangs on names a box around it that it isn't in.
  const kinds = {};
  for (const h of body.querySelectorAll("h2,h3,h4")) if (K.shows(h) && K.opacity(h) > .2 && words(h)) { const p = h.parentElement, k = [h.tagName, h.className, p.tagName, p.className].join("|"); (kinds[k] = kinds[k] || []).push({ h, px: n(getComputedStyle(h).fontSize) }); }
  for (const l of Object.values(kinds)) {
    if (l.length < 4 || out.odd.length >= 2) continue;
    const top = Math.max(...l.map((x) => x.px)), big = l.filter((x) => x.px > .95 * top), low = l.filter((x) => x.px < .76 * top);
    if (low.length !== 1 || big.length < l.length - 1) continue;
    const plain = (e) => e.tagName.toLowerCase() + (e.classList.length ? "." + [...e.classList].slice(0, 2).join(".") : "");
    let a = low[0].h.parentElement, b = big[0].h.parentElement; // up to where the boxes around them differ
    while (a && b && a !== b && plain(a) === plain(b)) { a = a.parentElement; b = b.parentElement; }
    out.odd.push({ at: K.called(low[0].h), px: Math.round(low[0].px), of: Math.round(top), n: big.length, in: a && b && a !== b ? plain(a) : "", on: a && b && a !== b ? plain(b) : "" });
  }
  // The words of a wide button at one end of it.
  for (const b of body.querySelectorAll("a,button,[role=button]")) {
    const r = b.getBoundingClientRect(), cs = getComputedStyle(b), t = K.words(b);
    if (out.ends.length >= 3 || r.width < 150 || r.height < 26 || r.height > 92 || t.length < 2 || t.length > 28 || cs.display === "inline" || !K.shows(b) || K.opacity(b) < .3) continue;
    if (b.matches("[aria-expanded],[aria-haspopup],[role=tab],[role=option],[role=menuitem]") || b.closest("nav,aside,header,summary,[role=menu],[role=listbox],[role=tablist],[aria-hidden=true]") || b.querySelector("img,svg,picture,p,h1,h2,h3,h4,small")) continue;
    if (!/^(none|normal|"")$/.test(getComputedStyle(b, "::after").content) || !(line(cs, "Left") && line(cs, "Right")) && !(seen(b) && !line(cs, "Left"))) continue;
    // Links side by side with no button's name are cards, and their words may stand where a card's do.
    if (b.tagName === "A" && !b.matches("[role=button]") && !/\b(btn|button|cta)\b/i.test(b.className.replace(/[-_]+/g, " ")) && [...(b.parentElement || b).children].some((x) => x !== b && x.tagName === "A" && x.className === b.className)) continue;
    const q = K.textBox(b); if (!q) continue;
    const one = [...b.children].filter(K.shows).length > 1, a = q.left - r.left, z = r.right - q.right;
    if ([...body.querySelectorAll(b.tagName)].some((x) => { const o = x.getBoundingClientRect(); return x !== b && K.name(x).split(" > ").pop() === K.name(b).split(" > ").pop() && Math.abs(o.left - r.left) < 2 && Math.abs(o.width - r.width) < 2 && Math.min(Math.abs(o.top - r.bottom), Math.abs(r.top - o.bottom)) < 40; })) continue; // a list to choose from, one right under the other
    if (one || Math.max(a, z) < 2.2 * Math.max(8, Math.min(a, z)) || Math.max(a, z) - Math.min(a, z) < 48) continue;
    const key = K.name(b); if (!out.ends.some((x) => x.key === key)) out.ends.push({ at: K.called(b), key, px: Math.round(r.width), way: a < z ? "left" : "right" });
  }
  if (W >= 768) {
    // Told to stay in sight beside the words, and no room to: the box around it is only as tall as it is.
    for (const e of body.querySelectorAll("*")) {
      const cs = getComputedStyle(e); if (cs.position !== "sticky" || cs.top === "auto" || out.stuck.length >= 2 || !K.shows(e)) continue;
      const r = e.getBoundingClientRect(), p = e.parentElement, q = p.getBoundingClientRect(); if (r.height < 80 || r.width > .75 * W || q.height - r.height > 40 || e.closest("header,nav,table")) continue;
      let row = p.parentElement, far = 0; for (let k = 0; row && row !== body && k < 3; row = row.parentElement, k++) if (/grid$|flex$/.test(getComputedStyle(row).display)) { far = row.getBoundingClientRect().height; break; }
      if (far > r.height + 320 && !out.stuck.some((x) => x.key === K.name(e))) out.stuck.push({ at: K.called(e), key: K.name(e), on: K.name(p), px: Math.round(r.height), by: Math.round(far - r.height) });
    }
    // Pictures of a gallery that end before their tiles do.
    for (const g of body.querySelectorAll("*")) {
      const d = getComputedStyle(g).display; if (!/grid$|flex$/.test(d) || g.children.length < 3 || out.short.length >= 2 || !K.shows(g) || g.closest("header,nav,footer")) continue;
      const tiles = [...g.children].filter((k) => K.shows(k)), pics = tiles.filter((k) => { const i = k.matches("img") ? k : k.querySelector("img"); return i && i.getBoundingClientRect().width > 100 && words(k).length < 90; });
      if (pics.length < 3 || pics.length < .6 * tiles.length) continue;
      const gs = getComputedStyle(g), box = g.getBoundingClientRect(), rows = []; // where each row of the grid ends
      if (/grid$/.test(d)) { let y = box.top + n(gs.borderTopWidth) + n(gs.paddingTop); for (const h of gs.gridTemplateRows.split(" ").map(parseFloat)) { if (isNaN(h)) break; rows.push([y, y + h]); y += h + n(gs.rowGap); } }
      const holes = pics.map((k) => {
        const r = k.getBoundingClientRect(), cs = getComputedStyle(k); let low = r.top;
        const laid = (e) => { for (; e && e !== k; e = e.parentElement) if (/absolute|fixed/.test(getComputedStyle(e).position)) return true; return false; }; // a caption over the picture isn't under it
        for (const e of [k, ...k.querySelectorAll("*")]) { if (!K.shows(e)) continue; if (/^(IMG|VIDEO|CANVAS|svg)$/.test(e.tagName)) low = Math.max(low, Math.min(r.bottom, e.getBoundingClientRect().bottom)); else if (!laid(e)) for (const t of e.childNodes) if (t.nodeType === 3 && t.data.trim()) { const m = document.createRange(); m.selectNodeContents(t); for (const b of m.getClientRects()) low = Math.max(low, Math.min(r.bottom, b.bottom)); } }
        const last = rows.filter((y) => y[0] < r.bottom - 6 && y[1] > r.top + 6).pop(), end = Math.max(r.bottom - n(cs.paddingBottom), last && tiles.some((x) => x !== k && Math.abs(x.getBoundingClientRect().bottom - last[1]) < 4) ? last[1] : 0);
        return { k, by: end - low, h: end - r.top };
      }).filter((x) => x.by > 60 && x.by > .22 * x.h);
      if (holes.length) { const most = holes.sort((a, b) => b.by - a.by)[0]; out.short.push({ at: K.called(most.k), key: K.name(g), px: Math.round(most.by), of: Math.round(most.h), n: holes.length, all: pics.length }); }
    }
  }
  // A film to play, and nothing on the page that could show one.
  if (!document.querySelector("video,audio,iframe,canvas,embed,object")) for (const p of body.querySelectorAll("[class*=play i],[aria-label*=play i],[title*=play i]")) {
    const r = p.getBoundingClientRect(); if (r.width < 24 || r.height < 24 || !K.shows(p) || p.closest("nav,header,footer") || /display|player-?(one|two|count|s\b)|gameplay|playstation|how to play|players/i.test(p.className + " " + (p.getAttribute("aria-label") || ""))) continue;
    const box = p.closest("figure,section,article") || p.parentElement, m = /[^.!?·|]{0,40}\b(trailer|teaser|film|video|footage)\b[^.!?·|]{0,30}/i.exec(words(box));
    if (m && box.querySelector("img")) { out.noplay = K.tidy(m[0]).slice(0, 60); break; }
  }
  return JSON.stringify(out);
})()`

// walkMenuBelowJS finds the button that brings out a phone's menu, and opens it at the top of the page and again
// further down: which of the links it showed at the top can't be pressed there, and what the menu is measured from.
const walkMenuBelowJS = `(async () => {
  const K = window.__chimeraWalk, root = document.documentElement, all = [...document.querySelectorAll("a[href]")];
  const free = (a) => { const r = a.getBoundingClientRect(), x = r.left + r.width / 2, y = r.top + r.height / 2; return K.shows(a) && K.opacity(a) > .3 && x > 0 && x < innerWidth && y > 0 && y < innerHeight && K.free(a, document.elementFromPoint(x, y)); };
  const rest = async (count) => { let was = -1; for (let k = 0; k < 9; k++) { await K.wait(140); const now = count(); if (now === was && k > 2) return; was = now; } }; // until it's come to rest
  const tall = () => Math.max(root.scrollHeight, document.body.scrollHeight);
  const opens = (b) => b.hasAttribute("aria-expanded") || b.hasAttribute("aria-controls") || /menu|nav|burger|toggle/i.test(K.name(b) + " " + (b.getAttribute("aria-label") || "") + " " + K.words(b));
  scrollTo({ top: 0, behavior: "instant" }); await K.wait(200);
  for (const b of [...document.querySelectorAll("button,[role=button],summary,label[for]")].filter((b) => { const r = b.getBoundingClientRect(); return K.shows(b) && K.opacity(b) > .1 && r.top >= 0 && r.bottom < 220 && r.width > 8 && opens(b); }).slice(0, 4)) {
    const before = new Set(all.filter(free));
    b.click(); await rest(() => all.filter(free).length);
    const shown = all.filter((a) => !before.has(a) && free(a));
    if (shown.length < 2) { b.click(); await K.wait(300); continue; }
    b.click(); await rest(() => all.filter(free).length);
    if (shown.filter(free).length > shown.length / 2) for (const t of ["keydown", "keyup"]) document.dispatchEvent(new KeyboardEvent(t, { key: "Escape", code: "Escape", keyCode: 27, bubbles: true }));
    if (tall() < innerHeight * 2) return "{}";
    for (let k = 1; k <= 4; k++) { scrollTo({ top: innerHeight * .35 * k, behavior: "instant" }); await K.wait(90); } // as a reader does, so what follows the page's scrolling has
    await K.wait(500);
    const here = () => { const r = b.getBoundingClientRect(); return K.shows(b) && r.bottom > 4 && r.top < innerHeight - 4 && r.top > -4; };
    if (!here()) { scrollBy({ top: -160, behavior: "instant" }); await K.wait(600); } // a bar that goes as the page goes down comes back as it goes up
    if (!here()) return "{}";
    b.click(); await rest(() => all.filter(free).length);
    const lost = shown.filter((a) => !free(a));
    if (!lost.length) return JSON.stringify({ at: K.called(b), n: shown.length });
    // What holds a menu that's fixed to the window, and has since become what it's measured from.
    let menu = null; for (let e = lost[0]; e && e !== document.body && !menu; e = e.parentElement) if (getComputedStyle(e).position === "fixed") menu = e;
    let by = "", how = "";
    for (let e = menu && menu.parentElement; e && e !== root && !by; e = e.parentElement) { const c = getComputedStyle(e); for (const [k, v] of [["backdrop-filter", c.backdropFilter], ["filter", c.filter], ["transform", c.transform], ["perspective", c.perspective], ["translate", c.translate], ["scale", c.scale]]) if (v && v !== "none") { by = K.name(e); how = k; break; } }
    const above = lost.filter((a) => a.getBoundingClientRect().bottom <= 4 || a.getBoundingClientRect().top + a.getBoundingClientRect().height / 2 <= 0).length;
    return JSON.stringify({ at: K.called(b), n: shown.length, lost: lost.map((a) => K.words(a).slice(0, 24)).slice(0, 4), many: lost.length, above, menu: menu ? K.name(menu) : "", by, how });
  }
  return "{}";
})()`
