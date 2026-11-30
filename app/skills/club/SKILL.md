---
name: club
description: "Loud cobalt with a white grid, huge capitals, sticker shapes, scalloped edges and tilted coloured cards. The Club look for playful pages, apps and games, given only when called with /club."
metadata:
  style: "true"
  title: Club
  about: "Loud cobalt with a grid, huge round capitals, hand-drawn stickers, scalloped edges and tilted pink, lilac, orange and lime cards. After a creative club site."
  colors: "#4a6fe0, #ee5f9e, #d9f86a"
  from: round-3/club
---

# Club

Loud cobalt with a grid, huge round capitals, hand-drawn stickers, scalloped edges and tilted pink, lilac, orange and lime cards. After a creative club site.

## Its CSS
```css
:root { --blue: #4a6fe0; --deep: #2f4fc4; --pink: #ee5f9e; --orange: #f0603a; --lilac: #b6a0f6; --lime: #d9f86a; --ink: #151515; --white: #ffffff; }
body { color: var(--ink); background: var(--blue); font: 15px/1.5 Poppins, Inter, "Helvetica Neue", sans-serif; }
.loud { font-family: Montserrat, Poppins, sans-serif; font-weight: 900; text-transform: uppercase; line-height: .93; letter-spacing: -.02em; }
.blue { background-color: var(--blue); color: #fff; background-image: linear-gradient(rgba(255,255,255,.16) 1px, transparent 1px), linear-gradient(90deg, rgba(255,255,255,.16) 1px, transparent 1px); background-size: 56px 56px; }
.pill { height: 40px; padding: 0 22px; border: 0; border-radius: 999px; font: 900 13px/1 Montserrat, sans-serif; text-transform: uppercase; }
.ticket { border-radius: 16px; padding: 14px; }  /* pink, lilac, orange, lime; each rotated a few degrees */
```

## Signature moves
- Big flat colour blocks one after another: cobalt grid, lime, orange, ink footer.
- Headlines enormous and centred (110 px), with SVG stickers (bolt, burst, flower, asterisk) and a squiggle around them.
- Pill buttons and pill menu items (outlined, the current one filled).
- Cards tilted a few degrees, numbered in small white pills; scalloped edges between sections.
- Playful, short words. Figures huge, labels small under them.

## Using it
- A website: keep the sample page's sections and their order, with your own words, figures and pictures.
- An app, dashboard, tool or game: keep the colours, type, menu bar, buttons and panels; lay it out as the thing needs. Don't copy the sample's sections just to fill space.
- Pictures: `div.ph` slots are drawn in CSS. With a real picture use `<img class="ph" src="…" alt="…">` (the same class keeps its size and crop). Only use files that exist: attached ones or those in the chat's folder.
- Write your own name, words and numbers. Never keep the sample's company or figures.
- Fonts are installed ones with fallbacks: no web-font links unless the person asks.

## Verification
`tests/club.test.js`, run in a hidden Chrome as a chat shows pages: its colours as tokens, its parts, every picture slot with a size, and nothing sticking out sideways at phone width. Made from the style lab's page (club, round 3) by `styles/make_style_skills.py`.
