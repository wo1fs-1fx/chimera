coin({
  art: { moving: { item: { size: [12, 12], frames: 8, secs: .8, draw(p, t) { const w = 3 + Math.abs(Math.cos(t * TURN / 2)) * 7; p.ball(6 - w / 2, 1, w, 10, 'straw'); p.box(5, 3, 2, 6, 'bone'); } } } },
});
