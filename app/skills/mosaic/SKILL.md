---
name: mosaic
description: "A periwinkle square grid with photographs set into it and a tall italic serif, then white and periwinkle sections. The Mosaic look for studios, portfolios and shops, given only when called with /mosaic."
metadata:
  style: "true"
  title: Mosaic
  about: "A periwinkle mosaic of squares with photographs set into it, a tall narrow italic serif, small white tabs, then white work grids and lists. After a design studio site."
  colors: "#b6b8f7, #4f52c9, #15151c"
  from: round-3/mosaic
---

# Mosaic

A periwinkle mosaic of squares with photographs set into it, a tall narrow italic serif, small white tabs, then white work grids and lists. After a design studio site.

## Its CSS
```css
:root { --peri: #b6b8f7; --peri-2: #9a9ef0; --deep: #4f52c9; --pale: #dfe0fb; --ink: #15151c; --white: #ffffff; --grey: #55556a; }
body { background: var(--peri); color: var(--ink); font: 14px/1.55 Inter, "Helvetica Neue", sans-serif; }
.serif { font-family: "Bodoni Moda", "Bodoni 72", Didot, serif; font-style: italic; font-weight: 400; letter-spacing: -.035em; line-height: .95; }
.title h1 { font-size: clamp(40px, 9.6vw, 128px); transform: scaleX(.72); white-space: nowrap; }  /* tall and narrow */
.btn { height: 44px; padding: 0 22px; border: 0; border-radius: 2px; background: var(--ink); color: #fff; font: 500 13px/1 Inter, sans-serif; }
.tab { padding: 6px 14px; background: #fff; border-radius: 2px; }
.shots { display: grid; grid-template-columns: repeat(4, 1fr); gap: 14px; }  /* every other card lower */
```

## Signature moves
- The first screen is a grid of squares in shades of periwinkle, a few holding photographs.
- One tall italic serif title (squeezed with `scaleX`), its second word in `--deep`.
- Small rectangular white tabs and labels, almost square corners (2 px).
- Work in a grid of square pictures, every other one dropped 40 px; services as a ruled list with numbers.
- Big serif figures in a white strip; a dark closing block with one white button.

## Using it
- A website: keep the sample page's sections and their order, with your own words, figures and pictures.
- An app, dashboard, tool or game: keep the colours, type, menu bar, buttons and panels; lay it out as the thing needs. Don't copy the sample's sections just to fill space.
- Pictures: `div.ph` slots are drawn in CSS. With a real picture use `<img class="ph" src="…" alt="…">` (the same class keeps its size and crop). Only use files that exist: attached ones or those in the chat's folder.
- Write your own name, words and numbers. Never keep the sample's company or figures.
- Fonts are installed ones with fallbacks: no web-font links unless the person asks.

## Verification
`tests/mosaic.test.js`, run in a hidden Chrome as a chat shows pages: its colours as tokens, its parts, every picture slot with a size, and nothing sticking out sideways at phone width. Made from the style lab's page (mosaic, round 3) by `styles/make_style_skills.py`.
