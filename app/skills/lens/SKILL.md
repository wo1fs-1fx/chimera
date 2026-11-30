---
name: lens
description: "A dark close-up photograph under a fine white grid with tiny capitals in its corners and a huge wordmark, then quiet black and off-white editorial pages. The Lens look, given only when called with /lens."
metadata:
  style: "true"
  title: Lens
  about: "A full-screen macro photograph under a hairline grid with tiny caps in the corners and a giant wordmark, then calm black and paper-white editorial sections with a serif accent. After an eye clinic site."
  colors: "#0a0a0a, #ecebe6, #b08a4c"
  from: round-3/lens
---

# Lens

A full-screen macro photograph under a hairline grid with tiny caps in the corners and a giant wordmark, then calm black and paper-white editorial sections with a serif accent. After an eye clinic site.

## Its CSS
```css
:root { --black: #0a0a0a; --paper: #ecebe6; --ink: #141413; --grey: #8b8a85; --line: rgba(255,255,255,.22); --line-dark: #d2d0c8; }
body { background: var(--black); color: #f2f1ec; font: 13px/1.45 "Helvetica Neue", Inter, Arial, sans-serif; }
.caps { font-size: 10.5px; line-height: 1.35; text-transform: uppercase; letter-spacing: .015em; font-weight: 500; }
.serif { font-family: "Libre Caslon Text", "Big Caslon", Georgia, serif; }
h2 { font-size: 52px; font-weight: 400; letter-spacing: -.045em; line-height: 1.02; }  /* large, light, tight */
.cell { border-right: 1px solid var(--line); border-bottom: 1px solid var(--line); padding: 16px; }  /* the 3 x 3 grid over the hero */
.paper { background: var(--paper); color: var(--ink); }
```

## Signature moves
- One warm photograph fills the first screen, darkened toward the edges, with film grain.
- A 3 x 3 hairline grid over it; tiny `.caps` in the cells' corners; one enormous centred wordmark.
- No colour accents: black, off-white, warm greys from the photograph.
- Large regular-weight headlines with very tight tracking, lines offset left and right.
- Off-paper sections in columns split by hairlines; prices in small type; one column can be a photograph.

## Using it
- A website: keep the sample page's sections and their order, with your own words, figures and pictures.
- An app, dashboard, tool or game: keep the colours, type, menu bar, buttons and panels; lay it out as the thing needs. Don't copy the sample's sections just to fill space.
- Pictures: `div.ph` slots are drawn in CSS. With a real picture use `<img class="ph" src="…" alt="…">` (the same class keeps its size and crop). Only use files that exist: attached ones or those in the chat's folder.
- Write your own name, words and numbers. Never keep the sample's company or figures.
- Fonts are installed ones with fallbacks: no web-font links unless the person asks.

## Verification
`tests/lens.test.js`, run in a hidden Chrome as a chat shows pages: its colours as tokens, its parts, every picture slot with a size, and nothing sticking out sideways at phone width. Made from the style lab's page (lens, round 3) by `styles/make_style_skills.py`.
