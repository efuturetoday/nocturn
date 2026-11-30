// One page body (.agents/docs/app-design/a-spec.md, "Page body"): a page's content column is
// n-page-body (src/app/shared/ui/page-body.ts), whose style is the one place the column's geometry
// is written. Held over src/app:
//
// - no style but the block's reads the reading measure (`var(--n-measure)`), in a .scss file or a
//   TypeScript string;
// - no style rule lays out a column of its own: centred by an auto margin and padded by the gutter;
// - every page (a routed component, any component of a `*.page.ts` file, the voice screen) has an
//   `n-page-body` in its template.
//
// What breaks a rule today is in ALLOWED with its reason; an entry that no longer occurs fails, so the
// list only shrinks. Run by `npm run lint:styles`.
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const BLOCK = 'shared/ui/page-body.scss';

/** "<file relative to src/app>: <rule>" and why it stands. */
const ALLOWED = {
  'shared/conversation/scroll-end.scss: measure':
    "the key stands outside the column, over the content, at the column's text edge, which it computes",
  'dev/ui-gallery.page.scss: measure': "the frame stands in for a sheet's modal, which the theme stops at the measure",
  'features/shell/shell.page.ts ShellPage: no page body':
    'the shell holds the drawer and the outlet the pages stand in; it has no content column of its own',
};

const MEASURE = /var\(\s*--n-measure\s*\)/;
const CENTRED = /(^|[\s;{])margin(-inline)?\s*:\s*([^;]*\s)?auto\s*(;|$)/m;
const GUTTER_INLINE =
  /(^|[\s;{])padding\s*:\s*[^;]*var\(--n-gutter\)|(^|[\s;{])padding-(inline|left|right|inline-start|inline-end)\s*:\s*var\(--n-gutter\)/m;

// The patterns are checked before they are trusted.
const selfTest = [
  [MEASURE.test('max-width: var(--n-measure);'), 'MEASURE misses the measure'],
  [!MEASURE.test('max-width: var(--n-measure-prose);'), 'MEASURE takes the prose measure'],
  [!MEASURE.test('max-width: var(--n-measure-wide);'), 'MEASURE takes the wide measure'],
  [CENTRED.test('\n  margin: 0 auto;\n'), 'CENTRED misses margin: 0 auto'],
  [CENTRED.test('\n  margin-inline: auto;\n'), 'CENTRED misses margin-inline: auto'],
  [!CENTRED.test('\n  margin-inline-start: auto;\n'), 'CENTRED takes a push to one side'],
  [GUTTER_INLINE.test('\n  padding: 0 var(--n-gutter) var(--n-space-8);\n'), 'GUTTER_INLINE misses the shorthand'],
  [GUTTER_INLINE.test('\n  padding-inline: var(--n-gutter);\n'), 'GUTTER_INLINE misses padding-inline'],
];
for (const [ok, what] of selfTest) {
  if (!ok) {
    console.error(`one-page-body: ${what}`);
    process.exit(1);
  }
}

const app = fileURLToPath(new URL('../src/app', import.meta.url));
const files = readdirSync(app, { recursive: true }).filter((f) => /\.(ts|scss)$/.test(f) && !/\.spec\.ts$/.test(f));
const strip = (css) => css.replace(/\/\*[\s\S]*?\*\//g, '');

const problems = [];
const used = new Set();
const allowed = (key) => {
  if (key in ALLOWED) {
    used.add(key);
    return true;
  }
  return false;
};

let styles = 0;
for (const rel of files) {
  if (rel === BLOCK) continue;
  const text = readFileSync(join(app, rel), 'utf8');
  if (rel.endsWith('.scss')) {
    styles++;
    const css = strip(text);
    if (MEASURE.test(css) && !allowed(`${rel}: measure`)) {
      problems.push(`app/${rel}: reads --n-measure; a page's column is n-page-body (shared/ui/page-body.ts)`);
    }
    for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
      if (CENTRED.test(m[2]) && GUTTER_INLINE.test(m[2]) && !allowed(`${rel}: column`)) {
        problems.push(`app/${rel}: ${m[1].trim()} is a centred column padded by the gutter; use n-page-body`);
      }
    }
  } else if (MEASURE.test(text) && !allowed(`${rel}: measure`)) {
    problems.push(`app/${rel}: reads --n-measure in a string; a page's column is n-page-body`);
  }
}

// The pages: every component the routes load, every component of a *.page.ts file, the voice screen.
const pageFiles = new Set(files.filter((f) => f.endsWith('.page.ts')));
pageFiles.add('features/voice/voice-screen.ts');
for (const routes of ['app.routes.ts', 'dev-routes.ts']) {
  const text = readFileSync(join(app, routes), 'utf8');
  for (const m of text.matchAll(/import\('\.\/([^']+)'\)/g)) pageFiles.add(`${m[1]}.ts`);
}

let pages = 0;
for (const rel of pageFiles) {
  const path = join(app, rel);
  if (!existsSync(path)) {
    problems.push(`app/${rel}: a route loads it, and it is not there`);
    continue;
  }
  const text = readFileSync(path, 'utf8');
  // A page that is another's (`export { ChatPage as RunPage } from …`) is checked where it is written.
  const chunks = text.split(/(?=@Component\(\{)/).slice(1);
  for (const chunk of chunks) {
    const name = chunk.match(/export class (\w+)/)?.[1] ?? '?';
    const url = chunk.match(/templateUrl:\s*'([^']+)'/)?.[1];
    const template = url ? readFileSync(join(dirname(path), url), 'utf8') : (chunk.match(/template:\s*`([\s\S]*?)`,/)?.[1] ?? '');
    pages++;
    if (!/<n-page-body[\s>]/.test(template) && !/<n-placeholder-page[\s>/]/.test(template)) {
      if (!allowed(`${rel} ${name}: no page body`)) {
        problems.push(`app/${rel}: ${name} has no n-page-body; its content column is one (shared/ui/page-body.ts)`);
      }
    }
  }
}

// A sweep that silently reads nothing is the failure mode this script exists to avoid.
if (styles < 60) problems.push(`read only ${styles} style files under src/app: the sweep is not looking`);
if (pages < 25) problems.push(`checked only ${pages} pages: the sweep is not looking`);
for (const key of Object.keys(ALLOWED)) {
  if (!used.has(key)) problems.push(`ALLOWED["${key}"] no longer occurs: take it out`);
}

if (problems.length) {
  console.error(problems.join('\n') + '\n(.agents/docs/app-design/a-spec.md, "Page body")');
  process.exit(1);
}
