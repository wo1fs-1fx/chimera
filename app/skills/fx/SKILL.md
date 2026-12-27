---
name: fx
description: Film looks, colour grading and retro filters for any canvas. One line of code puts them on a game, a 3D scene, a picture or a video, live, drawn on the graphics chip, with a small panel of sliders for the person.
metadata:
  adds: "true"
  beside: fx.js, looks.js
  yours: looks.js
  with_games: "true"
  keywords: old film, old movie, noir look, comic book look, visual fx, screen fx, camera fx, colour grade, color grade, colour grading, color grading, colour grader, color grader, colour correction, color correction, colour filter, color filter, filter slider, picture filter, photo filter, video filter, image filter, retro filter, vintage filter, screen filter, noir filter, comic filter, film look, cinematic look, movie look, film grain, lut, cube lut, vhs, vhs look, crt, crt effect, crt filter, crt shader, scanline, old tv look, dither, dithering, dithered, game boy look, game boy style, gameboy look, pico-8 look, halftone, ascii art filter, ascii filter, ascii effect, ascii look, ascii style, ascii shader, letters effect, terminal look, comic ink, post processing, post-processing, postprocessing, post effect, screen effect, picture effect, chromatic aberration, vignette
---

# Effects over a page's picture

`looks.js` and `fx.js` lie beside the page. fx.js takes what the page's canvas shows (2D, WebGL, WebGPU, three.js; also an img or a video) and draws it once more with a look, right above it, in every frame. The page's own code, clicks and keys stay as they are.

## What to write
Right before `</body>`, after the page's own scripts, these three lines and nothing else:

```html
<script src="looks.js"></script>
<script src="fx.js"></script>
<script>fx({ look: "Film" });</script>
```

- **On a page that's there already** add only these lines, as a small change right before `</body>`. Don't write the page out again, and don't touch its drawing.
- For a new page, build that first, with its own canvas, then add the lines. If a game's or a scene's skill came with this one, start from its template; `templates/fx.html` only shows the lines on a small scene.
- It finds the page's biggest canvas by itself, also one that a module makes later. Another one: `fx("#game", { look: "Noir" })`, `fx("img", { look: "Print" })`.
- In the chat the person has all looks and sliders in the tab **Effects** right over the page: **tell them about it** in your reply. Opened by itself, the page has them in a panel, behind a small button in its upper right corner. `panel: "open"` shows that at once, `panel: "bottom left"` puts it elsewhere, `panel: false` leaves it out.
- `<script id="page-look">` in a page is the look the person set there by hand. It counts last: change that line if they ask for another look, and leave it otherwise.

## Looks
`Film`, `Noir`, `Warm evening`, `Cold night`, `Dream`, `VHS`, `Old TV`, `Game Boy`, `PICO-8`, `Blueprint`, `Print`, `1-bit`, `Lines`, `Amber`, `Red`, `Heat`, `ASCII`, `Terminal`, `Typewriter`, `Zeros and ones`, `Stars`, `Comic ink`. Pick the one that was asked for, then change a number or two: `fx({ look: "VHS", grain: 0.4 })`.

A look of your own, which the panel then lists too:
`fx({ looks: { "Desert noon": { exposure: 0.2, warmth: 0.5, fade: 0.2, shadows: "#40243a", highlights: "#ffd08a", tone: 0.3 } }, look: "Desert noon" })`

## Numbers
All do nothing at 0. Leave out what isn't needed; two to six make a look.
- `strength` 0 to 1: how much of the whole look (1).
- -1 to 1: `contrast`, `saturation` (-1 is black and white), `warmth` (blue to orange), `tint` (green to magenta). `exposure` -2 to 2, in stops.
- 0 to 1: `fade` (greyish blacks), `glow` (light shines out), `soft` (soft focus), `fringe` (coloured edges), `vignette`, `grain`, `scanlines`, `curve` (a tube's bent screen), `tape` (a worn video tape).
- `tone` 0 to 1 colours the dark with `shadows` and the light with `highlights`, two CSS colours; from 0.5 on only those two are left.
- `pixels` 0 to 24: size of the squares. `bands` 0 to 12: that many flat steps of brightness.
- `dither` 0 to 1 with `palette`: "1bit", "gameboy", "pocket", "amber", "green-crt", "blueprint", "sepia", "noir", "noir-red", "paper", "thermal", "sunset", "vapor", "cga", "pico8", or a list of colours; `pattern`: "bayer", "fine", "noise", "lines".
- `halftone` 0 to 1 (black dots), `print` 0 to 1 (four inks), both with `dotSize` 3 to 20.
- `letters` 0 to 1 (ASCII art: the picture written in signs), with `letterSize` 5 to 32 px, `letterEdges` 0 to 1 (strokes along edges), `signs`: "classic", "blocks", "binary", "hex", "dots", "lines", "stars", "maths" or your own such as " .:-=+*#%@"; `letterColor`: "own" (the picture's colours) or one colour; `ground`: the colour behind them, dark or like paper.
- `outline` 0 to 1 (ink lines on edges) with `outlineColor`.
- `lut: "my-look.cube"`: a colour table beside the page, with `lutStrength` 0 to 1. For every page, the person loads it in the panel, presses Copy and pastes that into looks.js.

## While the page runs
Called again, `fx` changes the same picture, and only what you give it: `fx({ saturation: -0.6, vignette: 0.6 })` when a life is lost, `fx({ look: "Noir" })`, `fx({ look: "none" })`. For a slow change, a little more in each frame. What `fx(...)` returns has `values()`, `off()`, `on()` and `remove()`; `fx().draw().toBlob(...)` saves the picture with its look (the page's own canvas hasn't got it).

## Pitfalls
- `fx` is there once the three lines have run: call it in functions that run later (a hit, a new level), not at the top of the page's own script.
- If the page's own code calls something `fx` already, give that another name.
- Wherever the page goes, `looks.js` and `fx.js` go with it.
- A 2D canvas that draws picture files: `if (location.protocol !== "file:") img.crossOrigin = "anonymous";` before each `src`, or the browser won't let it be read and the page shows as it is.
- No second effect for the same thing: no composer, bloom, CSS `filter` or scanline layer of your own beside it.
- Words and buttons laid over the canvas in HTML stay clean and readable. Words drawn on the canvas get the look too: from `pixels` 4 or `dotSize` 8 on small ones are lost.
- `curve` moves the corners a little: leave it out where a mouse has to hit things near them.
- fx.js stays as it is. The person's own looks go into looks.js.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages, by `tests/fx.test.js`: numbers, looks, colour tables, all kinds of canvases, the panel.
