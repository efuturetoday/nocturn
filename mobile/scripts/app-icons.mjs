#!/usr/bin/env node
// Draws nocturn's app icon, its splash screens and the favicon from one mark, at every size iOS,
// Android and the browser ask for. The mark is the welcome screen's (features/discover/greeting): a
// lowercase IBM Plex Mono "n" (outlined below, weight 500) and a block caret, light on the darkest
// stone. Rasterised by headless Google Chrome (CHROME overrides its path), resized by nothing: every
// file is drawn at its own size.
//
//   node scripts/app-icons.mjs        (from mobile/)
//
// What each platform asks for:
// - iOS: one 1024 px universal icon, opaque, square (the system rounds it), plus the dark and tinted
//   appearances (iOS 18): the mark on transparency, the system lays its own ground under it.
// - Android: an adaptive icon (API 26+): a 108 dp foreground whose mark stays inside the 66 dp safe
//   circle, a background colour, and the same foreground as the monochrome layer for themed icons
//   (Android 13); legacy square and round icons for older launchers; mdpi to xxxhdpi.
// - Splash: iOS's 2732 px image, Android's drawables (portrait and landscape per density) and Android
//   12's system splash colour, all on the same dark ground with the mark small in the middle.
// - The browser: favicon.ico (16, 32, 48) and an SVG icon.
import { execFileSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const chrome = process.env.CHROME ?? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';

/** The theme's stone-975 and stone-100 (src/theme/1-primitives.css). */
const GROUND = '#0c0d0d';
const INK = '#e8e5de';

/** IBM Plex Mono Medium's "n" at 600 units, baseline at y = 0; its ink spans x 50.4 to 312.6. */
const N =
  'M115.80 0L50.40 0L50.40-309.60L115.80-309.60L115.80-256.80L118.80-256.80Q123.60-268.80 131.10-279.90Q138.60-291 149.40-299.10Q160.20-307.20 174.60-312Q189-316.80 208.20-316.80L208.20-316.80Q255-316.80 283.80-286.20Q312.60-255.60 312.60-199.20L312.60-199.20L312.60 0L247.20 0L247.20-189.60Q247.20-263.40 183-263.40L183-263.40Q170.40-263.40 158.40-260.10Q146.40-256.80 136.80-250.20Q127.20-243.60 121.50-233.40Q115.80-223.20 115.80-210L115.80-210L115.80 0Z';
/** The caret after the n: a gap, then a block standing on the baseline. */
const GAP = 70;
const CARET = { w: 180, h: 400 };
const MARK = { x0: 50.4, w: 312.6 - 50.4 + GAP + CARET.w, h: CARET.h };

/** The mark centred on a w x h canvas, `share` of the shorter side wide. */
function mark(w, h, share, ink = INK) {
  const k = (Math.min(w, h) * share) / MARK.w;
  const x = w / 2 - (MARK.w / 2) * k - MARK.x0 * k;
  const y = h / 2 + (MARK.h / 2) * k;
  return `<g transform="translate(${x.toFixed(2)} ${y.toFixed(2)}) scale(${k.toFixed(5)})" fill="${ink}">
<path d="${N}"/><rect x="${312.6 + GAP}" y="${-CARET.h}" width="${CARET.w}" height="${CARET.h}"/></g>`;
}

function svg(w, h, body, { ground = GROUND, clip } = {}) {
  const bg = ground ? `<rect width="${w}" height="${h}" fill="${ground}"/>` : '';
  const def = clip ? `<defs><clipPath id="c">${clip}</clipPath></defs>` : '';
  const open = clip ? '<g clip-path="url(#c)">' : '<g>';
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">${def}${open}${bg}${body}</g></svg>`;
}

/** The mark's share of the icon's width: half, as the welcome screen's mark sits in its line. */
const ICON_SHARE = 0.5;
/** On the adaptive foreground only the middle 72 of 108 dp shows, so the mark is half of that. */
const FOREGROUND_SHARE = ICON_SHARE * (72 / 108);
/** Small in the middle of a splash. */
const SPLASH_SHARE = 0.16;

const tmp = mkdtempSync(join(tmpdir(), 'nocturn-icons-'));

/**
 * Renders an SVG to a PNG of exactly w x h; transparent where the SVG draws nothing. Chrome will not
 * reliably open a small window, so anything under 512 px is drawn larger and scaled down by sips; a
 * run Chrome drops (it does under load) is tried again.
 */
function png(out, w, h, source) {
  const f = Math.max(1, Math.ceil(512 / Math.min(w, h)));
  const page = join(tmp, 'page.html');
  writeFileSync(
    page,
    `<!doctype html><style>html,body{margin:0;background:transparent}` +
      `svg{display:block;width:${w * f}px;height:${h * f}px}</style>${source}`,
  );
  const args = [
    '--headless=new',
    '--disable-gpu',
    '--hide-scrollbars',
    '--force-device-scale-factor=1',
    '--default-background-color=00000000',
    `--window-size=${w * f},${h * f}`,
    `--screenshot=${out}`,
    `file://${page}`,
  ];
  for (let attempt = 1; ; attempt++) {
    try {
      execFileSync(chrome, args, { stdio: 'ignore' });
      break;
    } catch (e) {
      if (attempt === 3) throw e;
    }
  }
  if (f > 1) execFileSync('sips', ['-z', String(h), String(w), out], { stdio: 'ignore' });
}

const at = (p) => join(root, p);

// iOS
const ios = 'ios/App/App/Assets.xcassets/AppIcon.appiconset';
png(at(`${ios}/AppIcon-512@2x.png`), 1024, 1024, svg(1024, 1024, mark(1024, 1024, ICON_SHARE)));
png(at(`${ios}/AppIcon-dark.png`), 1024, 1024, svg(1024, 1024, mark(1024, 1024, ICON_SHARE), { ground: null }));
png(
  at(`${ios}/AppIcon-tinted.png`),
  1024,
  1024,
  svg(1024, 1024, mark(1024, 1024, ICON_SHARE, '#ffffff'), { ground: null }),
);
writeFileSync(
  at(`${ios}/Contents.json`),
  JSON.stringify(
    {
      images: [
        { filename: 'AppIcon-512@2x.png', idiom: 'universal', platform: 'ios', size: '1024x1024' },
        {
          appearances: [{ appearance: 'luminosity', value: 'dark' }],
          filename: 'AppIcon-dark.png',
          idiom: 'universal',
          platform: 'ios',
          size: '1024x1024',
        },
        {
          appearances: [{ appearance: 'luminosity', value: 'tinted' }],
          filename: 'AppIcon-tinted.png',
          idiom: 'universal',
          platform: 'ios',
          size: '1024x1024',
        },
      ],
      info: { author: 'xcode', version: 1 },
    },
    null,
    2,
  ) + '\n',
);

// Android launcher icons
const densities = { mdpi: 1, hdpi: 1.5, xhdpi: 2, xxhdpi: 3, xxxhdpi: 4 };
for (const [name, k] of Object.entries(densities)) {
  const dir = `android/app/src/main/res/mipmap-${name}`;
  const fg = 108 * k;
  png(at(`${dir}/ic_launcher_foreground.png`), fg, fg, svg(fg, fg, mark(fg, fg, FOREGROUND_SHARE), { ground: null }));
  const s = 48 * k;
  // Legacy launchers show the file as it is: the square one rounded a little, the round one a circle.
  png(
    at(`${dir}/ic_launcher.png`),
    s,
    s,
    svg(s, s, mark(s, s, ICON_SHARE), { clip: `<rect width="${s}" height="${s}" rx="${s * 0.16}"/>` }),
  );
  png(
    at(`${dir}/ic_launcher_round.png`),
    s,
    s,
    svg(s, s, mark(s, s, ICON_SHARE), { clip: `<circle cx="${s / 2}" cy="${s / 2}" r="${s / 2}"/>` }),
  );
}
const adaptive = `<?xml version="1.0" encoding="utf-8"?>
<adaptive-icon xmlns:android="http://schemas.android.com/apk/res/android">
    <background android:drawable="@color/ic_launcher_background"/>
    <foreground android:drawable="@mipmap/ic_launcher_foreground"/>
    <monochrome android:drawable="@mipmap/ic_launcher_foreground"/>
</adaptive-icon>
`;
writeFileSync(at('android/app/src/main/res/mipmap-anydpi-v26/ic_launcher.xml'), adaptive);
writeFileSync(at('android/app/src/main/res/mipmap-anydpi-v26/ic_launcher_round.xml'), adaptive);
writeFileSync(
  at('android/app/src/main/res/values/ic_launcher_background.xml'),
  `<?xml version="1.0" encoding="utf-8"?>
<resources>
    <color name="ic_launcher_background">${GROUND.toUpperCase()}</color>
</resources>
`,
);

// Splash screens
const splash = (out, w, h) => png(at(out), w, h, svg(w, h, mark(w, h, SPLASH_SHARE)));
for (const n of ['splash-2732x2732.png', 'splash-2732x2732-1.png', 'splash-2732x2732-2.png']) {
  splash(`ios/App/App/Assets.xcassets/Splash.imageset/${n}`, 2732, 2732);
}
splash('android/app/src/main/res/drawable/splash.png', 480, 320);
const portrait = { mdpi: [320, 480], hdpi: [480, 800], xhdpi: [720, 1280], xxhdpi: [960, 1600], xxxhdpi: [1280, 1920] };
for (const [name, [w, h]] of Object.entries(portrait)) {
  splash(`android/app/src/main/res/drawable-port-${name}/splash.png`, w, h);
  splash(`android/app/src/main/res/drawable-land-${name}/splash.png`, h, w);
}

// The browser: an SVG icon and favicon.ico of PNGs (16, 32, 48), which every browser reads.
writeFileSync(
  at('public/icon.svg'),
  svg(1024, 1024, mark(1024, 1024, ICON_SHARE), { clip: '<rect width="1024" height="1024" rx="180"/>' }) + '\n',
);
const sizes = [16, 32, 48];
const images = sizes.map((s) => {
  const out = join(tmp, `fav-${s}.png`);
  // Small sizes need a bigger mark to stay legible.
  png(out, s, s, svg(s, s, mark(s, s, 0.72), { clip: `<rect width="${s}" height="${s}" rx="${s * 0.18}"/>` }));
  return readFileSync(out);
});
const head = Buffer.alloc(6 + 16 * sizes.length);
head.writeUInt16LE(0, 0);
head.writeUInt16LE(1, 2);
head.writeUInt16LE(sizes.length, 4);
let offset = head.length;
sizes.forEach((s, i) => {
  const e = 6 + 16 * i;
  head.writeUInt8(s, e);
  head.writeUInt8(s, e + 1);
  head.writeUInt16LE(1, e + 4);
  head.writeUInt16LE(32, e + 6);
  head.writeUInt32LE(images[i].length, e + 8);
  head.writeUInt32LE(offset, e + 12);
  offset += images[i].length;
});
writeFileSync(at('public/favicon.ico'), Buffer.concat([head, ...images]));

rmSync(tmp, { recursive: true, force: true });
console.log('icons, splash screens and favicon written');
