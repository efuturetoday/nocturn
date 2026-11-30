// Derives what Ionic needs from the theme's semantic roles and writes src/theme/2-derived.css.
//
//   npm run tokens          (node scripts/tokens.mjs)
//
// Ionic reads a colour as a family of values — the colour, its rgb triplet, a shade, a tint, and a
// ramp of steps between the page and the text. `color-mix()` would derive them at runtime, but it is
// missing in the iOS 15 WebViews Ionic 8 still supports, so they are computed here once and
// committed. Components never read them; only layer 3 (3-ionic.css) does.
//
// Inputs: src/theme/1-primitives.css (the hex values) and src/theme/2-semantic.css (the roles per
// mode, `:root, :root.dark` and `:root.light`). Output, one writer: src/theme/2-derived.css —
//
//   • per mode: `--n-<role>-rgb` for every colour role, `--n-<role>-shade` (12% towards black) and
//     `--n-<role>-tint` (10% towards white, Ionic's own formula) for the five signal roles,
//     `--n-step-N` (bg towards text by N/1000) and `--n-text-step-N` (text towards bg by N/1000);
//   • the System-light block: the light roles again under prefers-color-scheme: light, so the light
//     palette is written once by hand and cannot drift from its copy.
//
// On the way it checks the text roles' contrast (AA on bg, surface and, for text and text-muted,
// fill and hover), that hover shows and stays quieter than fill, that the inverted key's hover is a
// readable step towards its pressed dim, and fails if one falls short.
//
// CI regenerates and diffs it (ci-mobile, "tokens"). Spec: .agents/docs/app-design/a-spec.md.

import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..', 'src', 'theme');
const primitivesCss = readFileSync(join(root, '1-primitives.css'), 'utf8');
const semanticCss = readFileSync(join(root, '2-semantic.css'), 'utf8');

const RGB_ROLES = [
  'bg',
  'surface',
  'fill',
  'hover',
  'text',
  'text-muted',
  'text-faint',
  'rule',
  'rule-strong',
  'rule-group',
  'accent',
  'on-accent',
  'accent-hover',
  'allow',
  'on-allow',
  'ask',
  'on-ask',
  'off',
  'on-off',
  'danger',
  'on-danger',
];
const FAMILY_ROLES = ['accent', 'allow', 'ask', 'off', 'danger'];
const STEPS = Array.from({ length: 19 }, (_, i) => (i + 1) * 50);

/** `--name: value;` pairs of one CSS block body, in order. */
function declarations(body) {
  const out = [];
  for (const m of body.replace(/\/\*[\s\S]*?\*\//g, '').matchAll(/(--[\w-]+|color-scheme)\s*:\s*([^;]+);/g)) {
    out.push([m[1], m[2].trim()]);
  }
  return out;
}

/** The body of the first block whose selector list is exactly `selector` (whitespace-insensitive). */
function block(css, selector) {
  const want = selector.replace(/\s+/g, '');
  const stripped = css.replace(/\/\*[\s\S]*?\*\//g, '');
  for (const m of stripped.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    if (m[1].replace(/\s+/g, '') === want) return m[2];
  }
  throw new Error(`tokens: no block "${selector}"`);
}

const primitives = new Map(declarations(block(primitivesCss, ':root')));

function hex(value, where) {
  const ref = value.match(/^var\((--p-[\w-]+)\)$/);
  const raw = ref ? primitives.get(ref[1]) : value;
  if (!raw || !/^#[0-9a-f]{6}$/i.test(raw)) throw new Error(`tokens: ${where} is not a primitive colour: ${value}`);
  return [1, 3, 5].map((i) => parseInt(raw.slice(i, i + 2), 16));
}

const toHex = (rgb) => '#' + rgb.map((c) => Math.round(c).toString(16).padStart(2, '0')).join('');
const mix = (a, b, t) => a.map((c, i) => c + (b[i] - c) * t);
const BLACK = [0, 0, 0];
const WHITE = [255, 255, 255];

function derived(roles, mode) {
  const colour = (role) => {
    const v = roles.get(`--n-${role}`);
    if (!v) throw new Error(`tokens: ${mode} lacks --n-${role}`);
    return hex(v, `${mode} --n-${role}`);
  };
  const lines = [];
  for (const role of RGB_ROLES) lines.push(`--n-${role}-rgb: ${colour(role).join(', ')};`);
  for (const role of FAMILY_ROLES) {
    lines.push(`--n-${role}-shade: ${toHex(mix(colour(role), BLACK, 0.12))};`);
    lines.push(`--n-${role}-tint: ${toHex(mix(colour(role), WHITE, 0.1))};`);
  }
  const bg = colour('bg');
  const text = colour('text');
  for (const n of STEPS) lines.push(`--n-step-${n}: ${toHex(mix(bg, text, n / 1000))};`);
  for (const n of STEPS) lines.push(`--n-text-step-${n}: ${toHex(mix(text, bg, n / 1000))};`);
  return lines;
}

const dark = declarations(block(semanticCss, ':root, :root.dark'));
const light = declarations(block(semanticCss, ':root.light'));

// Text contrast, checked here because this is where the roles are resolved to colours: every text
// role meets WCAG AA (4.5:1) on bg and surface, and text and text-muted on fill (a lit key, the
// owner's message). text-faint falls short on fill, so no style puts it there (src/app/contrast.spec.ts
// holds that over the styles). A failing pair stops the build of 2-derived.css.
function luminance([r, g, b]) {
  const lin = (c) => ((c /= 255) <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}
const CONTRAST = [
  ...['text', 'text-muted', 'text-faint'].flatMap((fg) => ['bg', 'surface'].map((bg) => [fg, bg])),
  ['text', 'fill'],
  ['text-muted', 'fill'],
  ['text', 'hover'],
  ['text-muted', 'hover'],
];
const ratio = (roles, mode, x, y) => {
  const [a, b] = [x, y].map((r) => luminance(hex(roles.get(`--n-${r}`), `${mode} --n-${r}`))).sort((p, q) => q - p);
  return (a + 0.05) / (b + 0.05);
};
for (const [mode, roles] of [['dark', new Map(dark)], ['light', new Map(light)]]) {
  for (const [fg, bg] of CONTRAST) {
    const r = ratio(roles, mode, fg, bg);
    if (r < 4.5) throw new Error(`tokens: ${mode} ${fg} on ${bg} is ${r.toFixed(2)}:1, under AA's 4.5:1`);
  }
  // Hover is the pressed fill's quieter step: it shows on the page and on a sheet, and stays nearer
  // the page than fill does, so a press over a hovered line still reads as a change.
  const hoverOnBg = ratio(roles, mode, 'hover', 'bg');
  if (!(hoverOnBg > 1.03 && ratio(roles, mode, 'hover', 'surface') > 1.03)) {
    throw new Error(`tokens: ${mode} hover does not show on bg and surface`);
  }
  if (!(hoverOnBg < ratio(roles, mode, 'fill', 'bg'))) throw new Error(`tokens: ${mode} hover is not quieter than fill`);
  // The inverted key's hover keeps its label readable and lies between accent and the pressed dim.
  const onHover = ratio(roles, mode, 'on-accent', 'accent-hover');
  if (onHover < 4.5) throw new Error(`tokens: ${mode} on-accent on accent-hover is ${onHover.toFixed(2)}:1`);
  const toAccent = ratio(roles, mode, 'accent-hover', 'accent');
  if (!(toAccent > 1.1 && toAccent < ratio(roles, mode, 'text-muted', 'accent'))) {
    throw new Error(`tokens: ${mode} accent-hover is not a step between accent and text-muted`);
  }
}

const indent = (lines, by) => lines.map((l) => ' '.repeat(by) + l).join('\n');
const out = `/* GENERATED by scripts/tokens.mjs from 1-primitives.css and 2-semantic.css — do not edit.
   Run \`npm run tokens\` after changing a role; CI fails when this file and its sources disagree. */

:root,
:root.dark {
${indent(derived(new Map(dark), 'dark'), 2)}
}

:root.light {
${indent(derived(new Map(light), 'light'), 2)}
}

/* System, when the OS is light: the light roles of 2-semantic.css and their derived values. */
@media (prefers-color-scheme: light) {
  :root:not(.dark) {
${indent(
  light.map(([k, v]) => `${k}: ${v};`),
  4,
)}
${indent(derived(new Map(light), 'light'), 4)}
  }
}
`;

writeFileSync(join(root, '2-derived.css'), out);
