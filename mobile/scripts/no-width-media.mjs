// Breakpoints belong to Ionic. A hand-written width query is a second scale, and no token can
// prevent it: a custom property is unreadable inside `@media`. Stylelint refuses one in the .scss
// files (stylelint.config.mjs), but not in a TypeScript string such as an inline `styles:`, so the
// rule is held here over both kinds of file under src/app — see styles.scss for what to use.
// `prefers-reduced-motion` is untouched: a preference, not a width. Run by `npm run lint:styles`.
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const WIDTH_QUERY = /@media[^{]*\((?:min|max)-width/;

// The scanner is checked before it is trusted: it must see a width query and must not see a preference.
if (!WIDTH_QUERY.test('  styles: `@media (min-width: 600px) { .card { display: none; } }`,')) {
  console.error('no-width-media: the pattern no longer matches a width query');
  process.exit(1);
}
if (WIDTH_QUERY.test('@media (prefers-reduced-motion: reduce) { * { animation: none; } }')) {
  console.error('no-width-media: the pattern matches a motion preference');
  process.exit(1);
}

const app = fileURLToPath(new URL('../src/app', import.meta.url));
const files = readdirSync(app, { recursive: true })
  .filter((f) => /\.(ts|scss)$/.test(f))
  .map((f) => join(app, f));

const problems = [];
let read = 0;
for (const file of files) {
  const text = readFileSync(file, 'utf8');
  if (text) read++;
  if (WIDTH_QUERY.test(text)) problems.push(`app/${file.slice(app.length + 1)}: a hand-written width media query`);
}
// A sweep that silently reads nothing is the failure mode this script exists to avoid.
if (read < 40) problems.push(`read only ${read} non-empty files under src/app: the sweep is not looking`);

if (problems.length) {
  console.error(
    problems.join('\n') +
      '\nBreakpoints come from Ionic: use ion-col size-sm/md/lg/xl for columns, ion-hide-*-up|down to ' +
      'show and hide, or a min()/clamp() for something fluid. See the note beside --n-measure in ' +
      'src/theme/2-semantic.css and the breakpoint note in src/styles.scss.',
  );
  process.exit(1);
}
