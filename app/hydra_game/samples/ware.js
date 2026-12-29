ware("honeyjar", {
  art: { moving: { item: { size: [24, 26], frames: 8, secs: 1, draw(p, t) { const u = Math.round(Math.sin(t * TURN)); p.tube(3, 9 + u, 18, 15, 'amber'); p.box(5, 4 + u, 14, 5, 'bone'); p.box(7, 14 + u, 10, 6, 'straw'); p.dots([[6, 11 + u], [6, 13 + u]], 'white', 1); } } } },
});
