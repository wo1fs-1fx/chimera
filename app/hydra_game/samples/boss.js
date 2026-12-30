boss("grandoven", {
  points: 200, colour: "#ff9a40",
  art: {
    moving: { go: { size: [92, 96], frames: 8, secs: 1.2, draw(p, t) {
      const a = Math.sin(t * TURN) * 3; p.box(8, 88, 16, 8, 'iron'); p.box(68, 88, 16, 8, 'iron'); p.box(4, 16 + a, 84, 72 - a, 'iron'); p.box(10, 24 + a, 72, 12, 'stone');
      for (const x of [16, 34, 52, 70]) p.ball(x, 26 + a, 8, 8, 'brass'); p.box(16, 46 + a, 60, 34, 'black'); p.fade(18, 48 + a, 56, 30, 'orange', .2, .9); p.poly([[20, 48 + a], [30, 48 + a], [25, 56 + a]], 'white', .9); p.poly([[60, 48 + a], [70, 48 + a], [65, 56 + a]], 'white', .9); p.tube(66, 0, 12, 18 + a, 'stone');
    } } },
    sprites: { shot: { size: [14, 14], draw(p) { p.ball(1, 1, 12, 12, 'orange'); p.ball(4, 4, 6, 6, 'yellow'); } } },
  },
  start(m, G) { m.wait = 2; m.turn = 0; },
  move(m, dt, G) {
    const home = G.W - 60, wild = 1 + (1 - m.life); m.vx = clamp((home - m.x) * 2, -60, 60); m.wait -= dt * wild;
    if (m.wait <= 0) { m.wait = 2; m.turn++; if (m.turn % 2) G.shoot(m, { art: 'shot', y: G.ground - 14, vx: -140, vy: 0 }); else G.shoot(m, { art: 'shot', y: m.y - 90, vx: -110, vy: -170, gravity: 400 }); }
  },
});
