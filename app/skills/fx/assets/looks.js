// looks.js: the looks of fx.js, each a name and a few numbers. Add your own here, by hand:
//
//   1. Copy a block, for instance the one called "Film", and paste it below the others.
//   2. Give it a name of its own in the quotes, and change the numbers. What you leave out stays off.
//   3. Keep the comma after each block's closing }, save, and load the page again: it's in the panel's list.
//
// Or move the panel's sliders until it looks right and press Copy: that gives you such a block, ready to paste here.
// A .cube file goes the same way: "Load a .cube file" in the panel (under Light and colour), Copy, paste. The whole table is in
// the block then, as one long line of letters, so no page needs the file. lutStrength, 0 to 1, is how much of it shows.
// For every page from now on, change this file in Chimera itself: Library, Skills, fx, assets/looks.js. The one beside a page
// counts for that page alone.
//
// The names of the numbers and how far each goes stand in fx.js, under NUMBERS.
window.fxLooks = {
  "Film": {
    contrast: 0.2, saturation: -0.06, warmth: 0.07, fade: 0.2,
    shadows: "#12303a", highlights: "#ffdcae", tone: 0.22,
    glow: 0.14, vignette: 0.28, grain: 0.22,
  },
  "Noir": {
    exposure: 0.22, contrast: 0.42, saturation: -1,
    glow: 0.12, vignette: 0.45, grain: 0.3,
  },
  "Warm evening": {
    exposure: 0.08, contrast: 0.14, saturation: 0.08, warmth: 0.42,
    shadows: "#3a1f3f", highlights: "#ffc27a", tone: 0.26,
    glow: 0.28, vignette: 0.24,
  },
  "Cold night": {
    exposure: -0.2, contrast: 0.2, saturation: -0.28, warmth: -0.5,
    shadows: "#0a1a3c", highlights: "#cfe6ff", tone: 0.32,
    glow: 0.24, vignette: 0.38, grain: 0.08,
  },
  "Dream": {
    exposure: 0.12, contrast: -0.12, saturation: 0.1, warmth: 0.12, fade: 0.2,
    shadows: "#4a3a6a", highlights: "#ffe3ea", tone: 0.24,
    glow: 0.4, soft: 0.6,
  },
  "VHS": {
    contrast: 0.12, saturation: 0.16, fade: 0.3,
    tape: 0.7, fringe: 0.12, scanlines: 0.22, grain: 0.2, vignette: 0.2,
  },
  "Old TV": {
    exposure: 0.24, contrast: 0.2, saturation: 0.18,
    glow: 0.26, scanlines: 0.75, curve: 0.45, fringe: 0.14, vignette: 0.3, tape: 0.1,
  },
  "Game Boy": { contrast: 0.35, pixels: 3, dither: 1, palette: "gameboy" },
  "PICO-8": { contrast: 0.12, saturation: 0.15, pixels: 3, dither: 1, palette: "pico8" },
  "Blueprint": { exposure: -0.6, contrast: 0.1, outline: 1, outlineColor: "#eaf4fc", dither: 1, palette: "blueprint" },
  "Print": { contrast: 0.1, saturation: 0.1, print: 1, dotSize: 6 },
  "1-bit": { exposure: 0.3, contrast: 0.2, pixels: 2, dither: 1, palette: "1bit" },
  "Lines": { contrast: 0.2, pixels: 2, dither: 1, palette: "paper", pattern: "lines" },
  "Amber": { exposure: 0.3, contrast: 0.2, pixels: 2, dither: 1, palette: "amber" },
  "Red": { exposure: 0.3, contrast: 0.25, pixels: 3, dither: 1, palette: "noir-red" },
  "Heat": { exposure: 0.3, contrast: 0.2, pixels: 3, dither: 1, palette: "thermal" },
  "ASCII": { exposure: 0.3, contrast: 0.2, saturation: 0.25, letters: 1, letterSize: 9 },
  "Terminal": {
    exposure: 0.3, contrast: 0.25, letters: 1, letterSize: 10, letterColor: "#8dffa0", ground: "#041009",
    scanlines: 0.35, curve: 0.3, vignette: 0.25,
  },
  "Typewriter": { contrast: 0.2, saturation: -1, letters: 1, letterSize: 9, letterColor: "#23201c", ground: "#f0eadc" },
  "Zeros and ones": {
    exposure: 0.3, contrast: 0.3, letters: 1, letterSize: 10, letterEdges: 0, signs: "binary",
    letterColor: "#ff6a3c", ground: "#120805",
  },
  "Stars": { exposure: 0.4, saturation: 0.3, letters: 1, letterSize: 11, letterEdges: 0, signs: "stars", ground: "#0a0b14" },
  "Comic ink": { contrast: 0.2, saturation: 0.3, bands: 5, outline: 1, halftone: 0.18, dotSize: 5 },
};
