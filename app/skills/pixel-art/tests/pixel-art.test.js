// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const all = [...document.querySelectorAll("figure")], points = (c) => c.getContext("2d").getImageData(0, 0, c.width, c.height).data;
T.assert(all.length === 8 && all.every((f) => f.querySelector("button")), `eight things, each with its Save button: ${all.length}`);
T.assert(document.title === "Night shift" && document.querySelector("h1").textContent === "Night shift", "the title");
T.assert(document.documentElement.scrollWidth <= innerWidth, "nothing is wider than the window");

// Each picture has its shades and a dark outline, and leaves room around it see-through.
for (const f of all.slice(0, 5)) {
  const c = f.querySelector("canvas"), d = points(c), use = new Set(), name = f.querySelector("figcaption").firstChild.textContent;
  let on = 0;
  for (let i = 0; i < d.length; i += 4) if (d[i + 3]) { on++; use.add(`${d[i]},${d[i + 1]},${d[i + 2]}`); }
  T.assert(use.size >= 5 && use.has("10,10,16") && on > d.length / 4 * 0.06 && on < d.length / 4, `${name}: ${use.size} colours on ${on} points`);
  T.assert(c.getBoundingClientRect().width % c.width === 0, `${name} is shown a whole number of times as large`);
}

// Every shape, by what it leaves: its place, its light from the upper left, its dithering.
const drawn = (f, size = 32) => { const c = Pixel.sprite(f, size), d = points(c), i = (x, y) => (y * c.width + x) * 4; return { on: (x, y) => d[i(x, y) + 3] > 0, light: (x, y) => d[i(x, y)] + d[i(x, y) + 1] + d[i(x, y) + 2], hue: (x, y) => d.slice(i(x, y), i(x, y) + 3).join() }; };
const box = drawn((p) => p.box(8, 8, 12, 10, "red"));
T.assert(!box.on(6, 12) && [[7, 12], [20, 12], [12, 7], [12, 18]].every(([x, y]) => box.hue(x, y) === "10,10,16") && box.light(8, 8) > box.light(12, 12) && box.light(19, 17) < box.light(12, 12) && !box.on(21, 12), "a box: a light upper left edge, a dark lower right one, an outline");
const ball = drawn((p) => p.ball(4, 4, 24, 24, "blue"));
T.assert(!ball.on(5, 5) && ball.light(11, 10) > ball.light(16, 16) && ball.light(16, 16) > ball.light(22, 23), "a ball: round, lit from the upper left");
const tube = drawn((p) => p.tube(8, 2, 16, 28, "green")), side = (x) => [8, 9, 10, 11].reduce((n, y) => n + tube.light(x, y), 0);
T.assert(side(12) > side(17) && side(17) > side(23), "a tube: light on its left, dark on its right");
const roof = drawn((p) => p.roof(4, 4, 24, 12, "straw"));
T.assert(roof.on(15, 4) && !roof.on(6, 5) && roof.on(5, 15) && roof.on(26, 15) && roof.light(12, 12) > roof.light(20, 12), "a roof: its tip in the middle, one side in shadow");
const odd = drawn((p) => { p.poly([[2, 2], [14, 2], [2, 14]], "teal", 1); p.line(4, 28, 28, 20, "bone", 2, 0); p.dots([[30, 2], [30, 6]], "pink", 0.99); p.dots([24, 2], "pink", 0.99); });
T.assert(odd.on(3, 3) && !odd.on(13, 13) && odd.on(4, 28) && odd.on(16, 24) && odd.on(28, 20) && odd.on(30, 2) && odd.on(30, 6) && odd.on(24, 2) && odd.light(3, 3) > 500 && odd.light(16, 24) < 250, "a corner by its points, a line without gaps, single dots, as light as was said");
const field = drawn((p) => p.fade(0, 0, 32, 32, "blue", 0, 0.9, "orange")), row = (y) => new Set(Array.from({ length: 32 }, (_, x) => field.hue(x, y)));
T.assert(row(1).size >= 1 && [...row(1)].every((h) => +h.split(",")[2] > +h.split(",")[0]) && [...row(31)].every((h) => +h.split(",")[2] < +h.split(",")[0]) && row(16).size >= 3, "a fade goes over from one colour to the other, dithered");
const holed = drawn((p) => { p.box(6, 6, 10, 20, "iron"); p.clear(8, 10, 5, 8); p.mirror(); p.dots([[20, 22]], "red"); });
const down = (x) => { let n = 0; for (let y = 7; y < 25; y++) n += holed.light(x, y); return n; };
T.assert(holed.on(7, 20) && !holed.on(10, 14) && holed.on(24, 20) && !holed.on(21, 14) && Math.abs(down(6) - down(25)) < 0.15 * down(6) && down(6) > 1.2 * down(15) && holed.hue(20, 22) !== holed.hue(11, 22), "a hole, the left half on the right as well, and what comes after it only there");
const shine = drawn((p) => { p.glow(16, 16, 12, "yellow"); p.box(14, 14, 4, 4, "iron"); }), lit = (r) => { let n = 0; for (let k = 0; k < 64; k++) n += shine.on(Math.round(16 + Math.cos(k) * r), Math.round(16 + Math.sin(k) * r)); return n; };
T.assert(lit(5) > lit(9) && lit(9) > 0 && lit(14) === 0 && shine.hue(15, 15) !== "245,201,59", "a glow thins out, and lies behind everything");
const wide = Pixel.sprite((p) => p.box(0, 0, p.width, p.height, "wood"), [48, 20]);
T.assert(wide.width === 48 && wide.height === 20 && points(wide)[47 * 4 + 3] === 255, "a picture of another size");

// What moves, moves; and after its last picture comes the first again.
const ghost = Pixel.moving(moving.ghost), same = (a, b) => { const x = points(a), y = points(b); let n = 0; for (let i = 0; i < x.length; i += 4) if (x[i] !== y[i] || x[i + 3] !== y[i + 3]) n++; return n; };
T.assert(ghost.frames.length === 8 && ghost.frames.every((f, i) => same(f, ghost.frames[(i + 1) % 8]) > 8), "each of its pictures differs from the next");
T.assert(same(Pixel.sprite((p) => moving.ghost(p, 1)), ghost.frames[0]) === 0, "at t = 1 it's back where it began");
T.assert(ghost.at(0) === ghost.frames[0] && ghost.at(0.51) === ghost.frames[4] && ghost.at(7.99) === ghost.frames[7] && ghost.at(-0.1) === ghost.frames[7], "a moment has its picture");
const slow = Pixel.moving(moving.ghost, { frames: 4, secs: 2, size: [40, 32] });
T.assert(slow.frames.length === 4 && slow.at(1.1) === slow.frames[2] && slow.width === 40 && slow.height === 32, "how many, how long and how large can be said");
const disc = (p) => p.ball(2, 2, 20, 20, "red"), hops = (p, t) => p.ball(2, 2 + t * 8, 20, 20, "red"), plain = (x) => x / 64;
for (const c of [Pixel.sprite(disc, [40, 24]), Pixel.sprite([40, 24], disc), Pixel.sprite([[40, 24], disc]), Pixel.sprite(40, 24, disc), Pixel.sprite(disc, { size: [40, 24] }), Pixel.sprite(disc, { width: 40, height: 24 })]) T.assert(c.width === 40 && c.height === 24, `its size, however it's given: ${c.width} x ${c.height}`);
T.assert(Pixel.sprite(disc).width === 32 && Pixel.sprite(24, disc).height === 24, "32 points, or as many as are said");
const panorama = Pixel.sprite((p) => p.fade(0, 0, 640, 360, "blue"), [640, 360]), farthest = panorama.getContext("2d").getImageData(639, 359, 1, 1).data;
T.assert(panorama.width === 640 && panorama.height === 360 && farthest[3] === 255 && Pixel.sprite(disc, 4).width === 4, "a sky for a whole screen is as large as asked for, and something tiny as small");
let huge = "";
try { Pixel.sprite(disc, 4000); } catch (e) { huge = e.message; }
T.assert(/4000 x 4000 points is too large/.test(huge), huge);
for (const m of [Pixel.moving(hops, { frames: 3, secs: 2, size: 24 }), Pixel.moving([{ frames: 3, secs: 2, size: 24 }, hops])]) T.assert(m.frames.length === 3 && m.secs === 2 && m.width === 24, "a moving one's as well");
T.assert(Pixel.moving([[40, 24], hops]).width === 40 && Pixel.moving(40, 24, hops).height === 24 && Pixel.moving(hops).frames.length === 8, "or only its size");
for (const c of [Pixel.tile("000000 ff0000", plain), Pixel.tile([["000000", "ff0000"], plain]), Pixel.tile(plain, "000000 ff0000")]) T.assert(points(c)[47 * 4] === 255 && points(c)[47 * 4 + 1] === 0 && points(c)[4 * 4] === 0, "a tile's colours too");
let need = "";
try { Pixel.sprite("fox"); } catch (e) { need = e.message; }
T.assert(need === "a picture needs a function", need);
const shown = all[3].querySelector("canvas"), before = points(shown).join();
await T.until(() => points(shown).join() !== before, 3000, "the ghost moves on the page");

// Tiles join: across the edge they change no more than elsewhere.
for (const [name, { colours, tone }] of Object.entries(tiles)) {
  const t = Pixel.tile(colours, tone).tones, step = (x, y, a, b) => Math.abs(t[y * 64 + x] - t[((y + b) % 64) * 64 + (x + a) % 64]);
  const row = (x) => { let s = 0; for (let y = 0; y < 64; y++) s += step(x, y, 1, 0); return s / 64; }, col = (y) => { let s = 0; for (let x = 0; x < 64; x++) s += step(x, y, 0, 1); return s / 64; };
  const most = (f) => Math.max(...Array.from({ length: 63 }, (_, i) => f(i)));
  T.assert(row(63) <= most(row) * 1.5 + 0.02 && col(63) <= most(col) * 1.5 + 0.02, `${name} joins: ${row(63).toFixed(2)} of ${most(row).toFixed(2)}, ${col(63).toFixed(2)} of ${most(col).toFixed(2)}`);
}
for (const [x, y] of [[0, 5], [17, 40], [63, 63]]) for (const f of [(x, y) => noise(x, y, 7, 3), (x, y) => cells(x, y, 5).edge, (x, y) => bricks(x, y, 4, 8).id]) T.assert(Math.abs(f(x, y) - f(x + 64, y - 64)) < 1e-9, "what's ready to call repeats after 64 points");
for (let k = 0; k < 64; k += 3) T.assert(Math.abs(noise(63.99, k, 7, 5) - noise(0, k, 7, 5)) < 0.02 && Math.abs(noise(k, 63.99, 7, 5) - noise(k, 0, 7, 5)) < 0.02, "noise goes on over the edge without a jump");
const rise = Pixel.tile("000000 ffffff", (x, y) => 0.1 + y / 80).tones, across = Pixel.tile("000000 ffffff", (x, y) => 0.1 + x / 80 + 0.05 * noise(x, y, 8)).tones, jump = (t, a, b) => { let s = 0; for (let i = 0; i < 64; i++) s += Math.abs(t[a(i)] - t[b(i)]); return s / 64; };
T.assert(jump(rise, (i) => 63 * 64 + i, (i) => i) < 0.08 && jump(across, (i) => i * 64 + 63, (i) => i * 64) < 0.08 && Math.abs(rise[40 * 64] - 0.6) < 1e-6, "a tile that would begin anew at its edge is led over into its beginning, the rest of it stays");
T.assert(Pixel.tile(tiles.brick).tones.every((v, i) => Math.abs(v - Math.max(0, Math.min(1, tiles.brick.tone(i % 64, Math.floor(i / 64))))) < 1e-6), "one that joins is left as it is");
const grit = (x, y) => Math.abs(Math.sin(x * 127.1 + y * 311.7) * 43758.5453) % 1, faint = (x) => 0.5 + x * 0.0006;
for (const [f, what] of [[grit, "one as rough everywhere as at its edge"], [faint, "one whose edge nobody sees"]]) T.assert([[60, 3], [5, 62], [63, 63]].every(([x, y]) => Math.abs(Pixel.tile("000000 ffffff", f).tones[y * 64 + x] - f(x, y)) < 1e-6), what + " is left as it is");
T.assert(Pixel.tile("000000 ffffff", (x, y) => { if (y < 0) throw new Error("no"); return y / 63; }).tones[63 * 64] === 1, "one that can't be asked beyond its edge too");
T.assert(new Set(Array.from({ length: 64 }, (_, i) => points(Pixel.tile("000000 ffffff", () => 0.5))[i * 4])).size === 2, "a tone between two colours is dithered");

// The scene moves, and fills its place.
const place = document.querySelector(".px-scene"), was = points(place).join();
T.assert(place.width === 320 && place.height === 112 && getComputedStyle(place).objectFit === "cover" && !points(place).some((v, i) => i % 4 === 3 && v !== 255), "the scene fills its place");
await T.until(() => points(place).join() !== was, 3000, "the scene moves");

// Saving: a click gives a real PNG, a moving picture all its frames side by side, Save all a ZIP that holds every file whole.
const click = HTMLAnchorElement.prototype.click, given = [];
HTMLAnchorElement.prototype.click = function () { given.push([this.download, this.href]); };
try {
  all[0].querySelector("button").click(); all[3].querySelector("button").click(); document.querySelector("header button").click();
} finally { HTMLAnchorElement.prototype.click = click; }
T.assert(given.map((g) => g[0]).join() === "owl.png,ghost.png,night-shift.zip", "the files' names: " + given.map((g) => g[0]).join());
const [owl, strip, zip] = await Promise.all(given.map(async (g) => { const b = await (await fetch(g[1])).arrayBuffer(); return { bytes: new Uint8Array(b), view: new DataView(b) }; }));
T.assert(owl.view.getUint32(0) === 0x89504e47 && owl.view.getUint32(16) === 32 && owl.view.getUint32(20) === 32, "a PNG of 32 x 32 points");
T.assert(strip.view.getUint32(16) === 256 && strip.view.getUint32(20) === 32, "the ghost's eight pictures side by side");
const pic = await createImageBitmap(new Blob([strip.bytes], { type: "image/png" })), third = Object.assign(document.createElement("canvas"), { width: 32, height: 32 });
third.getContext("2d").drawImage(pic, -64, 0);
T.assert(same(third, ghost.frames[2]) === 0, "its third one in the third place");
const end = zip.bytes.length - 22, count = zip.view.getUint16(end + 10, true), names = [];
T.assert(zip.view.getUint32(end, true) === 0x06054b50 && count === 8, "the ZIP lists eight files");
for (let i = 0, at = zip.view.getUint32(end + 16, true); i < count; i++) {
  const v = zip.view, crc = v.getUint32(at + 16, true), size = v.getUint32(at + 20, true), n = v.getUint16(at + 28, true), from = v.getUint32(at + 42, true), data = zip.bytes.subarray(from + 30 + n, from + 30 + n + size);
  let c = -1;
  for (const b of data) { c ^= b; for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1; }
  names.push(new TextDecoder().decode(zip.bytes.subarray(at + 46, at + 46 + n)));
  T.assert(v.getUint32(at, true) === 0x02014b50 && v.getUint32(from, true) === 0x04034b50 && ((c ^ -1) >>> 0) === crc && data[1] === 0x50, `${names[i]} lies whole in the ZIP`);
  at += 46 + n;
}
T.assert(names.join() === "owl.png,potion.png,lamp.png,ghost.png,coin.png,brick.png,cobble.png,lava.png", "all of them: " + names);

// A broken drawing leaves the others alone, and the console says which one and why.
const say = console.error, said = [], corner = document.createElement("div");
console.error = (...a) => said.push(a.join(" "));
const title = document.title;
document.title = "";
document.body.append(corner);
try {
  const made = Pixel.sheet({ title: "Odd ones", sprites: { good: sprites.owl, odd(p) { p.ball(2, 2, 20, 20, "mauvish"); }, empty(p) { p.dots([[3, 3]], "red"); }, off: [[20, 20], (p) => p.box(30, 4, 9, 9, "wood")] }, moving: { still(p) { p.ball(2, 2, 20, 20, "red"); }, cut: [[20, 20], (p, t) => { p.ball(2, 2, 14, 14, "red"); p.box(4, 30 + t * 8, 9, 9, "wood"); }], gone: [[20, 20], (p, t) => p.box(30 + t * 8, 4, 9, 9, "wood")] }, tiles: { torn: ["000000 ffffff", (x) => x / 0 * 0] } }, corner);
  T.assert(Object.keys(made.sprites).join() === "good" && corner.querySelectorAll("figure").length === 8 && corner.querySelectorAll("figure button").length === 1, "the good one is there with its button");
  T.assert(document.title === "Odd ones", "a page without a title gets the sheet's");
} finally { console.error = say; corner.remove(); document.title = title; }
T.assert(said.length === 7 && /"off".*nearly empty\. It's drawn as far as 39 x 13/.test(said[2]) && !/drawn as far/.test(said[1] + said[3]) && /"cut".*nothing moves\. It's drawn as far as 16 x 46, and its size is 20 x 20/.test(said[4]) && /"gone".*nearly empty\. It's drawn as far as 46 x 13/.test(said[5]), "what lies outside its picture is told: " + said.slice(2, 6).join(" | "));
T.assert(/picture "odd".*no colour "mauvish".*stone, iron/.test(said[0]) && /"empty".*nearly empty/.test(said[1]) && /"still".*nothing moves/.test(said[3]) && /"torn".*tone\(0, 0\) gives NaN/.test(said[6]), "what's said of them: " + said.join(" | "));

// Without a size a picture is 32 x 32, or as large as what's drawn in it when that goes well beyond; a size that's given stays.
const size = (v) => v.width + " x " + v.height, broad = (p) => p.box(2, 2, 50, 60, "wood");
T.assert([Pixel.sprite(broad), Pixel.sprite((p) => p.box(2, 2, 34, 28, "wood")), Pixel.sprite((p) => p.poly([[0, 0], [60, 0], [30, 9]], "red")), Pixel.sprite([20, 24], broad), Pixel.sprite(broad, { size: 48 })].map(size).join() === "53 x 63,32 x 32,61 x 32,20 x 24,48 x 48", "sizes nobody gave: " + [Pixel.sprite(broad), Pixel.sprite((p) => p.poly([[0, 0], [60, 0], [30, 9]], "red"))].map(size));
const falls = Pixel.moving((p, t) => p.box(2, 2 + t * 40, 10, 10, "wood"));
T.assert(size(falls) === "32 x 48" && falls.frames.every((c) => size(c) === "32 x 48") && size(Pixel.moving({ frames: 4, size: [16, 16] }, (p, t) => p.box(2, 2 + t * 40, 10, 10, "wood"))) === "16 x 16", "one size for all that a moving one draws: " + size(falls));

// A game that computes with w and h finds them, too: without them its things were nowhere, and no error said so.
const sizes = [Pixel.sprite([20, 24], sprites.owl), Pixel.moving({ size: [18, 12] }, moving.ghost), Pixel.tile(tiles.brick)].map((v) => [v.w, v.h, v.width, v.height].join());
T.assert(sizes.join(" ") === "20,24,20,24 18,12,18,12 64,64,64,64", "w and h: " + sizes);

// A page may ask whether the kit is there. As a const it wasn't found on window, and a game drew plain boxes in place of all its pictures without an error.
T.assert(window.Pixel && window.Pixel.make === Pixel.make, "window.Pixel isn't there");

// Several drawings in a list are the frames of a moving picture, in every place a picture can be written, and a frame can be had by its number.
const pose = (h) => (p) => p.box(2, 16 - h, 12, h, "teal"), three = [pose(4), pose(8), pose(12)], tall = (c) => { const d = c.getContext("2d").getImageData(8, 0, 1, c.height).data; let n = 0; for (let y = 0; y < c.height; y++) if (d[y * 4 + 3]) n++; return n; };
const strips = [Pixel.sprite(three, [16, 16]), Pixel.moving([16, 16], three), Pixel.make({ walk: [[16, 16], three] }).walk, Pixel.make({ sprites: { walk: [three, { size: 16, secs: 2 }] } }).walk];
T.assert(strips.every((m) => m.frames && m.frames.length === 3 && m.w === 16 && m.frames.map(tall).join() === "5,9,13"), "a list of drawings: " + strips.map((m) => m.frames ? m.frames.map(tall).join() : "a still"));
T.assert(strips[3].secs === 2, "its seconds: " + strips[3].secs);
const alone = Pixel.sprite([pose(6)], [16, 16]); T.assert(!alone.frames && tall(alone) === 7, "one drawing in a list is a still picture");
T.assert(Pixel.frame(strips[0], 1) === strips[0].frames[1] && Pixel.frame(strips[0], 4.7) === strips[0].frames[1] && Pixel.frame(strips[0], -1) === strips[0].frames[2] && Pixel.frame(alone, 3) === alone, "a frame by its number");

// Asked for a picture there isn't, the kit says so.
const noted = (f) => { try { f(); return ""; } catch (e) { return e.message; } }, g0 = document.createElement("canvas").getContext("2d");
T.assert(["draw", "stand", "fill"].every((k) => noted(() => Pixel[k](g0, sprites.none, 0, 0, 9, 9)) === `Pixel.${k}() got no picture: there is none by that name`) && /^Pixel\.three\(\) got no picture/.test(noted(() => Pixel.three({}, undefined))) && noted(() => Pixel.draw(g0, Pixel.sprite(sprites.owl), 0, 0)) === "", "a picture that isn't there: " + noted(() => Pixel.fill(g0, undefined, 0, 0, 9, 9)));

// Handed what a page's own list says of a picture, in place of the picture, it makes that, once.
{
  let calls = 0; const box = { size: [12, 9], draw(p) { calls++; p.box(1, 1, 10, 7, "red"); } }, mud = ["100804 503020", (x, y) => ((x >> 3) + (y >> 3)) % 2], hop = { size: [12, 9], frames: 2, draw(p, t) { p.box(1 + t * 8, 1, 4, 4, "teal"); } }, seen = (f) => { const c = document.createElement("canvas"); c.width = 64; c.height = 48; const g = c.getContext("2d"); f(g); return g.getImageData(0, 0, 64, 48).data.join(); };
  const real = [Pixel.sprite(box), Pixel.tile(mud), Pixel.moving(hop)]; calls = 0;
  T.assert(seen((g) => { for (let i = 0; i < 3; i++) Pixel.draw(g, box, 5, 5, 2); }) === seen((g) => Pixel.draw(g, real[0], 5, 5, 2)) && calls === 1, "a list's picture drawn: made " + calls + " times");
  T.assert(seen((g) => Pixel.stand(g, box, 30, 40, 2)) === seen((g) => Pixel.stand(g, real[0], 30, 40, 2)) && seen((g) => Pixel.fill(g, mud, 3, 3, 40, 30, 1)) === seen((g) => Pixel.fill(g, real[1], 3, 3, 40, 30, 1)) && seen((g) => Pixel.draw(g, hop, 0, 0, 2, false, .6)) === seen((g) => Pixel.draw(g, real[2], 0, 0, 2, false, .6)) && Pixel.frame(hop, 1).width === 12 && Pixel.frame(box) === Pixel.frame(box, 3), "a list's tile, one that stands, one that moves");
}

// The names a page has for colours count too, in a picture and in a tile's list; one that nobody knows is told.
const flat = (c) => (p) => p.box(2, 2, 20, 20, c), told0 = (f) => { try { f(); return ""; } catch (e) { return e.message; } };
T.assert(same(Pixel.sprite(flat("Crimson")), Pixel.sprite(flat("#dc143c"))) === 0 && same(Pixel.sprite(flat("rgb(220, 20, 60)")), Pixel.sprite(flat("dc143c"))) === 0 && same(Pixel.sprite(flat("tan")), Pixel.sprite(flat("navy"))) > 99, "crimson is a colour, and tan");
T.assert(same(Pixel.sprite(flat("#brass")), Pixel.sprite(flat("brass"))) === 0 && same(Pixel.sprite(flat("#Golden")), Pixel.sprite(flat("yellow"))) === 0, "a name with a code's mark before it");
// A colour that lets light through is set on its share of the points, flat, and gets no outline; what's left of none is nothing. A code with a digit too many counts as well.
T.assert(same(Pixel.sprite(flat("#dc143c8")), Pixel.sprite(flat("#dc143c"))) === 0, "a digit too many");
{
  const count = (c, w = 32) => { const d = c.getContext("2d").getImageData(0, 0, c.width, c.height).data, n = {}; for (let i = 0; i < d.length; i += 4) if (d[i + 3]) { const k = [...d.slice(i, i + 4)].join(); n[k] = (n[k] || 0) + 1; } return n; }, share = (c) => JSON.stringify(count(Pixel.sprite(flat(c))));
  T.assert(["#dc143c80", "rgba(220, 20, 60, 0.5)", "dc143c80"].every((c) => share(c) === '{"220,20,60,255":200}') && share("rgba(220, 20, 60, .25)") === '{"220,20,60,255":100}' && share("rgba(220, 20, 60, .96)") === '{"220,20,60,255":375}', "see-through colours: " + share("#dc143c80") + share("rgba(220, 20, 60, .25)"));
  T.assert(["transparent", "rgba(220, 20, 60, 0)", "#dc143c00"].every((c) => share(c) === "{}") && /no colour "rgba\(1, 2, 3, nan\)"/i.test(told0(() => Pixel.sprite(flat("rgba(1, 2, 3, NaN)")))), "a colour of which nothing is left, and one that is none");
  const ghost = count(Pixel.sprite((p) => p.ball(2, 2, 28, 28, "rgba(90, 200, 120, .5)"))), half = count(Pixel.sprite((p) => { p.box(4, 4, 8, 20, "red"); p.box(12, 4, 8, 20, "#ffffff80"); })), glow = (c) => Object.values(count(Pixel.sprite((p) => p.glow(16, 16, 14, c)))).reduce((a, b) => a + b, 0), marks = count(Pixel.sprite((p) => { p.line(2, 2, 29, 2, "#dc143c40"); p.dots([[5, 9], [6, 9]], "#dc143c40"); p.line(2, 20, 29, 20, "#dc143c00"); }));
  T.assert(Object.keys(ghost).length === 4 && !ghost["10,10,16,255"] && Math.abs(Object.values(ghost).reduce((a, b) => a + b, 0) - 308) < 12, "a ball that lets light through has its shades: " + JSON.stringify(ghost));
  const whole = count(Pixel.sprite((p) => p.ball(2, 2, 28, 28, "rgb(90, 200, 120)"))); T.assert(Object.entries(ghost).every(([k, n]) => Math.abs(n * 2 / whole[k] - 1) < .1), "and as many of each as a solid one: " + JSON.stringify([ghost, whole]));
  const veil = Object.values(count(Pixel.sprite((p) => p.poly([[4, 4], [28, 4], [28, 28], [4, 28]], "rgba(9, 200, 120, .25)")))).reduce((a, b) => a + b, 0), mist = Object.values(count(Pixel.sprite((p) => p.fade(4, 4, 24, 24, "rgba(9, 200, 120, .25)", .2, .8, "rgba(200, 200, 120, .25)")))).reduce((a, b) => a + b, 0); T.assert(veil === 144 && mist === 144, `a poly and a fade that let light through: ${veil}, ${mist}`);
  const dot = (c) => count(Pixel.sprite((p) => p.dots([[9, 9]], c))); T.assert(dot("#dc143c40")["10,10,16,255"] === 4 && Object.keys(dot("#dc143c00")).length === 0, "a dot has its outline: " + JSON.stringify([dot("#dc143c40"), dot("#dc143c00")]));
  const best = (c) => Math.max(...Object.keys(count(Pixel.sprite((p) => p.ball(2, 2, 28, 28, c)))).map((k) => +k.split(",")[0])); T.assert(best("#0a0612") < 30 && best("#3a2415") < 110 && best("#3a2415") > 80 && best("#c03a2b") === 224, "the light side of dark colours: " + ["#0a0612", "#3a2415", "#c03a2b"].map(best));
  const rows = (last) => { const d = Pixel.sprite((p) => p.fade(0, 0, 32, 32, "#c03a2b", .5, .5, last)).getContext("2d").getImageData(0, 0, 32, 32).data; return [0, 1, 2, 3].map((q) => { let n = 0; for (let i = q * 256; i < q * 256 + 256; i++) n += d[i * 4 + 3] > 0; return n; }); };
  T.assert(rows(null).join() === rows("transparent").join() && rows(null)[0] > 215 && rows(null)[3] < 41 && rows(null)[1] > rows(null)[2] && rows(undefined).join() === "256,256,256,256" && count(Pixel.sprite((p) => p.fade(4, 4, 24, 24, "teal")))["10,10,16,255"] === 96, "a fade into what's behind it: " + rows(null));
  T.assert(half["10,10,16,255"] === 46 && half["255,255,255,255"] === 80, "only what's solid has an outline: " + JSON.stringify(half));
  T.assert(glow("#ffcc0080") < glow("#ffcc00") * .75 && glow("#ffcc0080") > 40, `a weak glow: ${glow("#ffcc0080")} of ${glow("#ffcc00")}`);
  T.assert(marks["10,10,16,255"] > 50 && Object.entries(marks).reduce((n, [k, v]) => n + (k === "10,10,16,255" ? 0 : v), 0) === 30, "lines and dots in a picture are whole, or not there: " + JSON.stringify(marks));
}
T.assert(same(Pixel.tile("10203080 c0d0e0", (x) => x / 64), Pixel.tile("102030 c0d0e0", (x) => x / 64)) === 0, "in a tile, too");
T.assert(same(Pixel.tile("navy fff", (x) => x / 64), Pixel.tile("000080 ffffff", (x) => x / 64)) === 0, "a tile from navy to white");
const over = (x) => x / 64, four = Pixel.tile("24405c 5189ab 9ad0e4 eefaff", over);
T.assert(same(Pixel.tile("24405c", "5189ab", "9ad0e4", "eefaff", over), four) === 0 && same(Pixel.make({ tiles: { snow: ["24405c", "5189ab", "9ad0e4", "eefaff", over] } }).snow, four) === 0 && same(Pixel.tile(["24405c", "5189ab", "9ad0e4", "eefaff"], over), four) === 0, "a tile's colours one by one, or as a list of their own");
T.assert(same(Pixel.tile("ice", over), four) === 0 && same(Pixel.tile("snow", over), Pixel.tile("5a6478 98a2b3 d3d9de ffffff", over)) === 0 && same(Pixel.tile("c03a2b", over), Pixel.tile("ice", over)) > 99, "one colour gets its shades");
T.assert(/no colour "hurt": use stone, iron, .*black, or a code like #c03a2b$/.test(told0(() => Pixel.sprite(flat("hurt")))) && told0(() => Pixel.tile("000 hurt", () => 1)) === '"hurt" is no colour: write six digits, like c03a2b', "but hurt isn't: " + told0(() => Pixel.sprite(flat("hurt"))));

// A game gets its pictures by name from the same three lists, or from one of everything, and goes on when one of them breaks.
const heard = []; console.error = (...x) => heard.push(x.join(" "));
let set, mixed;
try {
  set = Pixel.make({ sprites: { owl: sprites.owl, door: [[24, 40], (p) => p.box(2, 2, 20, 36, "wood")], spark(p) { p.dots([[3, 3]], "yellow"); }, bad(p) { p.box(1, 1, 9, 9, "mauvish"); } }, moving: { ghost: moving.ghost, hop: [(p) => p.ball(2, 2, 12, 12, "black"), { frames: 3, size: [18, 20] }] }, tiles: { brick: tiles.brick, torn: ["000000 ffffff", () => NaN] } });
  mixed = Pixel.make({ owl: sprites.owl, door: [[24, 40], (p) => p.box(2, 2, 20, 36, "wood")], ghost: moving.ghost, bat: [{ frames: 4, size: [40, 20] }, (p, t) => p.ball(2, 2 + t * 6, 12, 12, "black")], brick: tiles.brick, made: Pixel.moving(moving.ghost), wall: Pixel.tile(tiles.brick), done: Pixel.sprite(sprites.owl) });
} finally { console.error = say; }
T.assert(Object.keys(set).join() === "owl,door,spark,bad,ghost,hop,brick,torn" && set.door.height === 40 && set.ghost.frames.length === 8 && set.brick.tones && same(set.owl, Pixel.sprite(sprites.owl)) === 0, "by name: " + Object.keys(set));
T.assert(heard.length === 2 && /picture "bad".*no colour "mauvish"/.test(heard[0]) && /tile "torn"/.test(heard[1]) && set.bad.width === 32 && set.torn.tones, "two that break are told, and something stands in their place: " + heard.join(" | "));
T.assert(set.hop.frames.length === 3 && set.hop.width === 18, "a pose that stands still is fine in a game");
// A thing is an object with its draw in it, or the older pair of what's said of it and the function: both give the same.
const wood = (p) => p.box(2, 2, 20, 36, "wood"), roll = (p, t) => p.ball(2, 2 + t * 6, 12, 12, "black"), stripes = (x) => x / 64, both = [
  Pixel.make({ door: { size: [24, 40], draw: wood }, bat: { frames: 4, secs: 2, size: [40, 20], draw(p, t) { roll(p, t); } }, wall: { colours: "102030 c0d0e0", tone(x, y) { return stripes(x); } }, floor: { colors: ["102030", "c0d0e0"], tone: stripes }, poses: { size: 16, draw: [(p) => p.box(1, 1, 4, 4, "red"), (p) => p.box(9, 1, 4, 4, "red")] } }),
  Pixel.make({ sprites: { door: [[24, 40], wood], poses: { size: 16, draw: [(p) => p.box(1, 1, 4, 4, "red"), (p) => p.box(9, 1, 4, 4, "red")] } }, moving: { bat: [{ frames: 4, secs: 2, size: [40, 20] }, roll] }, tiles: { wall: ["102030 c0d0e0", stripes], floor: [["102030", "c0d0e0"], stripes] } })];
T.assert(same(both[0].door, both[1].door) === 0 && both[0].door.height === 40 && both[0].bat.frames.length === 4 && both[0].bat.secs === 2 && both[0].bat.frames.every((f, i) => same(f, both[1].bat.frames[i]) === 0) && same(both[0].wall, both[1].wall) === 0 && same(both[0].floor, both[0].wall) === 0 && both.every((b) => b.poses.frames.length === 2 && b.wall.tones), "objects and pairs");
T.assert(Pixel.sprite({ frames: 3, draw: roll }).frames.length === 3, "one that has frames moves, whatever it's asked as");
T.assert(Pixel.sprite({ size: [9, 7], draw: wood }).w === 9 && Pixel.moving({ frames: 3, draw: roll }).frames.length === 3 && Pixel.tile({ colours: "000000 ffffff", tone: () => .5 }).tones, "by hand, too");
T.assert(!mixed.owl.frames && mixed.door.width === 24 && mixed.ghost.frames && mixed.bat.frames.length === 4 && mixed.bat.width === 40 && mixed.brick.tones && mixed.made.frames && mixed.wall.tones && mixed.done.width === 32, "one list of everything");

// A page that forgot to take the helpers out of the kit finds them by their names; what it has under such a name stays.
T.assert(window.cells === Pixel.cells && window.noise === Pixel.noise && window.bricks === Pixel.bricks && window.rand === Pixel.rand && window.TURN === Math.PI * 2, "the helpers by their plain names");
const kit = await (await fetch("pixel.js")).text(), mine = () => 7, theirs = window.rand;
window.rand = mine;
const first = window.Pixel; new Function(kit)(); T.assert(window.Pixel !== first && window.Pixel.make, "a second copy takes the first one's place"); window.Pixel = first;
T.assert(window.rand === mine, "a page's own rand stays");
window.rand = theirs;

// In a game that has a rand(a, b) or a noise of its own, a drawing gets the kit's all the same, and still finds what else the page has.
const frame = document.createElement("iframe"), answer = new Promise((ok) => addEventListener("message", (e) => ok(e.data), { once: true }));
frame.srcdoc = `<script src="${new URL("pixel.js", location.href)}"><\/script><script>
const said = []; console.error = (...x) => said.push(x.join(" "));
const noise = () => NaN, third = 1 / 3;
const ART = Pixel.make({
  sprites: { stars(p) { for (let i = 0; i < 9; i++) p.dots([[rand(i) * 30, rand(i + 50) * 30]], "white"); }, moss: p => { const q = cells(9, 9, 4); p.box(2, 2, 20, 20, "green"); p.dots([[4 + rand(q.id) * 9, 5]], "white"); } },
  tiles: { wall: ["000000 888888 ffffff", (x, y) => rand(cells(x, y, 5).id) * third + .5 * noise(x, y, 4)] } });
const rand = (a, b) => a + Math.random() * (b - a);
const LATE = Pixel.make({ bar(p) { p.box(0, 0, rand(20, 20), 4, "white"); } }), inner = (() => { const hue = "white"; return Pixel.sprite((p) => { noise(1, 1); p.box(2, 2, 12, 12, hue); }); })();
const spots = (c) => { const d = c.getContext("2d").getImageData(0, 0, c.width, c.height).data; let n = 0; for (let i = 0; i < d.length; i += 4) if (d[i] > 200 && d[i + 2] > 200) n++; return n; };
parent.postMessage({ said, stars: spots(ART.stars), moss: spots(ART.moss), bar: spots(LATE.bar), inner: spots(inner), tones: new Set(ART.wall.tones).size }, "*");
<\/script>`;
document.body.append(frame);
const theirGame = await answer;
frame.remove();
T.assert(!theirGame.said.length && theirGame.stars > 6 && theirGame.moss === 1 && theirGame.bar > 30 && theirGame.inner > 50 && theirGame.tones > 99, "the kit's own helpers in a game with a rand: " + JSON.stringify(theirGame));

// What breaks in a scene or a picture is told with the place in the file that called for it, and a shape asked of the kit itself with where shapes belong.
const told = [], nook = document.createElement("div"); console.error = (...x) => told.push(x.join(" ")); document.body.append(nook);
try { Pixel.sheet({ sprites: { bent() { sprites.owl({}); }, tinted(p) { sprites.owl(new Proxy(p, { get: (kit) => () => kit.box(1, 1, 9, 9, "mauvish") })); } }, scene(g) { Pixel.line(1, 2, 3, 4, "red"); if (g.getImageData(1, 2, 1, 1).data[3]) sprites.owl({}); } }, nook); } finally { console.error = say; nook.remove(); }
T.assert(told.length === 3 && /no colour "mauvish".* \(the page, line \d+, column \d+\)$/.test(told[1]) && /"bent" can't be drawn: p\.\w+ is not a function \(the page, line \d+, column \d+\)$/.test(told[0]) && /The scene can't be drawn: p\.\w+ is not a function \(the page, line \d+, column \d+\)$/.test(told[2]), told.join(" | "));
let alone0 = ""; try { Pixel.line(1, 2, 3, 4, "red"); } catch (e) { alone0 = e.message; }
T.assert(/^Pixel\.line\(\) isn't there: shapes belong in a picture, as p\.line\(…\) .* or in a scene/.test(alone0) && !("p" in window), "a shape asked for outside of any: " + alone0);

// Shapes straight into a scene: just as in a picture, wherever they lie, but without the outline.
{
  const field = (w, h) => { const c = document.createElement("canvas"); c.width = w; c.height = h; return c; }, data = (c) => c.getContext("2d").getImageData(0, 0, c.width, c.height).data;
  const shapes = { box: (p, x, y) => p.box(x, y, 11, 9, "red"), ball: (p, x, y) => p.ball(x, y, 21, 17, "teal"), tube: (p, x, y) => p.tube(x, y, 7, 20, "iron"), roof: (p, x, y) => p.roof(x, y, 20, 11, "wood"), poly: (p, x, y) => p.poly([[x + 9, y], [x + 21, y + 17], [x, y + 13]], "green", .3), line: (p, x, y) => p.line(x, y + 12, x + 19, y, "ice", 2, .6), dots: (p, x, y) => p.dots([[x, y], [x + 7, y + 3]], "white"), one: (p, x, y) => p.dots([x + 3, y + 1], "white"), fade: (p, x, y) => p.fade(x, y, 30, 22, "blue", .1, .8, "purple"), glow: (p, x, y) => p.glow(x + 9, y + 9, 9, "yellow") };
  for (const [name, draw] of Object.entries(shapes)) for (const [x, y] of [[13, 7], [22, 10], [-6, -3], [47, 30]]) {
    const A = data(Pixel.sprite((p) => draw(p, x, y), [64, 40])), c = field(64, 40), B = (draw(Pixel.on(c.getContext("2d")), x, y), data(c)); let lit = 0, wrong = 0;
    for (let i = 0; i < A.length; i += 4) { const rim = A[i + 3] && A[i] === 10 && A[i + 1] === 10 && A[i + 2] === 16; if (B[i + 3]) lit++; if (rim ? B[i + 3] : A[i] !== B[i] || A[i + 1] !== B[i + 1] || A[i + 2] !== B[i + 2] || A[i + 3] !== B[i + 3]) wrong++; }
    T.assert(wrong === 0 && (lit > 0 || x < 0), `p.${name} at ${x}, ${y} in a scene: ${wrong} points are wrong, ${lit} are there`);
  }
  const twin = ["box", "ball"].map((k) => { const c = field(24, 24); Pixel.on(c.getContext("2d"))[k](4, 4, 14, 14, "red"); return data(c).join(); }); T.assert(twin[0] !== twin[1], "a box and a ball of one size are two things");
  // what lets light through, in a scene: many small boxes side by side are one veil; a line and a dot let it through themselves
  const veil = (n) => { const c = field(64, 48), q = Pixel.on(c.getContext("2d")); for (let y = 3; y < 43; y += n) for (let x = 5; x < 45; x += n) q.box(x, y, n, n, "rgba(240, 180, 80, .3)"); return data(c); }, veils = [veil(40), veil(2), veil(1), veil(4)], set = (d) => { let n = 0; for (let i = 3; i < d.length; i += 4) n += d[i] === 255; return n; };
  T.assert(set(veils[0]) === 500 && veils.every((d) => d.join() === veils[0].join()), "a veil of boxes: " + veils.map(set));
  const thin = field(20, 20), q0 = Pixel.on(thin.getContext("2d")); q0.line(2, 5, 12, 5, "rgba(255, 255, 255, .5)"); q0.dots([[3, 9]], "#ffffff40"); q0.dots([[3, 12]], "#ffffff00"); q0.box(9, 9, 3, 3, "#ffffff00"); const D0 = data(thin); T.assert(Math.abs(D0[(5 * 20 + 4) * 4 + 3] - 128) < 3 && Math.abs(D0[(9 * 20 + 3) * 4 + 3] - 64) < 3 && D0.filter((v, i) => i % 4 === 3 && v).length === 12, "thin things in a scene: " + D0[(5 * 20 + 4) * 4 + 3]);
  const beams = ["yellow", "#f5c93b60"].map((c) => { const f = field(100, 60); Pixel.on(f.getContext("2d")).beam(12, 30, 96, 30, 40, c, .8); return data(f).filter((v, i) => i % 4 === 3 && v).length; }); T.assert(beams[1] < beams[0] * .6 && beams[1] > 50, "a weak beam: " + beams);
  // a shape that crosses itself is filled where a line from the point out of it meets an odd number of its edges
  const star = [0, 1, 2, 3, 4].map((i) => [24.3 + Math.sin(i * TURN * 2 / 5) * 21, 22.6 - Math.cos(i * TURN * 2 / 5) * 20]), s = field(48, 44), d = (Pixel.on(s.getContext("2d")).poly(star, "red"), data(s)); let off = 0, on = 0;
  for (let y = 0; y < 44; y++) for (let x = 0; x < 48; x++) { let odd = false; for (let a = 0, b = 4; a < 5; b = a++) if ((star[a][1] > y + .5) !== (star[b][1] > y + .5) && x + .5 < (star[b][0] - star[a][0]) * (y + .5 - star[a][1]) / (star[b][1] - star[a][1]) + star[a][0]) odd = !odd; on += odd; if (odd !== !!d[(y * 48 + x) * 4 + 3]) off++; }
  T.assert(on > 300 && off === 0, `a star: ${off} of ${on} points are wrong`);
  // drawn again and again, nothing is worked out twice, also when much else is drawn in between, and what hasn't been used for long is let go. No shape has a canvas of its own: a page given thousands of them loses them all
  const wide = field(320, 180), p = Pixel.on(wide.getContext("2d")), make = document.createElement, Kept = window.ImageData; let papers = 0, worked = 0; p.box(0, 0, 300, 150, "iron"); p.reflect(100, 60, 1); p.beam(9, 9, 200, 60);
  document.createElement = function (...a) { papers++; return make.apply(document, a); }; window.ImageData = class extends Kept { constructor(...a) { super(...a); worked++; } };
  try {
    const sky = () => { p.fade(0, 0, 320, 100, "blue", .1, .6); p.ball(40.5, 20, 30, 30, "bone"); }; sky(); worked = 0; for (let i = 0; i < 300; i++) { sky(); p.box(0, 0, 200 + i % 90, 150, ["red", "teal", "wood", "bone"][i % 4]); } const boxes = worked; sky(); worked = 0; sky(); const again = worked;
    p.box(1, 1, 5, 5, "purple"); for (let i = 0; i < 22000; i++) p.box(0, 0, 1 + i % 160, 1 + Math.floor(i / 160), "purple"); worked = 0; p.box(1, 1, 5, 5, "purple"); const gone = worked;
    worked = 0; for (let t = 0; t < 60; t++) { p.dots([[50, 50]], "white", .5 + .4 * Math.sin(t)); for (let i = 0; i < 100; i++) p.box(i * 3 + t, i, 3, 5, "teal"); for (let i = 0; i < 100; i++) p.line(i * 3 + t, i % 150, i * 3 + t + 3, i % 150 + 7, "ice", 1, .2 + .6 * Math.abs(Math.sin(t + i))); } const thin = worked;
    worked = 0; for (let t = 0; t < 60; t++) { for (let x = 0; x < 320; x += 4) p.box(x, 20 + Math.sin(t / 9 + x) * 7, 4, 16 + Math.sin(t / 7 + x) * 9, "teal"); p.beam(9, 9, 200, 60 + t); p.reflect(100, 60, t); } const lights = worked;
    T.assert(boxes <= 260 && again === 0 && gone === 1 && thin === 0 && lights < 700 && papers === 0, `kept shapes: ${boxes} worked out for 180 boxes, ${again} for a sky drawn before, ${gone} for a small one of long ago, ${thin} for rain and stars, ${lights} for 4800 strips of northern light; ${papers} canvases`);
  } finally { document.createElement = make; window.ImageData = Kept; }
  // a beam: narrow and strong at its lamp, wide and weak where it ends, nothing behind the lamp
  const b = field(100, 60), lit = (x0, x1, y0 = 0, y1 = 60) => { let n = 0; for (let y = y0; y < y1; y++) for (let x = x0; x < x1; x++) if (B[(y * 100 + x) * 4 + 3]) n++; return n; }; Pixel.on(b.getContext("2d")).beam(12, 30, 96, 30, 40, "yellow", .8); const B = data(b);
  T.assert(lit(0, 12) === 0 && lit(14, 24, 28, 32) > 26 && lit(14, 24, 0, 25) === 0 && lit(60, 70, 14, 24) > 10 && lit(60, 70, 0, 14) === 0 && lit(84, 94, 28, 32) < 14, `a beam: ${[lit(0, 12), lit(14, 24, 28, 32), lit(14, 24, 0, 25), lit(60, 70, 14, 24), lit(60, 70, 0, 14), lit(84, 94, 28, 32)]}`);
  // water: what stands above lies in it, upside down, and only there
  const w = field(60, 60), pw = Pixel.on(w.getContext("2d")); pw.fade(0, 30, 60, 30, "blue", .1, .1); pw.box(20, 24, 16, 6, "red"); pw.box(22, 2, 12, 5, "green"); pw.reflect(30, 24, 0, 1); const R = data(w), hue = (x, y) => { const i = (y * 60 + x) * 4, k = (y * 60 + 8 + x % 4) * 4; return R[i] > R[k] + 40 && R[i] > R[i + 1] + 20 ? "red" : R[i + 1] > R[k + 1] + 15 ? "green" : "water"; };
  T.assert(hue(28, 32) === "red" && hue(28, 40) === "water" && hue(50, 32) === "water" && [49, 50, 51, 52].some((y) => hue(28, y) === "green"), `a reflection: ${[hue(28, 32), hue(28, 40), hue(50, 32), hue(28, 49), hue(28, 50), hue(28, 51), hue(28, 52)]}`);
}

// One picture that fills the window moves by itself, on a wide screen without a margin and on a tall one whole.
{
  const page = (css) => { const f = document.createElement("iframe"); f.style.cssText = css + ";border:0;position:fixed;left:0;top:0;z-index:99"; // in view: Chrome lets others wait
    f.srcdoc = `<!doctype html><title></title><style>:root { --paper: #102030 }</style><script src="${new URL("pixel.js", location.href)}"><\/script><body><script>const said = []; console.error = (...x) => said.push(x.join(" "));
    const art = Pixel.scene({ title: "A pond", sprites: { duck: [[20, 14], (p) => p.ball(1, 1, 18, 12, "yellow")] }, moving: { fly(p, t) { p.box(4 + t * 20, 8, 4, 4, "red"); } }, tiles: { mud: ["100804 503020", () => .5] }, scene(g, t, art) { p.fade(0, 0, p.width, p.height, "teal"); Pixel.draw(g, art.duck, 40 + t * 60, 40, 1); Pixel.fill(g, art.mud, 0, 170, 320, 10, 1); } });
    let bare = ""; try { Pixel.scene({ sprites: {} }); } catch (e) { bare = e.message; }
    const cv = document.querySelector("canvas"), look = () => cv.getContext("2d").getImageData(0, 0, cv.width, cv.height).data.join(), r = cv.getBoundingClientRect(), one = look(); setTimeout(() => parent.postMessage({ said, bare, names: Object.keys(art).join(), size: [cv.width, cv.height], shown: [r.width, r.height, innerWidth, innerHeight], fit: getComputedStyle(cv).objectFit, moves: look() !== one, title: document.title, paper: getComputedStyle(document.body).backgroundColor, count: document.querySelectorAll("canvas").length, scrolls: document.documentElement.scrollHeight > innerHeight }, "*"), 400);<\/script>`; const got = new Promise((ok) => addEventListener("message", (e) => ok(e.data), { once: true })); document.body.append(f); return got.finally(() => f.remove()); };
  const wide = await page("width:640px;height:360px"), tall = await page("width:200px;height:420px"), told2 = JSON.stringify([wide, tall]);
  T.assert(!wide.said.length && wide.size.join() === "320,180" && wide.shown.join() === "640,360,640,360" && wide.fit === "cover" && wide.names === "duck,fly,mud" && wide.title === "A pond" && wide.paper === "rgb(16, 32, 48)" && wide.count === 1 && !wide.scrolls, "one that fills the window: " + told2);
  T.assert(wide.moves === !matchMedia("(prefers-reduced-motion: reduce)").matches && tall.fit === "contain" && /needs its scene/.test(wide.bare), "it moves, and is whole on a tall screen: " + told2);
}

// The page's colours: what can be read of a slip counts, and words and buttons stand out on a light page as on a dark one.
const root = document.documentElement, spot = document.createElement("div"), worn = root.getAttribute("style"), lum = (e, k) => { const [r, g, b] = getComputedStyle(e)[k].match(/[\d.]+/g).map((v) => (v / 255) ** 2.2); return 0.2126 * r + 0.7152 * g + 0.0722 * b; }, apart = (a, b) => (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
document.body.append(spot);
for (const [page, accent, button] of [["#1b1410", "#f0a martins", "rgb(255, 0, 170)"], ["#f3ead6", "#7a2e12", "rgb(122, 46, 18)"], ["#101418", "#20303a", "rgb(32, 48, 58)"], ["#fff", "nonsense", "rgb(255, 180, 74)"]]) {
  root.removeAttribute("style"); root.style.setProperty("--paper", page); root.style.setProperty("--accent", accent);
  Pixel.sheet({ title: "Colours", sprites: { owl: sprites.owl }, moving: { ghost } }, spot);
  const day = lum(document.body, "backgroundColor") > 0.2;
  T.assert(apart(lum(spot.querySelector("figcaption span"), "color"), lum(document.body, "backgroundColor")) > 4.5 && getComputedStyle(root).colorScheme === (day ? "light" : "dark"), `${page}: "moves" can be read, and its bars go with it`);
  const top = spot.querySelector("header button"), small = spot.querySelector("figure button"), h1 = spot.querySelector("h1"), under = lum(document.body, "backgroundColor");
  T.assert(getComputedStyle(top).backgroundColor === button, `${accent}: ${getComputedStyle(top).backgroundColor}`);
  T.assert(apart(lum(top, "color"), lum(top, "backgroundColor")) > 4 && apart(lum(h1, "color"), under) > 7 && apart(lum(small, "color"), under) >= 3, `${page} with ${accent}: its words can be read`);
  spot.textContent = "";
}
root.removeAttribute("style"); root.style.setProperty("--ink", "rgb(1, 2, 3)"); Pixel.sheet({ sprites: { owl: sprites.owl } }, spot);
T.assert(getComputedStyle(spot.querySelector("h1")).color === "rgb(1, 2, 3)", "a page's own colour for its words stays");
spot.remove(); root.setAttribute("style", worn);

// Colours by other names, by a code, and ones of your own.
const main = (c) => { const d = points(Pixel.sprite((p) => p.poly([[0, 0], [32, 0], [32, 32], [0, 32]], c, 2 / 3))); return [d[0], d[1], d[2]].join(); };
T.assert(main("gold") === main("yellow") && main("Brown") === main("wood") && main("#c03a2b") === "192,58,43", "colours by other names and by a code");
// A name of several words is what's known of it, mixed, and bent by words like dark, pale or warm; one with nothing in it that's known is told.
for (const [name, is] of [["stone-dark", "70,77,92"], ["pinkish-white", "214,158,183"], ["bluish grey", "89,120,166"], ["warm white", "218,200,182"], ["stormRock", main("stone")], ["old Brass", main("brass")], ["dark-grey", main("stone-dark")], ["dark", main("black")], ["darkgrey", main("iron")], ["the crimson one", main("crimson")]]) T.assert(main(name) === is, `the colour "${name}": ${main(name)}`);
T.assert(same(Pixel.sprite(flat("stormRock")), Pixel.sprite(flat("stone"))) === 0 && ["dead tree", "hurt", "dark one", undefined].every((c) => /no colour/.test(told0(() => Pixel.sprite(flat(c))))), "with its own shades, and a tree is no colour");
T.assert(JSON.stringify([...points(Pixel.tile("stone, brick", (x) => (x < 32 ? 0 : 1)))].filter((_, i) => i < 3 || (i > 159 && i < 163))) === "[115,125,140,160,74,52]", "names in a tile's list");
const mossy = main("dark moss"); Pixel.colour("moss", "101a0c 2c4a1e 5a8a34 a8d060");
T.assert(main("moss") === "90,138,52" && mossy === main("dark green") && main("dark moss") === "56,84,41", "a colour of your own: " + main("dark moss"));
let why = "";
try { Pixel.colour("two", "101a0c 2c4a1e"); } catch (e) { why = e.message; }
T.assert(/needs four shades.*got 2/.test(why), "what a colour of your own needs is said: " + why);
const ownBall = points(Pixel.sprite((p) => p.ball(2, 2, 28, 28, "#3a7bd5"))), tints = new Set();
for (let i = 0; i < ownBall.length; i += 4) if (ownBall[i + 3]) tints.add(ownBall.slice(i, i + 3).join());
T.assert(tints.size === 5, "a code gets its four shades: " + tints.size);

// In a game's canvas: in its place, sharp, turned round, and tiles that join wherever they begin.
const g = Object.assign(document.createElement("canvas"), { width: 200, height: 200 }).getContext("2d"), at = (x, y) => [...g.getImageData(x, y, 1, 1).data].join();
const mark = Pixel.sprite((p) => p.box(0, 0, 8, 8, "red"), [16, 8]);
Pixel.draw(g, mark, 10, 20, 5); Pixel.draw(g, mark, 10, 80, 5, true);
T.assert(at(9, 21).endsWith(",0") && at(12, 22) === at(14, 24) && !at(12, 22).endsWith(",0") && at(70, 22).endsWith(",0"), "it stands at its place, five times as large, sharp");
T.assert(at(20, 82).endsWith(",0") && at(88, 82) === at(12, 22), "turned round it looks the other way");
g.clearRect(0, 0, 200, 200);
const low = Pixel.sprite((p) => { p.glow(16, 16, 15, "yellow"); p.box(12, 6, 8, 12, "red"); });
Pixel.stand(g, low, 100, 150, 4);
const rows = [...Array(200).keys()].filter((y) => !at(100, y).endsWith(",0") && at(100, y) !== "245,201,59,255"), edges = [...Array(200).keys()].filter((x) => at(x, 120) === "10,10,16,255");
T.assert(low.feet === 19 && Math.max(...rows) === 149 && Math.min(...edges) + Math.max(...edges) === 199, `its feet are on the ground, its middle where it was said: ${low.feet}, ${Math.max(...rows)}, ${Math.min(...edges)}, ${Math.max(...edges)}`);
const hop = Pixel.moving((p, t) => p.ball(8, t < 0.5 ? 4 : 14, 12, 12, "green"));
T.assert(hop.feet === 27, "one that hops stands where it's lowest: " + hop.feet);
g.clearRect(0, 0, 200, 200);
const wall = Pixel.tile(tiles.brick); Pixel.fill(g, wall, 0, 120, 100, 80, 2); Pixel.fill(g, wall, 100, 120, 100, 80, 2);
const whole = Object.assign(document.createElement("canvas"), { width: 200, height: 200 }).getContext("2d"); Pixel.fill(whole, wall, 0, 120, 200, 80, 2);
T.assert(g.getImageData(0, 120, 200, 80).data.join() === whole.getImageData(0, 120, 200, 80).data.join(), "two rectangles side by side join");

// As a texture for three.js (a stand-in for it: only what's set matters here).
const THREE = { CanvasTexture: class { constructor(c) { this.image = c; this.repeat = { set: (a, b) => (this.times = [a, b]) }; } }, RepeatWrapping: 1000, NearestFilter: 1003, NearestMipmapLinearFilter: 1005, SRGBColorSpace: "srgb" };
const bars = points(Pixel.bumps(Pixel.tile("000000 ffffff", (x) => (x % 16 < 8 ? 0.2 : 0.8)))), tilt = (x) => bars[(5 * 64 + x) * 4];
T.assert(tilt(8) < 110 && tilt(16) > 145 && Math.abs(tilt(4) - 128) < 3, `bumps lean away from their light side: ${tilt(8)}, ${tilt(4)}, ${tilt(16)}`);
const map = Pixel.three(THREE, wall, 6, 3), deep = Pixel.three(THREE, Pixel.bumps(wall), 6, 3), blue = points(deep.image);
T.assert(map.image === wall && map.times.join() === "6,3" && map.wrapS === 1000 && map.wrapT === 1000 && map.magFilter === 1003 && map.colorSpace === "srgb", "a tile as a texture");
T.assert(deep.magFilter === undefined && deep.colorSpace === undefined && blue[2] > 120 && new Set(blue).size > 40, "and its bumps, which are no colours");
