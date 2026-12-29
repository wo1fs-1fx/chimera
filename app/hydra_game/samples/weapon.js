weapon("saltshaker", {
  every: 0.3, ammo: 40, sound: [[620, 0.03], [310, 0.04]],
  art: { sprites: {
    held: { size: [20, 12], draw(p) { p.tube(4, 2, 14, 9, 'ice'); p.box(15, 1, 5, 10, 'iron'); p.box(0, 5, 6, 5, 'wood'); } },
    bullet: { size: [8, 6], draw(p) { p.ball(0, 0, 8, 6, 'white'); } },
  } },
  fire(G, x, y) { G.shot({ x, y, vx: 320, vy: 0, damage: 1, art: 'bullet' }); },
});
