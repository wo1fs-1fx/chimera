monster("kettle", {
  hp: 2, points: 30, colour: "#c0642e",
  art: {
    moving: {
      go: { size: [40, 36], frames: 8, secs: 0.8, draw(p, t) {
        const a = Math.sin(t * TURN) * 3; p.line(13, 28, 10 - a, 35, 'iron', 3, .5); p.line(27, 28, 30 + a, 35, 'iron', 3, .5);
        p.ball(5, 8 + a / 3, 30, 24, 'brick'); p.box(12, 5 + a / 3, 16, 4, 'brass'); p.poly([[6, 18], [0, 10], [4, 9], [10, 16]], 'brick', .7);
        p.ball(9, 14 + a / 3, 7, 7, 'white'); p.box(10, 17 + a / 3, 3, 3, 'black'); p.line(12, 26, 20, 27, 'black', 2, .2);
      } },
    },
    sprites: { angry: { size: [40, 36], draw(p) { p.line(13, 28, 8, 35, 'iron', 3, .5); p.line(27, 28, 32, 35, 'iron', 3, .5); p.ball(5, 9, 30, 23, 'red'); p.box(12, 1, 16, 5, 'brass'); p.poly([[6, 18], [0, 10], [4, 9], [10, 16]], 'red', .7); p.ball(8, 14, 9, 8, 'yellow'); p.box(10, 17, 3, 3, 'black'); } }, shot: { size: [12, 12], draw(p) { p.ball(1, 1, 10, 10, 'ice'); } } },
  },
  start(m, G) { m.wait = 0.8; m.next = 0.4; },
  move(m, dt, G) {
    m.wait -= dt; m.pose = m.wait < 0.3 ? 'angry' : 'go';
    if (m.ground && m.t > m.next) { m.vy = -200; m.next = m.t + 0.8; }
    if (m.wait <= 0 && m.x < G.W) { m.wait = 1.6; G.shoot(m, { art: 'shot', vx: -120, vy: -150, gravity: 400 }); }
  },
});
