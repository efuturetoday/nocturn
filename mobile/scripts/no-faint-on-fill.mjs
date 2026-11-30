// Faint text never stands on fill (a-spec.md, "Contrast"). scripts/tokens.mjs checks the roles: every
// text role meets WCAG AA on bg and surface, text and text-muted on fill; text-faint falls short on
// fill. This holds the styles to it: a rule that fills its background (fill) must not set faint text,
// and the owner's message (a box in fill) keys its meta line in text-muted. Run by `npm run
// lint:styles`.
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const src = fileURLToPath(new URL('../src', import.meta.url));
const files = readdirSync(src, { recursive: true })
  .filter((f) => /\.(s?css)$/.test(f))
  .map((f) => join(src, f));

const strip = (css) => css.replace(/\/\*[\s\S]*?\*\//g, '');
const problems = [];
for (const file of files) {
  for (const m of strip(readFileSync(file, 'utf8')).matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    const body = m[2];
    if (
      /background(-color)?\s*:\s*var\(--n-fill\)/.test(body) &&
      /(^|[\s;])color\s*:\s*var\(--n-text-faint\)/.test(body)
    ) {
      problems.push(`${file.slice(src.length + 1)}: ${m[1].trim()} sets faint text on fill`);
    }
  }
}
const message = strip(readFileSync(join(src, 'app/shared/conversation/message.scss'), 'utf8'));
if (!/:host\(\.own\)\s+\.meta\s*\{[^}]*color:\s*var\(--n-text-muted\)/.test(message)) {
  problems.push("app/shared/conversation/message.scss: the owner's meta must be text-muted on its fill");
}
if (files.length < 20) problems.push(`read only ${files.length} style files: the sweep is not looking`);

if (problems.length) {
  console.error(problems.join('\n') + '\n(.agents/docs/app-design/a-spec.md, "Contrast")');
  process.exit(1);
}
