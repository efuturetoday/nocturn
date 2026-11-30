// Checks the QR codes the README shows (docs/public/qr/*.svg): each is read back from its modules, and
// what it encodes must be what it says and where the README sends people.
//
// - The caption's address (the second text under the code) is the encoded URL without its scheme or
//   trailing slash: a person who cannot scan reads where the code leads.
// - The README links that URL.
// - A URL on this repository's Pages site names a file under docs/public (a folder its index.html).
//
// The SVG draws every dark module as a 1 x 1 rect in its `Pattern` group, so the code is read exactly,
// with no camera and no error correction: format information, unmasking, the codewords in their zigzag,
// de-interleaving and the byte segment. Versions 1 to 6 (an address of up to 106 bytes at level M).
//
// Usage: node scripts/check-qr.mjs   Exit 0: every code holds. Exit 1: each failure is printed.
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const PAGES = 'https://efuturetoday.github.io/nocturn/';

/** Per version, per level (L, M, Q, H): EC codewords per block and the blocks' data codewords. */
const BLOCKS = {
  1: { L: [7, [19]], M: [10, [16]], Q: [13, [13]], H: [17, [9]] },
  2: { L: [10, [34]], M: [16, [28]], Q: [22, [22]], H: [28, [16]] },
  3: { L: [15, [55]], M: [26, [44]], Q: [18, [17, 17]], H: [22, [13, 13]] },
  4: { L: [20, [80]], M: [18, [32, 32]], Q: [26, [24, 24]], H: [16, [9, 9, 9, 9]] },
  5: { L: [26, [108]], M: [24, [43, 43]], Q: [18, [15, 15, 16, 16]], H: [22, [11, 11, 12, 12]] },
  6: { L: [18, [68, 68]], M: [16, [27, 27, 27, 27]], Q: [24, [19, 19, 19, 19]], H: [28, [15, 15, 15, 15]] },
};
const LEVELS = { 1: 'L', 0: 'M', 3: 'Q', 2: 'H' };
const MASKS = [
  (i, j) => (i + j) % 2 === 0,
  (i) => i % 2 === 0,
  (_i, j) => j % 3 === 0,
  (i, j) => (i + j) % 3 === 0,
  (i, j) => (Math.floor(i / 2) + Math.floor(j / 3)) % 2 === 0,
  (i, j) => ((i * j) % 2) + ((i * j) % 3) === 0,
  (i, j) => (((i * j) % 2) + ((i * j) % 3)) % 2 === 0,
  (i, j) => (((i + j) % 2) + ((i * j) % 3)) % 2 === 0,
];

/** The dark modules of a QR SVG as a grid, [row][column]. */
function gridOf(svg) {
  const pattern = svg.slice(svg.indexOf('id="Pattern"'));
  const cells = [...pattern.matchAll(/<rect x="(\d+)" y="(\d+)" width="1" height="1"/g)].map((m) => [+m[1], +m[2]]);
  const n = Math.max(...cells.flat()) + 1;
  const grid = Array.from({ length: n }, () => new Array(n).fill(false));
  for (const [x, y] of cells) grid[y][x] = true;
  return grid;
}

/** What a grid encodes, as text: its byte segments. */
export function decode(grid) {
  const n = grid.length;
  const version = (n - 17) / 4;
  if (!BLOCKS[version]) throw new Error(`a ${n} x ${n} code is no version this reads`);
  const at = (x, y) => grid[y][x];

  // Format information, beside the top-left finder: the level and the mask.
  let format = 0;
  const bit = (x, y) => (format = (format << 1) | (at(x, y) ? 1 : 0));
  for (let i = 0; i < 6; i++) bit(i, 8);
  bit(7, 8);
  bit(8, 8);
  bit(8, 7);
  for (let j = 5; j >= 0; j--) bit(8, j);
  const info = (format ^ 0x5412) >> 10;
  const level = LEVELS[info >> 3];
  const mask = MASKS[info & 7];

  // Where nothing but data lies: not the finders, separators, format, timing or alignment.
  const fixed = Array.from({ length: n }, () => new Array(n).fill(false));
  const region = (x0, y0, w, h) => {
    for (let y = y0; y < y0 + h; y++) for (let x = x0; x < x0 + w; x++) fixed[y][x] = true;
  };
  region(0, 0, 9, 9);
  region(n - 8, 0, 8, 9);
  region(0, n - 8, 9, 8);
  region(6, 9, 1, n - 17);
  region(9, 6, n - 17, 1);
  if (version > 1) region(n - 7 - 2, n - 7 - 2, 5, 5);

  // The codewords, two columns at a time from the bottom right, up then down, unmasked.
  const words = [];
  let byte = 0;
  let bits = 0;
  let up = true;
  for (let j = n - 1; j > 0; j -= 2) {
    if (j === 6) j--;
    for (let c = 0; c < n; c++) {
      const i = up ? n - 1 - c : c;
      for (let k = 0; k < 2; k++) {
        const x = j - k;
        if (fixed[i][x]) continue;
        byte = (byte << 1) | (at(x, i) !== mask(i, x) ? 1 : 0);
        if (++bits === 8) {
          words.push(byte);
          byte = 0;
          bits = 0;
        }
      }
    }
    up = !up;
  }

  // The data codewords, block after block (they are interleaved one codeword of each in turn).
  const [, sizes] = BLOCKS[version][level];
  const blocks = sizes.map(() => []);
  let p = 0;
  for (let k = 0; k < Math.max(...sizes); k++) {
    sizes.forEach((size, b) => {
      if (k < size) blocks[b].push(words[p++]);
    });
  }
  const data = blocks.flat();

  // The segments: byte mode only (4 bits 0100, an 8-bit count, the bytes), until the terminator.
  let pos = 0;
  const take = (count) => {
    let v = 0;
    for (let i = 0; i < count; i++, pos++) v = (v << 1) | ((data[pos >> 3] >> (7 - (pos & 7))) & 1);
    return v;
  };
  const out = [];
  while (pos + 4 <= data.length * 8) {
    const mode = take(4);
    if (mode === 0) break;
    if (mode !== 4) throw new Error(`segment mode ${mode} is not bytes`);
    const len = take(8);
    for (let i = 0; i < len; i++) out.push(take(8));
  }
  return new TextDecoder().decode(new Uint8Array(out));
}

/** The address printed under a code: its second caption line. */
function captionOf(svg) {
  const texts = [...svg.matchAll(/<text[^>]*>([^<]*)<\/text>/g)].map((m) => m[1].trim());
  return texts[texts.length - 1] ?? '';
}

function check() {
  const readme = readFileSync(join(root, 'README.md'), 'utf8');
  const dir = join(root, 'docs/public/qr');
  const failures = [];
  for (const name of readdirSync(dir).filter((f) => f.endsWith('.svg'))) {
    const svg = readFileSync(join(dir, name), 'utf8');
    let url;
    try {
      url = decode(gridOf(svg));
    } catch (e) {
      failures.push(`${name}: cannot be read (${e.message})`);
      continue;
    }
    const shown = url.replace(/^https?:\/\//, '').replace(/\/$/, '');
    if (captionOf(svg) !== shown) {
      failures.push(`${name}: encodes ${url}, but its caption says ${captionOf(svg)}`);
    }
    if (!readme.includes(`(${url})`) && !readme.includes(`"${url}"`)) {
      failures.push(`${name}: encodes ${url}, which the README does not link`);
    }
    if (url.startsWith(PAGES)) {
      const path = url.slice(PAGES.length);
      const file = join(root, 'docs/public', path.endsWith('/') || path === '' ? `${path}index.html` : path);
      if (!existsSync(file)) failures.push(`${name}: encodes ${url}, which docs/public does not serve`);
    }
  }
  return failures;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const failures = check();
  for (const f of failures) console.log(f);
  if (failures.length) {
    console.error('QR codes do not hold');
    process.exit(1);
  }
  console.log('QR codes ok');
}
