// The app's layering, held over every .ts file under src/app (.agents/docs/conventions.md, "Open/closed"):
//
// - shared/ and core/ import nothing from features/: they are what features are built on.
// - A feature reaches another only through that feature's entry points (ENTRY below), never its
//   internals. A file another feature needs that is not an entry point belongs in shared/ or core/.
// - The generated protocol types (core/protocol/generated/) are imported by core/protocol alone;
//   everything else takes them from core/protocol/nocturn-protocol.ts, which adds the unions over them.
//
// What breaks a rule today is in ALLOWED with its reason; an entry that no longer occurs fails, so the
// list only shrinks. Run by `npm run lint:imports`.
import { readdirSync, readFileSync } from 'node:fs';
import { dirname, join, normalize, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

/** The files of a feature that other features may import, and why each is one. */
const ENTRY = {
  'features/voice/voice.service': 'the spoken session is app-wide: chat, home and approvals show and answer it',
  'features/approvals/words': 'how an ask is worded; an inbox row says it in the same words',
  'features/chat/chat.page': 'an agent run is a chat, shown read-only (automations/run.page.ts)',
  'features/pair/pair.page': 'discovering a daemon ends in pairing with it',
  'features/permissions/permission-model':
    "how the tree is read and a cell drawn; an extension's page lists its tools with their cells as the tree does",
};

/** "<importer> -> <import>", both relative to src/app without the extension, and why it stands. */
const ALLOWED = {
  'core/demo/data/voice -> features/voice/voice.contract':
    'the demo daemon speaks the voice contract the generated protocol does not carry yet',
  'core/demo/data/automations.spec -> features/automations/automations.model':
    "the spec checks that the demo's agents fold into the page's model",
};

const IMPORT =
  /(?:^|[\n;])\s*(?:import|export)\b[^'"`;]*?\bfrom\s*['"]([^'"]+)['"]|\bimport\(\s*['"]([^'"]+)['"]\s*\)|(?:^|[\n;])\s*import\s*['"]([^'"]+)['"]/g;

/** The relative imports of a source text, as written. */
function importsOf(text) {
  return [...text.matchAll(IMPORT)].map((m) => m[1] ?? m[2] ?? m[3]).filter((s) => s.startsWith('.'));
}

/** What rule, if any, an import from `from` to `to` breaks (both relative to src/app, no extension). */
export function broken(from, to) {
  const area = (p) => (p.startsWith('features/') ? p.split('/').slice(0, 2).join('/') : p.split('/')[0]);
  if (to.startsWith('core/protocol/generated/') && !from.startsWith('core/protocol/')) {
    return 'takes the generated protocol types directly: import them from core/protocol/nocturn-protocol';
  }
  if (!to.startsWith('features/')) return undefined;
  if (from.startsWith('shared/') || from.startsWith('core/')) {
    return `${area(from)}/ is below the features and imports none of them`;
  }
  if (from.startsWith('features/') && area(from) !== area(to) && !(to in ENTRY)) {
    return `reaches into ${area(to)}: import its entry point, or move what both need to shared/`;
  }
  return undefined;
}

// The scanner is checked before it is trusted.
const fixture = [
  "import { A } from '../../features/x/a';",
  "import type {\n  B,\n} from './b';",
  "export * from './c';",
  "const p = () => import('../d').then((m) => m.D);",
  "import './e';",
].join('\n');
const seen = importsOf(fixture);
const expected = ['../../features/x/a', './b', './c', '../d', './e'];
if (seen.join() !== expected.join()) {
  console.error(`no-layer-imports: the pattern reads ${JSON.stringify(seen)}, not ${JSON.stringify(expected)}`);
  process.exit(1);
}
for (const [from, to] of [
  ['shared/ui/button', 'features/chat/chat.page'],
  ['core/services/chat.service', 'features/chat/chat.contract'],
  ['features/inbox/inbox.page', 'features/chat/components/step'],
  ['features/inbox/inbox.page', 'core/protocol/generated/view'],
]) {
  if (!broken(from, to)) {
    console.error(`no-layer-imports: ${from} -> ${to} passes, and must not`);
    process.exit(1);
  }
}

const app = fileURLToPath(new URL('../src/app', import.meta.url));
const files = readdirSync(app, { recursive: true }).filter((f) => f.endsWith('.ts'));

const problems = [];
const used = new Set();
let read = 0;
for (const file of files) {
  const text = readFileSync(join(app, file), 'utf8');
  if (text) read++;
  const from = file.replace(/\.ts$/, '').split('\\').join('/');
  for (const spec of importsOf(text)) {
    const to = relative(app, normalize(join(app, dirname(file), spec)))
      .split('\\')
      .join('/');
    const why = broken(from, to);
    if (!why) continue;
    const key = `${from} -> ${to}`;
    if (key in ALLOWED) {
      used.add(key);
      continue;
    }
    problems.push(`app/${file}: imports ${spec}, which ${why}`);
  }
}
// A sweep that silently reads nothing is the failure mode this script exists to avoid.
if (read < 200) problems.push(`read only ${read} non-empty files under src/app: the sweep is not looking`);
for (const key of Object.keys(ALLOWED)) {
  if (!used.has(key)) problems.push(`ALLOWED lists ${key}, which no longer occurs: remove it`);
}
for (const entry of Object.keys(ENTRY)) {
  if (!files.some((f) => f.replace(/\.ts$/, '') === entry)) problems.push(`ENTRY lists ${entry}, which does not exist`);
}

if (problems.length) {
  console.error(problems.join('\n'));
  process.exit(1);
}
