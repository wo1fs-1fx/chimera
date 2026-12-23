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
const plain = (s) => String(s).toLowerCase().replace(/[^a-z0-9]/g, '');
const colour = looks.filter((l) => l.kind === 'creative');

const lookNamed = (name) => looks.find((l) => plain(l.name) === plain(name) || plain(l.id) === plain(name));
function toolNamed(name) {
  const n = plain(name);
  return tools.find((t) => plain(t.type) === n || plain(t.name) === n)
    || tools.find((t) => n.length > 3 && (plain(t.name).includes(n) || n.includes(plain(t.name))));
}
const names = () => `Looks: ${colour.map((l) => l.name).join(', ')}.\nTools: ${tools.map((t) => t.name).join(', ')}.`;

// "film grain 30%" is a name and how much of it.
function named(words) {
  const m = /^(.*?)[\s:=]+([+-]?\d+(?:\.\d+)?)\s*(%?)$/.exec(words.trim());
  if (!m) return { name: words.trim(), amount: null };
  return { name: m[1], amount: m[3] || Math.abs(Number(m[2])) > 1 ? Number(m[2]) / 100 : Number(m[2]), as: Number(m[2]) };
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

const { formatOf, readImageFile, writeImageFile } = await load('file-editor.mjs');
if (!existsSync(ask.picture) || !formatOf(ask.picture)) answer({ ok: false, error: 'It opens PNG, JPEG and TIFF pictures.' });
const notes = [], stack = [];
for (const words of String(ask.look).split(/[,;+\n]/).filter((s) => s.trim())) {
  const { name, amount, as } = named(words);
  const look = lookNamed(name);
  if (look) {
    stack.push({ type: 'lut', stage: 'post', params: { lut: { builtin: look.id, v: look.v, title: look.name }, strength: amount === null ? 1 : Math.min(1, Math.max(0, amount)) } });
    continue;
  }
  const tool = toolNamed(name);
  if (!tool) { notes.push(`There's no "${name}", so it was left out.`); continue; }
  const params = {}, p = main(tool);
  if (amount !== null && p) {
    const want = p.max > 1 && as !== undefined && !/%/.test(words) ? as : p.max > 1 ? p.min + (p.max - p.min) * amount : amount;
    params[p.key] = Math.min(p.max, Math.max(p.min, want));
  }
  stack.push({ type: tool.type, params });
}
const { look, warnings } = engine.look.normalize({ name: 'Look', tools: stack });
const on = engine.look.allTools(look).filter(engine.look.isActiveTool);
for (const t of engine.look.allTools(look)) if (!on.includes(t)) notes.push(`${engine.getTool(t.type).name} changes nothing without an amount: "${engine.getTool(t.type).name} 40%".`);
if (!on.length) answer({ ok: false, error: `Nothing was put on it. ${notes.join(' ')} ${names()}` });
const { image, meta } = readImageFile(ask.picture);
writeImageFile(ask.new, renderImage(engine, image, look, { bake: true }), { ...meta, format: formatOf(ask.new) });
answer({ ok: true, say: `Put on it: ${on.map((t) => `${engine.getTool(t.type).name} (${engine.look.toolSummary(t)})`).join(', ')}.`, notes: [...notes, ...warnings] });
