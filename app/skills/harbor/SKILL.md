---
name: harbor
description: "Deep navy fading to teal with floating glass cards and a phone screen, then crisp white sections with soft cards. The Harbor look for pages and apps, given only when called with /harbor."
metadata:
  style: "true"
  title: Harbor
  about: "Deep navy fading to teal, a floating glass menu bar and glass cards around a phone mock-up, then crisp white sections with soft cards. After a trading and tracking site."
  colors: "#0a1838, #1f7f8f, #8ee0dd"
  from: round-3/harbor
---

# Harbor

Deep navy fading to teal, a floating glass menu bar and glass cards around a phone mock-up, then crisp white sections with soft cards. After a trading and tracking site.

## Its CSS
```css
:root { --navy: #0a1838; --navy-2: #122a5c; --teal: #1f7f8f; --aqua: #8ee0dd; --mist: #e8eef6; --ink: #0d1530; --muted: #56607a; --white: #ffffff; --up: #3dd69a; }
body { color: var(--ink); background: #fff; font: 14px/1.55 "Work Sans", Inter, "Helvetica Neue", sans-serif; }
h1, h2, h3 { line-height: 1.12; letter-spacing: -.02em; }
.top { color: #fff; background: radial-gradient(70% 90% at 0% 55%, rgba(43,167,176,.75), transparent 60%), linear-gradient(180deg, var(--navy) 0%, #142d61 55%, #3a5a8c 78%, #fff 100%); }
.float { border-radius: 14px; border: 1px solid rgba(255,255,255,.18); background: rgba(190,210,255,.10); backdrop-filter: blur(14px); color: #fff; }
.card { padding: 20px; border-radius: 14px; background: linear-gradient(180deg, #f7f9fd, #eef3fa); border: 1px solid #e3e9f4; }
.btn { height: 40px; padding: 0 18px; border-radius: 8px; border: 1px solid transparent; font: 600 13px/1 "Work Sans", sans-serif; }
```

## Signature moves
- The hero is a gradient sky (navy to teal to white) with the product shown as a phone or panel.
- Glass: the menu bar and small floating cards, each with one fact and a coloured dot.
- Green (`--up`) only for good news; charts as thin lines with a faint fill.
- Big left-aligned headline, a row of three figures, a white button and a ghost button.
- Then white: soft gradient cards with icon squares, a dark chart panel, three pastel gradient cards.

## Using it
- A website: keep the sample page's sections and their order, with your own words, figures and pictures.
- An app, dashboard, tool or game: keep the colours, type, menu bar, buttons and panels; lay it out as the thing needs. Don't copy the sample's sections just to fill space.
- Pictures: `div.ph` slots are drawn in CSS. With a real picture use `<img class="ph" src="…" alt="…">` (the same class keeps its size and crop). Only use files that exist: attached ones or those in the chat's folder.
- Write your own name, words and numbers. Never keep the sample's company or figures.
- Fonts are installed ones with fallbacks: no web-font links unless the person asks.

## Verification
`tests/harbor.test.js`, run in a hidden Chrome as a chat shows pages: its colours as tokens, its parts, every picture slot with a size, and nothing sticking out sideways at phone width. Made from the style lab's page (harbor, round 3) by `styles/make_style_skills.py`.
