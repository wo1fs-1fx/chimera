---
name: signal
description: "Black and white photography with one signal red, huge condensed italic headlines beside tiny mono labels and a dense grid of figures. The Signal look for pages, apps and game menus, given only when called with /signal."
metadata:
  style: "true"
  title: Signal
  about: "Black-and-white field photography, one signal red, huge condensed italic headlines next to tiny mono labels, square corners and a dense grid of figures. After a drone fleet dashboard."
  colors: "#0d0e0f, #e8e8e4, #d83226"
  from: round-3/signal
---

# Signal

Black-and-white field photography, one signal red, huge condensed italic headlines next to tiny mono labels, square corners and a dense grid of figures. After a drone fleet dashboard.

## Its CSS
```css
:root { --ink: #0d0e0f; --panel: #161719; --panel-2: #1e2023; --line: #2d2f33; --bone: #e8e8e4; --grey: #9a9a95; --red: #d83226; }
body { background: var(--ink); color: var(--bone); font: 14px/1.5 Inter, "Helvetica Neue", Arial, sans-serif; letter-spacing: -.005em; }
.mono { font: 500 10.5px/1.4 "IBM Plex Mono", ui-monospace, Menlo, monospace; text-transform: uppercase; letter-spacing: .06em; }
.cond { font-family: "Barlow Condensed", "Arial Narrow", sans-serif; font-style: italic; font-weight: 600; text-transform: uppercase; line-height: .9; }
.big { font: 500 54px/1 Inter, sans-serif; letter-spacing: -.045em; }  /* figures, with a small grey unit */
.tile { background: var(--panel); padding: 18px; }  /* in a grid with 6px gaps */
.btn-red { background: var(--red); color: #fff; border: 0; height: 42px; padding: 0 18px; font: 600 12.5px/1 Inter, sans-serif; }
```

## Signature moves
- One red, only for what matters: the main button, one filled tile, a banner, alerts, the gauge.
- Square corners, no shadows, 6 px gaps between panels; tiny square markers at corners and row ends.
- A segmented menu bar (current item bone on ink) with a status box and a red square.
- Mono labels above big figures; a translucent readout list over pictures (`backdrop-filter: blur(6px)`).
- After the dark blocks, a light bone section of numbered or icon rows split by thin rules.

## Using it
- A website: keep the sample page's sections and their order, with your own words, figures and pictures.
- An app, dashboard, tool or game: keep the colours, type, menu bar, buttons and panels; lay it out as the thing needs. Don't copy the sample's sections just to fill space.
- Pictures: `div.ph` slots are drawn in CSS. With a real picture use `<img class="ph" src="…" alt="…">` (the same class keeps its size and crop). Only use files that exist: attached ones or those in the chat's folder.
- Write your own name, words and numbers. Never keep the sample's company or figures.
- Fonts are installed ones with fallbacks: no web-font links unless the person asks.

## Verification
`tests/signal.test.js`, run in a hidden Chrome as a chat shows pages: its colours as tokens, its parts, every picture slot with a size, and nothing sticking out sideways at phone width. Made from the style lab's page (signal, round 3) by `styles/make_style_skills.py`.
