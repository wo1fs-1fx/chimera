---
name: atmosphere
description: A 3D picture that moves, in three.js, with the air ready-made. Sky with stars, clouds and a moon or sun, water that mirrors, clouds from above, puddles, grass, mist, beams of light, lamps, fire, rain and snow come from air-kit.js; you build what the scene is about.
metadata:
  assets: scene
  beside: air-kit.js
  keywords: atmospheric 3d scene, atmospheric scene, moody 3d scene, moody scene, artistic 3d scene, artistic three.js scene, artistic threejs scene, 3d art, 3d artwork, art in three.js, art in threejs, three.js art, threejs art, 3d landscape, 3d picture, 3d wallpaper, 3d ocean, 3d sea, 3d night scene, 3d scene at night, 3d lighthouse, 3d campfire, 3d storm, 3d northern lights
---

# A 3D picture with weather and light

A tested one-file page, `templates/atmosphere.html`: a rowing boat with a lantern by a jetty at night. three.js comes from jsDelivr, and `air-kit.js` lies beside the page: it holds what is hard to write from nothing and good to look at. All of it are ordinary three.js objects that you `scene.add(...)`, move, turn or group.

## When to use
- A 3D scene that lives from its light, weather or water: a night harbour, a storm, a meadow, a rainy street, a campfire in the snow, a pier over the clouds.
- The surroundings of a 3D game or a page's big picture.
- Not for showing a model in a viewer (three-scene) or for flat pictures.

## Procedure
1. Copy the template's frame: the import map, the line that loads `air-kit.js`, the renderer, `finish()` and the loop with `tick(t)` and `picture.render()`. Change `TOP`, `HORIZON`, the camera and the weather first.
2. Put your own work into what the scene is about: replace the boat, the jetty and the reeds with your own things, built from many parts, with bevels, small differences and wear. Name the light: one strong one, one weak one.
3. Take from the kit what helps, below, by its names: `const { tick, finish, sky, mist } = await Air;`. Everything may be left out; what stands here are the usual values. `at` is [x, y, z], colours are CSS colours, sizes metres.

- `tick(seconds)` once a frame moves all of it.
- `finish(renderer, scene, camera, { bloom: .4, vignette: .35, grain: .03, tint: '#ffffff' })`, last, once the sky is there: gives the picture its glow, follows the window's size, gives metal and glass something to mirror. Call its `render()` in place of `renderer.render()`.
- `sky({ top, horizon, stars: .6, clouds: .3, cloudColour, drift: 1, ambient: 1, moon: { at: [40, 30, -100], size: 3, colour: '#fdf0d6', light: .8, shadow: 0 } })`: with the moon's light and a soft one from all around. `at` is the direction it stands in, `size` degrees, `shadow: 20` lets it cast shadows within 20 m of the middle. By day `sun: { at, light: 3 }` in place of `moon`, and `stars: 0`. `moon: false` for none. `aurora: 1` hangs northern lights in it (`auroraColour`, `auroraTop`). `ambient` below 1 makes the dark darker.
- `water({ at, size: 400, colour: '#06141c', waves: .3, wind: .6, ripples: 1, foam: .18, rain: 0, speed: 1 })`: level water that mirrors everything above it. `waves` is about their height: .02 a pond, .3 a calm sea, 1.5 a storm. `at` is its middle; `size: [300, 120]` makes it 300 wide and 120 long, so that it can end where your beach begins. `rain: .8` makes rings of drops in it. `clear: .8` lets one see what's under it, from above. `mirror: false` saves time where little stands around it. `waterHeight(sea, x, z)` is how high it stands there, `float(boat, sea, { length, draught })` once a frame lets something ride on it and keeps the sea out of its hull.
- `puddles({ at, size: 60, amount: .5, rain: 0 })`: puddles on a street or a floor that mirror what stands around them. `amount: 1` is a wet floor all over.
- `cloudSea({ at, size: 300, height: 5, colour: '#93a4c4', scale: 11 })`: a sea of clouds seen from above; things can stand in it.
- `grass({ at, area: [30, 30], count: 60000, height: .5, colour: '#22331a', tip: '#a3b264', wind: .5, ears: false, ground: (x, z) => 0, where: (x, z) => true })`: blades that bend in gusts; `ears: true` is wheat. `ground` is the height of your land there, `where` leaves places free.
- `lamp({ at, colour: '#ffb765', strength: 1, size: .08, halo, flicker: 0, shadow: false, bulb: true })`: a bright bulb with its glow and its light, which water mirrors and mist, grass and rain catch. Change it by `lamp.userData.strength`. The first twelve light what's around them, later ones only shine; four at most throw shadows.
- `glow({ at, colour, size: 1.5, strength: .6 })`: only a soft glow, without light.
- `beam({ at, length: 60, width: 10, start: .15, colour: '#ffe9b8', strength: 1, dust: .7 })`: a beam through the air that also lights what it falls on. It shines along its +Z: `beam.lookAt(x, y, z)`, or turn the group it's in.
- `mist({ at, area: [60, 4, 60], count: 40, colour: '#8fa2b8', strength: .35, drift: 1 })`: banks of mist that drift. `at` is the middle of the area.
- `particles('rain', { at, area: [20, 10, 20], count, size, colour, wind: [0, 0], speed: 1, strength: 1 })`: 'rain', 'snow', 'dust', 'embers', 'fireflies', 'petals', 'leaves', 'bubbles' or 'stars', all around `at`. `count` and `size` are right as they are; `strength` and `area` make a drizzle or a downpour.
- `fire({ at, size: 1, colour, strength: 1.1, embers: true, shadow: false })`: a flame with embers and flickering light; `size` is how high it burns, .15 a candle, 1 a campfire.
- `glb('assets/chair.glb', { at, turn: 0, height: 1.2, on, shine: 0 })`: a 3D model that lies beside the page, as an ordinary group you `scene.add(...)`. It stands on its own y = 0 and faces +Z, `turn` turns it (in radians), `height` is how high it is in metres; without it it's as high as it was made, times `scale`. `glb('assets/skull.glb', { on: desk, at: [.4, -.1], height: .2 })` puts it on another one: `at` is then how far to the right and how far to the front of that one's middle, how high it stands there is found by itself, and it needs no `scene.add`, since it belongs to the desk from then on. `shine: 2` lets its bright, coloured parts glow: lamp glass, flames, lit windows. For the light they give, hang a lamp into it, in metres from its foot: `candles.add(lamp({ at: [0, .4, 0], bulb: false, flicker: .2 }))`. Call `glb` as often as you like, each file is loaded once.
- `surface('assets/bricks', across, up, every)`: the material of a floor or a wall, with its bumps, for a face that's `across` metres wide and `up` metres high: `new THREE.Mesh(new THREE.PlaneGeometry(8, 3), surface('assets/bricks', 8, 3, 2))`. `every` is how many metres one picture of it covers.

## Pitfalls
- No composer, bloom, resize handler, environment or sky of your own: `finish()` and `sky()` do that, and two of them fight.
- Give `scene.fog` the sky's horizon colour, else far things stand out against it.
- Keep three.js at 0.170.0 in the import map; the kit is made for it.
- A dark scene still needs one bright thing to look at. Look at the picture: when a thing the scene is about lies in the dark, put a lamp near it rather than raising everything.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800, three.js from jsDelivr, air-kit.js beside the page), by `tests/atmosphere.test.js`: it draws with WebGL 2, the boat rides on the waves, the water mirrors what stands above it, the lamp's strength reaches its light and the water, every piece of the kit is made, drawn without a word in the console and changes the picture, a 3D model stands on what it's put on, and the window's size is followed.
