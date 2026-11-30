---
name: race
description: "A dark red studio stage with a product in the middle and outlined glass pills around it, then a dusk-to-coral gradient with grain and a tech typeface. The Race look, given only when called with /race."
metadata:
  style: "true"
  title: Race
  about: "A black and red studio stage with the product centred, outlined glass pills around it, a dusk-to-coral gradient with film grain, a squared tech typeface. After car and racing sites."
  colors: "#0c0203, #e0331f, #6a3069"
  from: round-3/race
---

# Race

A black and red studio stage with the product centred, outlined glass pills around it, a dusk-to-coral gradient with film grain, a squared tech typeface. After car and racing sites.

## Its CSS
```css
:root { --black: #0c0203; --red: #e0331f; --deep: #2a0507; --white: #f6f1f0; --grey: #b9a5a3; }
body { background: var(--black); color: var(--white); font: 14px/1.55 Inter, "Helvetica Neue", sans-serif; }
.tech { font-family: Aldrich, Electrolize, Inter, sans-serif; }  /* headlines, figures, table heads */
.btn { height: 40px; padding: 0 22px; border-radius: 999px; border: 1px solid rgba(255,255,255,.35); background: rgba(255,255,255,.03); color: var(--white); }
.btn.fill { border-color: var(--red); background: var(--red); }
.pill { padding: 18px 22px; border-radius: 34px; background: linear-gradient(135deg, rgba(255,255,255,.07), rgba(255,255,255,.015)); border: 1px solid rgba(255,255,255,.16); backdrop-filter: blur(10px); }
.dusk { background: linear-gradient(180deg, #121016 0%, #2b1a3c 28%, #6a3069 58%, #b8456f 80%, #ef5e68 100%); }
```

## Signature moves
- The thing itself centre stage on black-red, its title above; nothing boxed around it.
- Outlined glass pills (rounded 34 px) placed around the centre, each with a bold first line.
- Red only for the main action, the best figure and progress bars.
- A tall dusk gradient band with grain and a few lines of large tech type.
- Tables with hairlines, right-aligned times, the best row in red; dial cards with a gradient progress bar.

## Using it
- A website: keep the sample page's sections and their order, with your own words, figures and pictures.
- An app, dashboard, tool or game: keep the colours, type, menu bar, buttons and panels; lay it out as the thing needs. Don't copy the sample's sections just to fill space.
- Pictures: `div.ph` slots are drawn in CSS. With a real picture use `<img class="ph" src="…" alt="…">` (the same class keeps its size and crop). Only use files that exist: attached ones or those in the chat's folder.
- Write your own name, words and numbers. Never keep the sample's company or figures.
- Fonts are installed ones with fallbacks: no web-font links unless the person asks.

## Verification
`tests/race.test.js`, run in a hidden Chrome as a chat shows pages: its colours as tokens, its parts, every picture slot with a size, and nothing sticking out sideways at phone width. Made from the style lab's page (race, round 3) by `styles/make_style_skills.py`.
