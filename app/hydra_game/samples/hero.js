hero({
  hand: [27, 25],
  art: {
    moving: {
      run: { size: [36, 40], frames: 8, secs: 0.6, draw(p, t) {
        const a = Math.sin(t * TURN), up = Math.abs(Math.cos(t * TURN)) * 2;
        p.line(17, 28 - up, 17 - a * 8, 38, 'iron', 4, .35); p.line(19, 28 - up, 19 + a * 8, 38, 'iron', 4, .6);
        p.tube(9, 14 - up, 18, 15, 'bone'); p.box(9, 19 - up, 18, 3, 'blue'); p.ball(13, 2 - up, 12, 12, 'skin'); p.box(9, 1 - up, 18, 4, 'white');
        p.box(20, 7 - up, 2, 2, 'black'); p.line(20, 20 - up, 28, 24 - up, 'skin', 3, .7);
      } },
    },
    sprites: {
      jump: { size: [36, 40], draw(p) { p.line(16, 26, 8, 34, 'iron', 4, .35); p.line(20, 26, 27, 31, 'iron', 4, .6); p.tube(9, 12, 18, 15, 'bone'); p.box(9, 17, 18, 3, 'blue'); p.ball(13, 1, 12, 12, 'skin'); p.box(9, 0, 18, 4, 'white'); p.box(20, 5, 2, 2, 'black'); p.line(20, 18, 28, 23, 'skin', 3, .7); } },
      hurt: { size: [36, 40], draw(p) { p.line(14, 28, 6, 38, 'iron', 4, .35); p.line(20, 28, 28, 38, 'iron', 4, .6); p.poly([[6, 14], [22, 12], [27, 28], [11, 30]], 'bone', .5); p.ball(6, 2, 13, 12, 'skin'); p.box(3, 0, 18, 4, 'white'); p.box(14, 7, 3, 2, 'black'); } },
    },
  },
});
