/**
 * The app's own type for a sandboxed page (ADR-33). The page has an opaque origin and a policy that
 * takes fonts only as `data:`, so it cannot use the app's @font-face rules (src/theme/0-fonts.css);
 * the weights a page uses most are handed to it inline, read once from the files the app ships.
 */

/** The faces a page is given: the app's two families at the weights text and headings use. */
export const FRAME_FONTS: readonly { family: string; weight: number; file: string }[] = [
  { family: 'IBM Plex Sans', weight: 400, file: 'ibm-plex-sans-latin-400-normal.woff2' },
  { family: 'IBM Plex Sans', weight: 600, file: 'ibm-plex-sans-latin-600-normal.woff2' },
  { family: 'IBM Plex Mono', weight: 400, file: 'ibm-plex-mono-latin-400-normal.woff2' },
  { family: 'IBM Plex Mono', weight: 500, file: 'ibm-plex-mono-latin-500-normal.woff2' },
];

let loaded: Promise<string> | null = null;

/**
 * The @font-face rules for `FRAME_FONTS`, each with its file as a data URL; read once, then kept.
 * A face that cannot be read is left out (the page falls back to the next font in its stack).
 */
export function frameFonts(): Promise<string> {
  loaded ??= Promise.all(FRAME_FONTS.map(face)).then((faces) => faces.join(''));
  return loaded;
}

async function face(f: (typeof FRAME_FONTS)[number]): Promise<string> {
  try {
    const res = await fetch(new URL(`fonts/${f.file}`, document.baseURI));
    if (!res.ok) return '';
    const data = base64(new Uint8Array(await res.arrayBuffer()));
    return (
      `@font-face{font-family:'${f.family}';font-style:normal;font-weight:${f.weight};font-display:block;` +
      `src:url(data:font/woff2;base64,${data}) format('woff2')}`
    );
  } catch {
    return '';
  }
}

function base64(bytes: Uint8Array): string {
  let s = '';
  for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(s);
}
