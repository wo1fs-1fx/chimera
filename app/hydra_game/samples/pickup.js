pickup("honeyjar", {
  art: { moving: { item: { size: [20, 22], frames: 8, secs: 1, draw(p, t) { const u = Math.round(Math.sin(t * TURN)); p.tube(2, 7 + u, 16, 13, 'amber'); p.box(4, 3 + u, 12, 4, 'bone'); p.dots([[6, 10 + u], [6, 12 + u]], 'white', 1); } } } },
  take(G) { G.points(100); },
});
