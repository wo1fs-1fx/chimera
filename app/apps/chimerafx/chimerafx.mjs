// chimeraFX for Chimera: puts looks on a picture with the engine of the ChimeraFX Studio that's installed, in Node,
// with no window. One JSON object comes in on the standard input and one goes out (apps/README.md):
//   {"action": "looks", "look": "film grain"}   the names there are, or what one of them can be set to
//   {"action": "apply", "picture": "/a/b.jpg", "look": "golden hour, film grain 30%", "new": "/out/b-look.png"}
import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

const ask = JSON.parse(readFileSync(0, 'utf8'));
const answer = (o) => { console.log(JSON.stringify(o)); process.exit(o.ok ? 0 : 1); };
const craft = join(ask.app, 'Contents', 'Resources', 'chimerafx', 'craft');
const load = (f) => import(pathToFileURL(join(craft, f)));

const { loadEngine, renderImage } = await load('render.mjs');
const engine = loadEngine();
const tools = engine.listTools();
const looks = engine.lutLibrary.list();
const plain = (s) => String(s).toLowerCase().replace(/\band\b/g, '').replace(/[^a-z0-9]/g, ''); // teal and orange is Teal & Orange
const colour = looks.filter((l) => l.kind === 'creative');

const lookNamed = (name) => looks.find((l) => plain(l.name) === plain(name) || plain(l.id) === plain(name));
function toolNamed(name) {
  const n = plain(name);
  return tools.find((t) => plain(t.type) === n || plain(t.name) === n)
    || tools.find((t) => n.length > 3 && (plain(t.name).includes(n) || n.includes(plain(t.name))));
}
const names = () => `Looks: ${colour.map((l) => l.name).join(', ')}.\nTools: ${tools.map((t) => t.name).join(', ')}.`;

// "film grain 30%", "30% film grain" and "film grain at strength 0.3" are a name and how much of it.
function named(words) {
  const s = words.replace(/[()]/g, ' ').replace(/\b(at|strength|amount|intensity|opacity)\b/gi, ' ').replace(/\s+/g, ' ').trim();
  const after = /^(.*?)[\s:=]*([+-]?\d+(?:\.\d+)?)\s*(%?)$/.exec(s), before = /^([+-]?\d+(?:\.\d+)?)\s*%\s*(.+)$/.exec(s);
  if (lookNamed(s) || !after && !before) return { name: s };
  const [name, n, percent] = after ? [after[1], Number(after[2]), !!after[3]] : [before[2], Number(before[1]), true];
  return { name, n, percent, part: percent || Math.abs(n) > 1 ? n / 100 : n, more: /[+-][\d.]+\s*%?$/.test(s) };
}

if (ask.action === 'looks') {
  if (!ask.look) answer({ ok: true, say: names() });
  const { name } = named(String(ask.look).split(',')[0]);
  const look = lookNamed(name);
  if (look) answer({ ok: true, say: `${look.name} is a look: apply it as it is, or with how strong, like "${look.name} 60%".` });
  const tool = toolNamed(name);
  if (!tool) answer({ ok: false, error: `There's no "${name}". ${names()}` });
  const set = tool.params.map((p) => (p.type === 'number' ? `${p.key} ${p.min} to ${p.max} (${p.default})` : p.options ? `${p.key} ${p.options.map((o) => o.value).join(' or ')}` : p.key));
  answer({ ok: true, say: `${tool.name}: ${tool.description} An amount after its name sets ${main(tool) ? main(tool).key : 'nothing'}. It has: ${set.join(', ')}.` });
}

// The one setting an amount after a tool's name is for.
function main(tool) {
  const often = ['amount', 'strength', 'intensity', 'density', 'stops'];
  return tool.params.find((p) => often.includes(p.key) && p.type === 'number') || tool.params.find((p) => p.type === 'number');
}

// What an amount means for a setting: a number that's in its range is in the tool's own unit, any other and a
// percentage a part of that range, the way the tool goes by itself (a vignette darkens). Where 1 is how the picture
// is, "+20%" and "-20%" are from there.
function setting(p, { part, n, percent, more }) {
  const own = !percent && Math.abs(n) <= Math.max(p.max, -p.min);
  if (p.default === 1 && p.max > 1) return (more ? 1 : 0) + (own ? n : part);
  if (own) return n;
  if (p.min >= 0) return p.min + (p.max - p.min) * part;
  const way = p.default < 0 ? -Math.abs(part) : part;
  return way < 0 ? way * -p.min : way * p.max;
}

// The things asked for, one by one. An "and" is between two of them, or in the name of one.
function eachOf(words) {
  for (const { name } of [...looks, ...tools]) {
    const parts = name.split(/\s*(?:[&/]|\band\b)\s*/i);
    if (parts.length < 2) continue;
    const whole = parts.map((p) => p.replace(/[^\w\s]/g, '\\$&')).join('\\s*(?:[&/+]|\\band\\b)\\s*');
    words = words.replace(new RegExp(`(?<!\\w)${whole}(?!\\w)`, 'gi'), () => parts.join(' & '));
  }
  return words.split(/[,;\n]|\s\+\s|\band\b/).filter((s) => s.trim()).map(named);
}

const { formatOf, readImageFile, writeImageFile } = await load('file-editor.mjs');
if (!existsSync(ask.picture) || !formatOf(ask.picture)) answer({ ok: false, error: 'It opens PNG, JPEG and TIFF pictures.' });
const notes = [], stack = [], asked = [];
for (const x of eachOf(String(ask.look))) {
  if (!x.name && asked.length) Object.assign(asked[asked.length - 1], { ...x, name: asked[asked.length - 1].name }); // "golden hour, strength 60%"
  else asked.push(x);
}
for (const x of asked) {
  const { name } = x, some = x.n !== undefined, look = lookNamed(name);
  if (look) {
    stack.push({ type: 'lut', stage: 'post', params: { lut: { builtin: look.id, v: look.v, title: look.name }, strength: some ? Math.min(1, Math.max(0, x.part)) : 1 } });
    continue;
  }
  const tool = toolNamed(name);
  if (!tool) { notes.push(`There's no "${name}", so it was left out.`); continue; }
  const p = main(tool);
  stack.push({ type: tool.type, params: some && p ? { [p.key]: Math.min(p.max, Math.max(p.min, setting(p, x))) } : {} });
}
const { look, warnings } = engine.look.normalize({ name: 'Look', tools: stack });
const on = engine.look.allTools(look).filter(engine.look.isActiveTool);
for (const t of engine.look.allTools(look)) if (!on.includes(t)) notes.push(`${engine.getTool(t.type).name} changes nothing without an amount: "${engine.getTool(t.type).name} 40%".`);
if (!on.length) answer({ ok: false, error: `Nothing was put on it. ${notes.join(' ')} ${names()}` });
const { image, meta } = readImageFile(ask.picture);
writeImageFile(ask.new, renderImage(engine, image, look, { bake: true }), { ...meta, format: formatOf(ask.new) });
answer({ ok: true, say: `Put on it: ${on.map((t) => `${engine.getTool(t.type).name} (${engine.look.toolSummary(t)})`).join(', ')}.`, notes: [...notes, ...warnings] });
