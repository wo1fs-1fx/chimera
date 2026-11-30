---
name: acid
description: "Acid lime on bone white and navy, wide capitals, frosted glass circles over pictures and small mono labels, rounded cards. The Acid look for pages, apps and game menus, given only when called with /acid."
metadata:
  style: "true"
  title: Acid
  about: "Bone white, acid lime and deep navy; wide capital headlines, small mono labels, rounded white cards and frosted glass circles over a picture. After a climbing and padel app."
  colors: "#e5e5e0, #d6ff3d, #142a66"
  from: round-3/acid
---

# Acid

Bone white, acid lime and deep navy; wide capital headlines, small mono labels, rounded white cards and frosted glass circles over a picture. After a climbing and padel app.

## Its CSS
```css
:root { --bone: #e5e5e0; --card: #f8f8f5; --ink: #0f1010; --navy: #142a66; --navy-2: #0c1d4d; --lime: #d6ff3d; --grey: #5e5f5b; --rule: #c9c9c3; }
body { background: var(--bone); color: var(--ink); font: 14px/1.5 Inter, "Helvetica Neue", Arial, sans-serif; }
.wide { font-family: Unbounded, "Avenir Next", sans-serif; text-transform: uppercase; letter-spacing: -.02em; line-height: 1; }
.mono { font: 500 10.5px/1.55 "IBM Plex Mono", ui-monospace, Menlo, monospace; text-transform: uppercase; letter-spacing: .04em; }
.mod { background: var(--card); border-radius: 14px; padding: 16px 18px; }  /* 8px gaps; one card lime */
.btn { height: 44px; padding: 0 20px; border: 0; border-radius: 10px; background: var(--ink); color: #fff; font: 600 11.5px/1 Unbounded, sans-serif; text-transform: uppercase; }
.btn.lime { background: var(--lime); color: var(--ink); }
```

## Signature moves
- Lime is the accent: one card, one button, chips, bars. Ink text on it, never white.
- Rounded cards (14 px) 8 px apart, on bone; a deep navy section with a white board of cards.
- Huge `.wide` headlines (80 px) stacked in two or three lines; mono for everything small.
- Over a picture: soft lime blur blobs and overlapping frosted circles holding big numbers (`backdrop-filter: blur(16px)`).
- Cards list facts as two-column `dl`s with the button pinned to the bottom; a radar chart in lime.

## Using it
- A website: keep the sample page's sections and their order, with your own words, figures and pictures.
- An app, dashboard, tool or game: keep the colours, type, menu bar, buttons and panels; lay it out as the thing needs. Don't copy the sample's sections just to fill space.
- Pictures: `div.ph` slots are drawn in CSS. With a real picture use `<img class="ph" src="…" alt="…">` (the same class keeps its size and crop). Only use files that exist: attached ones or those in the chat's folder.
- Write your own name, words and numbers. Never keep the sample's company or figures.
- Fonts are installed ones with fallbacks: no web-font links unless the person asks.

## Verification
`tests/acid.test.js`, run in a hidden Chrome as a chat shows pages: its colours as tokens, its parts, every picture slot with a size, and nothing sticking out sideways at phone width. Made from the style lab's page (acid, round 3) by `styles/make_style_skills.py`.
