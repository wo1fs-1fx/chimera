---
name: blueprint
description: "Black with huge mono numerals, a line drawing, tiny technical lists, circled tags and hairline rules. The Blueprint look for portfolios, technical pages and tools, given only when called with /blueprint."
metadata:
  style: "true"
  title: Blueprint
  about: "Black and white like a drawing sheet: a huge mono project number, a line drawing, tiny technical lists, circled letter tags, hairline rules. After an architecture portfolio."
  colors: "#060606, #f2f2ef, #8d8d88"
  from: round-3/blueprint
---

# Blueprint

Black and white like a drawing sheet: a huge mono project number, a line drawing, tiny technical lists, circled letter tags, hairline rules. After an architecture portfolio.

## Its CSS
```css
:root { --black: #060606; --white: #f2f2ef; --grey: #8d8d88; --line: #262625; }
body { background: var(--black); color: var(--white); font: 12px/1.45 Inter, "Helvetica Neue", sans-serif; }
.mono { font-family: "IBM Plex Mono", "B612 Mono", ui-monospace, monospace; }
.num { font: 500 118px/1 "IBM Plex Mono", monospace; letter-spacing: -.02em; }
.tags i { display: grid; place-items: center; width: 20px; height: 20px; border: 1px solid var(--white); border-radius: 50%; font: 500 8.5px/1 Inter, sans-serif; font-style: normal; }
.row { display: grid; grid-template-columns: 64px 1.6fr 1fr 1fr 60px; padding: 13px 0; border-top: 1px solid var(--line); }
.go { padding: 10px 16px 10px 22px; border-radius: 999px; background: var(--white); color: #000; border: 0; font-weight: 600; }
```

## Signature moves
- No colour at all; white lines and type on black; pictures small and set to one side.
- A two-row header of small links between hairlines, with tiny pill toggles.
- One huge mono numeral leads the page; specifications as a short right-aligned list.
- A line drawing in SVG (`stroke="currentColor"`, thin strokes) as the main picture, with a scale bar.
- Index rows: number, name, place, year, circled tags; one solid white pill button.

## Using it
- A website: keep the sample page's sections and their order, with your own words, figures and pictures.
- An app, dashboard, tool or game: keep the colours, type, menu bar, buttons and panels; lay it out as the thing needs. Don't copy the sample's sections just to fill space.
- Pictures: `div.ph` slots are drawn in CSS. With a real picture use `<img class="ph" src="…" alt="…">` (the same class keeps its size and crop). Only use files that exist: attached ones or those in the chat's folder.
- Write your own name, words and numbers. Never keep the sample's company or figures.
- Fonts are installed ones with fallbacks: no web-font links unless the person asks.

## Verification
`tests/blueprint.test.js`, run in a hidden Chrome as a chat shows pages: its colours as tokens, its parts, every picture slot with a size, and nothing sticking out sideways at phone width. Made from the style lab's page (blueprint, round 3) by `styles/make_style_skills.py`.
