---
name: pixel-art
description: Pixel art as on a console of the nineties. Sprites, sprites that move, dithered tiles and a small scene of them, drawn as code with pixel.js, shown on one page and saved as PNG files, or drawn straight in a game.
metadata:
  beside: pixel.js
  with_games: "true"
  keywords: pixel art, pixel-art, pixelart, pixel picture, pixel scene, pixel landscape, pixel wallpaper, pixel animation, pixel sprite, pixel character, pixel icon, pixel texture, pixel tile, sprite sheet, spritesheet, game sprite, animated sprite, 8-bit sprite, 8 bit sprite, 16-bit sprite, 16 bit sprite, 8-bit art, 8 bit art, 16-bit art, 16 bit art, 8-bit texture, 8 bit texture, 16-bit texture, 16 bit texture, 8-bit picture, 8 bit picture, dithered texture, dither texture, dithered tile, dithered picture, tileset, tile set
---

# Pixel art

A tested one-file page, `templates/pixel-art.html`: an owl, a potion, a street lamp, a ghost with a lantern, a turning coin and three tiles, and a small street at night that shows them together. `pixel.js` lies beside the page. It shades the shapes, dithers, draws the outlines and builds the page with its Save buttons. You write one short drawing function for each thing.

## When to use
- Sprites, items, icons, creatures, tiles and textures that look 8-bit or 16-bit, to save as PNG files, for a page or for a game.
- A pixel picture or scene, still or moving, small or as large as the window: see Scenes.
- What a 2D or 3D game looks like, together with that game's own starting point: see In a game.
- Not for smooth drawings, photos or logos.

## Procedure
1. Keep the frame: the script tags, the three lists `sprites`, `moving` and `tiles`, and `Pixel.sheet({ … })` at the end. Replace what's in the lists by what was asked for, each thing under its own name; leave out a list nobody needs. Change the title, and `--paper` and `--accent` in the style to colours that fit.
2. Draw each thing from its large shapes down: first the body, then what makes it that very thing, last a few light points. It fills most of its square, and one sees at a glance what it is.
3. Rewrite `scene(g, t, art, p)`, so that it shows them together in a place of their own, all at the same scale, with something that moves (see Scenes). Leave it out if only single pictures are wanted.

### Pictures: `name(p) { … }`
32 × 32 points, or `name: { size: [48, 32], draw(p) { … } }` for one that's 48 wide and 32 high. Say the size of anything larger; a comment about it doesn't count. x goes from 0 at the left, y from 0 at the top downwards. What's drawn later covers what's there. Each shape shades itself, lit from the upper left, and a dark outline comes around everything by itself.
- `p.box(x, y, width, height, colour)`: a block; x and y are its upper left corner.
- `p.ball(x, y, width, height, colour)`: something round that fills that box: a ball, an egg, a belly, a cloud.
- `p.tube(x, y, width, height, colour)`: an upright cylinder: a tower, a post, a bottle's neck, a leg.
- `p.roof(x, y, width, height, colour)`: a triangle with its tip at the top middle of that box.
- `p.poly([[x, y], …], colour, light)`: any other shape by its corners. light goes from 0 (dark) to 1 (light).
- `p.line(x0, y0, x1, y1, colour, thickness, light)` and `p.dots([[x, y], …], colour, light)`: what's thin or small.
- `p.fade(x, y, width, height, colour, light above, light below, second colour)`: a dithered field: a sky, water, a wall in half light. With a second colour it goes over into that one downwards, with 'transparent' into what's behind it.
- `p.clear(x, y, width, height)` cuts a hole. `p.mirror()` copies the left half onto the right one; what differs comes after it.
- `p.glow(x, y, radius, colour)`: a glow around a light, behind everything.
- Colours: stone, iron, brass, wood, straw, brick, red, orange, amber, yellow, green, teal, blue, purple, pink, skin, bone, ice, white, black, or a code like '#c03a2b', which gets its shades by itself. One that lets light through, 'rgba(255, 210, 120, .3)', is set on that share of the points: light on a wall or a floor, mist, shadow, glass, a ghost.

### Moving pictures: `name(p, t) { … }`
Called for eight pictures, with t = 0, 1/8, … 7/8, shown again and again, a round a second. Each draws the whole thing. What moves has to come back: to and fro is `Math.sin(t * TURN)`, once around is the angle `t * TURN`, always downwards is `(y + t * 8) % 8`. Let it move 2 points or more. `name: { frames: 12, secs: 1.5, size: [48, 32], draw(p, t) { … } }` changes how many, how long and how large.

### Tiles: `name: { colours: 'five of them', tone(x, y) { return light; } }`
64 × 64 points that repeat without a seam. The colours go from dark to light, and they make the mood. The function says how light the point x, y is, from 0 to 1; dithering makes the tones between. Ready to call, all without a seam:
- `noise(x, y, across, down)`: smooth, 0 to 1. 4 across gives large soft shapes, 16 small ones; `noise(x, y, 20, 2)` long streaks from top to bottom, `noise(x, y, 2, 20)` lying ones.
- `rand(n)`: a chance number, always the same for the same n.
- `bricks(x, y, across, down, shift)`: rows of equal pieces (bricks, boards, shingles): `{ id, row, col, u, v, edge }`, u and v from 0 to 1 within the piece, edge in points from its rim.
- `cells(x, y, across)`: uneven pieces that fit together (cobbles, scales, cracked earth): `{ id, edge, dx, dy }`, edge from 0 at the rim to 1, dx and dy from -1 (left, top) to 1.

Few large shapes, 2 to 8 across. Each gets a tone of its own by `rand(c.id)`, a lit upper side and a dark joint, then a little noise over all. Use the whole range. A wave of your own needs whole turns: `Math.sin(x / 64 * TURN * 3)`.

### Scenes: `scene(g, t, art, p) { … }`
g is its canvas, 320 × 112 points (`sceneSize: [240, 160]` in the sheet changes that), t the seconds since it began, art your pictures by their names. p draws straight into the scene, with all the shapes of a picture, only without an outline. Paint from far to near:
1. The background with p: a sky with `p.fade` over the whole width, stars, a moon, hills and rocks with `p.poly`.
2. The place and what's in it: `Pixel.fill` for ground and walls, `Pixel.stand(g, art.owl, x, ground, 1)` for what stands: x is its middle, ground the height of what it stands on (the floor, a shelf, a wall's top). Nothing hangs in the air that can't fly. `Pixel.draw(g, art.bat, x, y, 1)` for what flies or swims.
3. The light, with p, over all that:
   - `p.beam(x0, y0, x1, y1, width, colour, strength)`: a ray from a lamp at x0, y0, as wide as said at x1, y1, where it fades out. One that turns with t: `p.beam(x, y, x + Math.cos(t) * 300, y + Math.sin(t) * 30, 70, 'yellow', .7)`.
   - `p.glow(x, y, radius, colour)`: a lantern's shine.
   - `p.reflect(y, height, t, strength)`: water or a wet street from y down. Everything above lies in it upside down, broken by small waves. Paint the water first (`p.fade(0, 112, 320, 68, 'blue', .22, .02)`), and what floats on it after.
   - Mist, a flash of lightning, a shadow: a shape in a see-through colour, `p.box(0, 0, 320, 180, 'rgba(220, 230, 255, .4)')`. For a finished picture, `g.globalAlpha = .4` before it and `g.globalAlpha = 1` after.

What moves goes by t: `(t * 12) % 380 - 30` drifts by, `Math.sin(t * 1.3) * 2` bobs, `rand(i)` gives each drop or snowflake a place and a speed of its own.

**One picture that fills the window:** `Pixel.scene({ title, sprites, moving, tiles, scene, sceneSize: [320, 180] })` in place of `Pixel.sheet`. It shows the scene alone, as large as the window, and moves it. No canvas, no loop and no resizing of your own.

### In a game
The game's page stays as it is, its `<canvas>` too. One line comes in, right above the game's own script. `Pixel.make` takes the same three lists as the sheet and gives the pictures by their names. Make them once, at the start of the script, and draw them in place of all the game's own shapes. The background is one too: a large picture with `p.fade` for its sky and hills far off. What has no fixed length (a pillar, a gate, a pipe, a wall) is a tile through `Pixel.fill`, with a picture on its end:
```html
<canvas id="game" tabindex="0"></canvas>   <!-- the game's own: it stays -->
<script src="pixel.js"></script>            <!-- the new line -->
<script>
```
```js
const TURN = Math.PI * 2;  // at the very top of the script
const ART = Pixel.make({
  sprites: { owl(p) { … }, door: { size: [24, 40], draw(p) { … } } },
  moving: { ghost(p, t) { … } },
  tiles: { wall: { colours: '1c0f10 4a1f1c 7d3428 ab5638 c98a5e', tone(x, y) { … } } },  // here with Pixel.rand, Pixel.noise, Pixel.bricks and Pixel.cells: a game has a rand of its own
});
Pixel.stand(ctx, ART.ghost, middle, feet, 3, facesLeft);  // three times as large, its feet at that height; a moving one moves by itself
Pixel.draw(ctx, ART.owl, x, y, 3);                         // the same by its upper left corner
Pixel.fill(ctx, ART.wall, x, y, width, height, 3);         // a platform covered with a tile; width and height as on the screen
```
In three.js: `map: Pixel.three(THREE, ART.wall, 6, 3)` repeats a tile 6 times across and 3 times down, and `normalMap: Pixel.three(THREE, Pixel.bumps(ART.wall), 6, 3)` lets its light parts stand out. `new THREE.SpriteMaterial({ map: Pixel.three(THREE, ART.owl), transparent: true })` stands in a scene as figures did in old shooters. Keep one scale for all that's seen together.

## Pitfalls
- Don't build a picture out of single points, and don't draw outlines or shading yourself: the shapes do that.
- No `Math.random()` in a drawing: it would flicker. Use `rand(n)`.
- Don't write pixel.js out or change it; it's beside the page.
- In a sheet each thing is drawn for itself: if one breaks, its place says why, and the console too.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800, pixel.js beside the page), by `tests/pixel-art.test.js`: every picture is drawn with its outline and shades, the moving ones move and come back, one without a size is as large as what's drawn in it, the tiles join without a seam, the scene moves, its shapes, beams and reflections lie where they should, one that fills the window does, a picture and the whole set are saved as real PNG and ZIP files, a broken drawing leaves the others alone and is named in the console, a colour there isn't is named with those there are, a game's canvas and a three.js texture take them, and in a game with a `rand` of its own a drawing gets the kit's.
