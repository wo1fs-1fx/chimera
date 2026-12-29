shop({
  sky(p, w, h) {
    p.fade(0, 0, w, h, 'wood', .2, .5, 'brick'); for (let i = 0; i < 6; i++) { p.box(i * 82, 30, 74, 5, 'wood'); p.tube(i * 82 + 8, 14, 12, 16, 'teal'); p.ball(i * 82 + 32, 16, 14, 14, 'red'); }
    p.glow(240, 40, 60, 'amber'); p.box(0, 150, w, 30, 'wood');
  },
  art: { moving: { keeper: { size: [48, 70], frames: 8, secs: 1.6, draw(p, t) { const a = Math.sin(t * TURN) * 2; p.poly([[8, 70], [14, 30 + a], [34, 30 + a], [42, 70]], 'white', .6); p.ball(14, 10 + a, 20, 22, 'skin'); p.box(10, 4 + a, 28, 8, 'white'); p.box(18, 19 + a, 3, 3, 'black'); p.box(27, 19 + a, 3, 3, 'black'); p.line(34, 40 + a, 44, 48 - a, 'skin', 4, .7); } } } },
});
