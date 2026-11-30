// The glyphs a widget template may name are Lucide's icons, all of them, by name. The app loads one
// when a glance names it (shared/blocks/glyphs.ts: public/glyphs/<name>.json, fetched once), and the
// daemon holds a template's words to the same list (internal/widget/lucide_icons.txt, embedded).
// Both are written here from the icon package the app depends on, @lucide/angular:
//
//   node scripts/lucide-glyphs.mjs          writes them
//   node scripts/lucide-glyphs.mjs --check  fails when either is not what the package has
//
// Run it after a change of the package's version. TestLucideList_IsCurrent (internal/widget) holds the
// daemon's list to the same package and to public/glyphs.
import { mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const dir = join(root, 'public', 'glyphs');
const list = join(root, '..', 'internal', 'widget', 'lucide_icons.txt');

await import('@angular/compiler');
const { icons } = await import('@lucide/angular');

/** name -> the icon's drawing: the shapes, without the keys the component tracks them by. An icon is
    known by its name and by the names it had before (Lucide's aliases: `triangle-alert` is the
    canonical `triangle-exclamation-point`), each its own file. */
const byName = new Map();
const drawn = (c) =>
  JSON.stringify(
    c.icon.node.map(([tag, attrs]) => [tag, Object.fromEntries(Object.entries(attrs).filter(([k]) => k !== 'key'))]),
  );
for (const c of Object.values(icons)) byName.set(c.icon.name, drawn(c));
for (const c of Object.values(icons)) for (const n of c.icon.aliases ?? []) if (!byName.has(n)) byName.set(n, drawn(c));
const names = [...byName.keys()].sort();

if (process.argv.includes('--check')) {
  const have = readdirSync(dir)
    .filter((f) => f.endsWith('.json'))
    .map((f) => f.slice(0, -5))
    .sort();
  const listed = readFileSync(list, 'utf8').split('\n').filter(Boolean);
  const same = (a, b) => a.length === b.length && a.every((n, i) => n === b[i]);
  const files = names.every((n) => readFileSync(join(dir, `${n}.json`), 'utf8') === byName.get(n) + '\n');
  if (!same(names, have) || !same(names, listed) || !files) {
    console.error('glyphs are not what @lucide/angular has: run `node scripts/lucide-glyphs.mjs`');
    process.exit(1);
  }
  console.log(`${names.length} glyphs, current`);
} else {
  rmSync(dir, { recursive: true, force: true });
  mkdirSync(dir, { recursive: true });
  for (const [name, json] of byName) writeFileSync(join(dir, `${name}.json`), json + '\n');
  writeFileSync(list, names.join('\n') + '\n');
  console.log(`${names.length} glyphs written`);
}
