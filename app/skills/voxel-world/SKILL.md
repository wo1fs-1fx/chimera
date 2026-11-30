---
name: voxel-world
description: Voxel block world in three.js: dig, place, walk and jump. An island of 32 × 32 columns from value noise (grass, dirt, stone, sand, water, trees) drawn as one instanced mesh, sky and fog, walking with gravity, jumps and collisions, mouse look with pointer lock (arrow keys without it), digging and placing by a ray, a hotbar and a crosshair.
metadata:
  game: "true"
  keywords: voxel, voxels, block world, blocky world, minecraft, sandbox game, block building, build with blocks, mine and build, dig and build, crafting game, cube world, place blocks
---

# Voxel world

A tested one-file block world, Block World: walk an island, dig blocks out and build with five kinds. `templates/voxel-world.html` loads three.js 0.170.0 from jsDelivr through an import map.

## When to use
- Block worlds: building or mining sandboxes, voxel terrain, a first-person world of cubes.
- For a first-person shooter start from first-person-3d; to show a 3D model, from three-scene.

## Procedure
1. Copy `templates/voxel-world.html` whole and keep its parts: Settings, The world, Terrain from value noise, Renderer, Drawing, The player, The block in front, Hotbar, States, Input, One step of the game and The loop.
2. Change the settings first: `TITLE`, `SIZE`, `HEIGHT`, `SEA`, `SEED` (a new world), `SKY`, and the feel: `SPEED`, `GRAVITY`, `JUMP`, `TURN`, `MOUSE`, `REACH`.
3. New blocks: add `{ name, color }` at the end of `BLOCKS` (a block's id is its place there) and the name to `HOTBAR` (keys 1 to 9). All but air and water is solid.
4. Shape the land in `generate()`: `heightAt()` adds up `LAYERS` of noise, then stone, dirt and grass or sand, water up to `SEA`, trees. `setBlock(x, y, z, "stone")` puts a block; the mesh is rebuilt once, on the next frame.
5. Read it with `getBlock(x, y, z)` (a name, "air" outside) and `top(x, z)`. The player is `player.pos` (its feet), `vel`, `yaw`, `pitch`, `onGround`; `target()` gives the block in front (`hit`) and the cell before it (`place`).
6. Keep `window.world` and the states title, playing and paused (add `over` if you add a way to lose).

## Pitfalls
- Draw blocks through the instanced mesh `draw()` rebuilds when `dirty`: a mesh per block crawls.
- Pointer lock comes only from a real click and can be refused (a preview, a test): call `capture()`, which catches that, and keep the arrow keys turning, so keys alone play it. Esc takes the lock back and pauses (`pointerlockchange`); Escape only pauses, P, Enter or a click go on.
- Block (x, y, z) fills x to x + 1 and so on, y up. Past the edges is solid for walking, air for drawing.
- Move the player with `move()` (an axis at a time, stopping at faces); a block inside the player traps it, so `place()` refuses those cells.
- Water is drawn by the sea plane at `SEA`; water blocks are only for walking through. Water elsewhere needs a mesh of its own.
- Keys by `e.code`; clicks by `pointerdown` (button 0 digs, 2 places), `contextmenu` stopped. Phones have no keys: add buttons that put codes in `held`.
- `localStorage` (to keep a world) only inside `try`: previews are sandboxed.
- Keep both import-map entries on three@0.170.0.

## Verification
Tested in a hidden Chrome as Chimera's chat shows pages (sandboxed, 1280 × 800) by `tests/voxel-world.test.js`: WebGL 2, the title first; hills of grass or sand over dirt over stone, water on sand up to sea level, trees; only blocks that can be seen drawn, in one instanced mesh; sky and fog one colour; Space starts it and the player lands; W, D and the arrows walk, step, turn and look (never past straight up or down); Space jumps; a wall stops it at its face; W and Space climb a step; the ray finds the block in front and its face; F and a click dig; 5 and 3 pick blocks; E and a right click place, never inside the player; the bottom layer stays; P and Escape pause (nothing moves), P and Enter go on; the mouse looks only under a pointer lock (pretended), losing it pauses, and a refused lock leaves it playing.
