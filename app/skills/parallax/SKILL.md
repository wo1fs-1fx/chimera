---
name: parallax
description: A painted scene in layers that a slow camera moves through, with rain, snow, mist and lamps that flicker. Your picture tools paint the layers, Chimera cuts them out, and parallax.js plays them in a calm loop.
metadata:
  assets: layers
  beside: parallax.js
  keywords: parallax scene, parallax picture, parallax painting, parallax landscape, parallax wallpaper, parallax page, painting in layers, layered painting, painted scene that moves, painting that moves, moving painting, living painting, painted 2.5d scene
---

# A painting in layers

A tested one-file page, `templates/parallax.html`: a harbour at night in the rain, in five layers. `parallax.js` lies beside the page. It lays the pictures behind one another, moves the camera, and makes the weather and the light. You say what's on each layer, and a few choices.

## When to use
- A mood, a place, a moment: a harbour at night, a mountain village in the snow, a ship in the mist, a forest with fireflies.
- Not for a place one walks through or sees from behind (three-scene, atmosphere), nor for pixel art (pixel-art).

## Procedure
1. **The layers.** Four to six pictures, from the farthest to the nearest: the sky, something far away, the place itself, perhaps one thing or somebody in it, and something close to the camera. One line for each. What's on one layer isn't told of in another. A thing stands behind the stretches after it, so those are low, or they hide it. Chimera's note below says how to ask for them. No page yet.
2. **The page**, once they're there. Take the template, put in a title and the list that Chimera gives you, as it stands, and choose from what's below. That's all of it: about twenty lines.

- `seconds: 48`: how long the camera takes to go out and come back. `camera: 1`: how far it goes, from 0 to 2.
- `rain`, `snow`, `mist`, `dust`, `embers`, `fireflies`: from 0 to 1; .3 is little, .8 much. One or two of them.
- `wind: .3`: from -1 (to the left) to 1 (to the right).
- `air: '#2d4256'`: the colour that what's far away goes over into. Chimera measured it in the sky. `haze: .4` is how much.
- In a layer, `depth` goes from 0 (the sky) to 1 (right before the camera), `top` is where its land begins, from 0 (the upper edge of the window) to 1. `edge` and `lamps` were measured in the picture: leave them as they are.
- A thing of its own has `thing: true` and `height`, as a share of the window's. It finds a place on the ground where it's seen; `x` and `foot`, both from 0 to 1, put it somewhere else. `moves: 'bob'` for a boat, `'drift'` for what crosses the picture, `'float'` for a balloon, `'sway'` for a tree or a sign.

## Pitfalls
- No canvas, no loop, no style sheet and no resizing of your own. Don't write parallax.js out or change it.
- Rain, snow and mist come from the page. Painted into a layer they stand still, so neither a look nor the style names them.
- A thing is asked for by itself, without the water or the ground it's on: "a fishing boat, its lamps lit", not "a boat at anchor in the rain".
- Don't ask for the sky, a moon or clouds on any layer but the first: the others are cut out.
- A change of weather or place needs no new pictures: change the numbers. For another look of one layer ask for that one alone, by the name it has.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800, parallax.js beside the page), by `tests/parallax.test.js`: the layers lie in their order and cover the window at every moment, the near ones move further than the far ones, the last moment of the loop is the first one, nothing moves while it's held, unseen or where less movement is asked for, a boat stands where it's seen and never over the roofs, a list in another order, with other values or with a picture that's missing still makes a scene, and it runs no code while it plays.
