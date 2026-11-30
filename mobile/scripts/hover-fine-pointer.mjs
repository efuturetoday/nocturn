// Hover belongs to a mouse (.agents/docs/app-design/a-spec.md, "Hover and pressed"): a `:hover`
// selector, and an Ionic hover variable (`--background-hover`, `--button-background-hover`, …) set to
// anything but `transparent`, stand inside `@media (hover: hover) and (pointer: fine)` and nowhere
// else, so a touch screen (a long press, a tap that leaves the emulated pointer behind) never keeps
// a hover standing. `(hover: hover)` alone is not enough: some phones and tablets report it. Held over
// src/**/*.{css,scss}; run by `npm run lint:styles`.
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import postcss from 'postcss';
import scss from 'postcss-scss';

const QUERY = '(hover: hover) and (pointer: fine)';
const IONIC_HOVER = /^--(button-)?(background|color)-hover(-opacity)?$/;

/** The problems of one stylesheet's text. */
function problems(text, name) {
  const out = [];
  const root = scss.parse(text);
  const inQuery = (node) => {
    for (let p = node.parent; p; p = p.parent) {
      if (p.type === 'atrule' && p.name === 'media' && p.params.trim() === QUERY) return true;
    }
    return false;
  };
  root.walkRules((rule) => {
    if (rule.selector.includes(':hover') && !inQuery(rule)) {
      out.push(
        `${name}:${rule.source.start.line}: ${rule.selector.replace(/\s+/g, ' ')} hovers outside @media ${QUERY}`,
      );
    }
  });
  root.walkDecls((decl) => {
    if (IONIC_HOVER.test(decl.prop) && decl.value.trim() !== 'transparent' && !inQuery(decl)) {
      out.push(`${name}:${decl.source.start.line}: ${decl.prop} is set outside @media ${QUERY}`);
    }
  });
  return out;
}

// The rule is checked before it is trusted.
const selfTest = [
  [problems('.a:hover { color: red; }', 't').length === 1, 'a bare :hover passes'],
  [problems('@media (hover: hover) { .a:hover { color: red; } }', 't').length === 1, '(hover: hover) alone passes'],
  [problems(`@media ${QUERY} { .a:hover { color: red; } }`, 't').length === 0, 'the query is refused'],
  [
    problems(`@media ${QUERY} { .b { .a:hover { color: red; } } }`, 't').length === 0,
    'a nested rule in the query is refused',
  ],
  [problems('x { --background-hover: var(--n-hover); }', 't').length === 1, 'an Ionic hover variable passes'],
  [problems('x { --button-background-hover: transparent; }', 't').length === 0, 'transparent is refused'],
];
for (const [ok, what] of selfTest) {
  if (!ok) {
    console.error(`hover-fine-pointer: ${what}`);
    process.exit(1);
  }
}

const src = fileURLToPath(new URL('../src', import.meta.url));
const files = readdirSync(src, { recursive: true }).filter((f) => /\.(s?css)$/.test(f));
const found = files.flatMap((f) => problems(readFileSync(join(src, f), 'utf8'), f));
if (files.length < 60) found.push(`read only ${files.length} style files under src: the sweep is not looking`);
if (found.length) {
  console.error(
    found.join('\n') +
      `\nA hover is a mouse's only: put it in @media ${QUERY} (.agents/docs/app-design/a-spec.md, "Hover and pressed").`,
  );
  process.exit(1);
}
