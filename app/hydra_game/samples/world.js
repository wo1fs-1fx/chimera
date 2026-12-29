world("pantry", {
  air: "dust", rim: "straw",
  ridges: [ { shape: "blocks", colour: "#4a3a5c", light: .3, high: 80, rough: 5, speed: .1 }, { shape: "hills", colour: "#5e4460", light: .4, high: 45, rough: 3, speed: .22 } ],
  far: ["shelf", "jar"], near: ["barrel"], floats: ["moth"],
  sky(p, w, h) {
    p.fade(0, 0, w, h, 'purple', .1, .5, 'orange'); p.glow(330, 44, 40, 'amber'); p.ball(316, 30, 28, 28, 'amber');
    for (let i = 0; i < 30; i++) p.dots([[rand(i) * w, rand(i + 50) * 70]], 'bone', .8);
  },
  art: {
    tiles: { ground: { colours: '2a1a14 4c2f20 6f4a30 936a44', tone(x, y) { const b = bricks(x, y, 4, 4); return b.edge < 1 ? .1 : .35 + rand(b.id) * .3 + noise(x, y, 16) * .2; } } },
    sprites: {
      shelf: { size: [54, 84], draw(p) { p.box(2, 2, 5, 82, 'wood'); p.box(47, 2, 5, 82, 'wood'); for (const y of [4, 30, 56]) { p.box(2, y + 20, 50, 4, 'wood'); p.tube(9, y + 6, 10, 14, 'teal'); p.ball(22, y + 8, 12, 12, 'red'); p.box(37, y + 4, 9, 16, 'straw'); } } },
      jar: { size: [30, 42], draw(p) { p.tube(2, 10, 26, 32, 'ice'); p.box(5, 3, 20, 7, 'red'); p.box(7, 20, 16, 12, 'bone'); } },
      barrel: { size: [40, 48], draw(p) { p.tube(3, 2, 34, 46, 'wood'); p.box(2, 10, 36, 4, 'iron'); p.box(2, 34, 36, 4, 'iron'); } },
      block: { size: [24, 22], draw(p) { p.ball(1, 3, 22, 19, 'red'); p.box(10, 0, 3, 5, 'green'); } },
    },
    moving: { moth: { size: [22, 16], frames: 6, secs: .5, draw(p, t) { const u = Math.sin(t * TURN) * 4; p.poly([[11, 8], [1, 3 - u + 2], [3, 14]], 'bone', .6); p.poly([[11, 8], [21, 3 - u + 2], [19, 14]], 'bone', .8); p.box(10, 4, 3, 9, 'wood'); } } },
  },
});
