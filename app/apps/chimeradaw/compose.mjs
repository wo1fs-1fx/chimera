// Writes a song with chimeraDAW's own composer, in the JavaScript that comes with macOS (jsc), and prints the
// message that puts it in the app. chimeradaw.py gives it the app's folder, what the app knows (its instruments,
// devices and sounds) in a file, and what was asked for.
const [web, knows, asked] = arguments;
const maker = await import(`${web}/js/maker.js`), score = await import(`${web}/js/score.js`);
const app = JSON.parse(readFile(knows)), ask = JSON.parse(asked);
const byName = (list) => new Map(list.map((t) => [t.name, t]));
const state = maker.fresh(ask.seed);
state.style = ask.style;
state.dials.length = ask.length;
const song = score.compose({ lib: app.lib.filter(score.isOurs), types: byName(app.types), devs: byName(app.devices) }, state, ask.tempo, null);
state.picks = song.picks;
print(JSON.stringify({ c: 'make', fresh: 1, force: [], state: JSON.stringify(state), called: '', why: '',
  song: { title: song.title, bpm: ask.tempo, swing: 0.5, sec: song.sec, tracks: song.tracks, out: song.out } }));
