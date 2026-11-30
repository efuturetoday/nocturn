/**
 * The pictures the demo's image model made: a chat in which the assistant drew a lighthouse with
 * `image_generate` and changed it with `image_edit`, as a daemon with an `imageModel` in models.json
 * keeps it — each picture on the tool result whose call made it, by ref (ADR-34).
 *
 * The demo has no image model to ask, so its pictures are painted here, on a canvas, the first time
 * the app fetches one (`demoPainting`): flat shapes in the manner of a travel poster. Where there is
 * no canvas (a unit test), there is no picture, as a daemon answers 404.
 */

import type { ToolNode } from '../../protocol/nocturn-protocol';
import type { TimedMessage } from '../../../shared/conversation/chat.contract';
import type { DemoChat } from '../demo-domain';

/** The refs of the demo's two pictures: at dusk, as drawn; at night, as changed. */
export const DUSK_REF = '5c1e0a7b9d3f42e8a6b1c0d9e8f7a6b5c4d3e2f1a0b9c8d7e6f5a4b3c2d1e0f9';
export const NIGHT_REF = '9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d';

const SIZE = 1024;
const painted = new Map<string, Promise<Blob | null>>();

/** The demo's picture under ref, painted once; null for a ref it did not make, or without a canvas. */
export function demoPainting(ref: string): Promise<Blob | null> {
  if (ref !== DUSK_REF && ref !== NIGHT_REF) return Promise.resolve(null);
  let hit = painted.get(ref);
  if (!hit) {
    hit = paint(ref === NIGHT_REF);
    painted.set(ref, hit);
  }
  return hit;
}

async function paint(night: boolean): Promise<Blob | null> {
  if (typeof document === 'undefined') return null;
  const canvas = document.createElement('canvas');
  canvas.width = SIZE;
  canvas.height = SIZE;
  let ctx: CanvasRenderingContext2D | null = null;
  try {
    ctx = canvas.getContext('2d');
  } catch {
    return null; // jsdom: no canvas
  }
  if (!ctx) return null;
  drawLighthouse(ctx, night);
  return new Promise((resolve) => canvas.toBlob((b) => resolve(b), 'image/png'));
}

const HORIZON = 640;

function drawLighthouse(c: CanvasRenderingContext2D, night: boolean): void {
  // The sky, banded as a print would band it.
  const sky = night
    ? ['#060a1a', '#0d1633', '#18254d', '#24366a']
    : ['#1f2a55', '#5b3a73', '#b4566b', '#f08a5d', '#f7c27a'];
  const band = HORIZON / sky.length;
  sky.forEach((colour, i) => {
    c.fillStyle = colour;
    c.fillRect(0, i * band, SIZE, band + 1);
  });

  if (night) {
    c.fillStyle = '#f2efe4';
    for (let i = 0; i < 70; i++) {
      const x = (i * 337) % SIZE;
      const y = (i * 151) % (HORIZON - 120);
      c.fillRect(x, y, i % 5 === 0 ? 4 : 2, i % 5 === 0 ? 4 : 2);
    }
    disc(c, 250, 190, 46, '#efe9d2');
    disc(c, 268, 178, 42, sky[0]);
  } else {
    disc(c, 380, HORIZON - 40, 120, '#fbd58b');
    disc(c, 380, HORIZON - 40, 92, '#ffe7ad');
  }

  // The sea, and what lights it: the sun's road at dusk, the beam's at night.
  const sea = night ? ['#101c38', '#0b152b', '#070e1f'] : ['#3c3f6e', '#2d3260', '#20264f'];
  const seaBand = (SIZE - HORIZON) / sea.length;
  sea.forEach((colour, i) => {
    c.fillStyle = colour;
    c.fillRect(0, HORIZON + i * seaBand, SIZE, seaBand + 1);
  });
  c.fillStyle = night ? 'rgba(255, 226, 140, 0.55)' : 'rgba(255, 214, 140, 0.8)';
  const roadX = night ? 330 : 380;
  for (let i = 0; i < 14; i++) {
    const y = HORIZON + 14 + i * 26;
    const w = 40 + i * 14;
    c.fillRect(roadX - w / 2 + ((i * 37) % 30) - 15, y, w, 5);
  }

  // The beam, before the tower so the tower stands in front of it.
  if (night) {
    c.fillStyle = 'rgba(255, 214, 110, 0.3)';
    c.beginPath();
    c.moveTo(742, 300);
    c.lineTo(0, 150);
    c.lineTo(0, 420);
    c.closePath();
    c.fill();
  }

  // The cliff.
  c.fillStyle = night ? '#05080f' : '#2a1d2e';
  c.beginPath();
  c.moveTo(560, SIZE);
  c.lineTo(600, 700);
  c.lineTo(650, 610);
  c.lineTo(860, 560);
  c.lineTo(SIZE, 590);
  c.lineTo(SIZE, SIZE);
  c.closePath();
  c.fill();

  // The tower: tapered, white with red bands, a gallery and the lantern room.
  const base = 568;
  const top = 330;
  const tower = (y: number): [number, number] => {
    const t = (y - top) / (base - top);
    const half = 34 + t * 22;
    return [742 - half, 742 + half];
  };
  const shade = night ? 0.55 : 1;
  for (let y = top; y < base; y += 34) {
    const [l1, r1] = tower(y);
    const [l2, r2] = tower(Math.min(base, y + 34));
    c.fillStyle = Math.floor((y - top) / 34) % 2 === 0 ? tint('#f4efe6', shade) : tint('#c8423b', shade);
    c.beginPath();
    c.moveTo(l1, y);
    c.lineTo(r1, y);
    c.lineTo(r2, y + 34);
    c.lineTo(l2, y + 34);
    c.closePath();
    c.fill();
  }
  c.fillStyle = tint('#2b2b33', shade);
  c.fillRect(694, top - 12, 96, 12);
  c.fillStyle = night ? '#ffe08a' : '#ffd27a';
  c.fillRect(712, top - 62, 60, 50);
  c.fillStyle = tint('#2b2b33', shade);
  c.fillRect(712, top - 62, 60, 6);
  c.beginPath();
  c.moveTo(704, top - 62);
  c.lineTo(742, top - 100);
  c.lineTo(780, top - 62);
  c.closePath();
  c.fill();
  if (night) disc(c, 742, top - 37, 40, 'rgba(255, 224, 138, 0.25)');

  // The keeper's house beside it.
  c.fillStyle = tint('#e9e1d3', shade);
  c.fillRect(800, 510, 120, 62);
  c.fillStyle = tint('#8a3a36', shade);
  c.beginPath();
  c.moveTo(790, 512);
  c.lineTo(860, 470);
  c.lineTo(930, 512);
  c.closePath();
  c.fill();
  c.fillStyle = night ? '#ffd27a' : '#3b3550';
  c.fillRect(830, 530, 22, 22);
  c.fillRect(870, 530, 22, 22);
}

function disc(c: CanvasRenderingContext2D, x: number, y: number, r: number, colour: string): void {
  c.fillStyle = colour;
  c.beginPath();
  c.arc(x, y, r, 0, Math.PI * 2);
  c.fill();
}

/** A colour darkened by share (1 is the colour itself), as the night shades what the sun lit. */
function tint(hex: string, share: number): string {
  const n = parseInt(hex.slice(1), 16);
  const ch = (v: number): number => Math.round(v * share);
  return `rgb(${ch((n >> 16) & 255)}, ${ch((n >> 8) & 255)}, ${ch(n & 255)})`;
}

const MINUTE = 60_000;

function iso(ms: number): string {
  return new Date(ms).toISOString();
}

/** The chat in which the pictures were made: one drawn, then changed. */
export function lighthouseChat(now: number): DemoChat {
  const created = now - 9 * MINUTE;
  const updated = now - 5 * MINUTE;
  const draw =
    '{"prompt":"A lighthouse on a cliff at dusk, flat travel-poster style, warm banded sky over a calm sea","size":"square"}';
  const change =
    '{"prompt":"The same picture at night: stars, a thin moon, the lantern lit and its beam across the sky"}';
  const drawn = JSON.stringify({
    images: [{ ref: DUSK_REF, mime: 'image/png' }],
    model: 'Nano Banana',
    cost: 0.039,
    note: 'The pictures are shown to the person with your answer.',
  });
  const changed = JSON.stringify({
    images: [{ ref: NIGHT_REF, mime: 'image/png' }],
    model: 'Nano Banana',
    cost: 0.039,
    note: 'The pictures are shown to the person with your answer.',
  });
  const messages: TimedMessage[] = [
    { role: 'user', content: 'Draw a lighthouse on a cliff at dusk, like an old travel poster.', at: iso(created) },
    { role: 'assistant', content: '', toolCalls: [{ id: 't1', tool: 'image_generate', args: draw }] },
    {
      role: 'tool',
      content: drawn,
      toolCallID: 't1',
      durationMs: 11_840,
      images: [{ ref: DUSK_REF, mime: 'image/png' }],
    },
    {
      role: 'assistant',
      at: iso(created + 14_000),
      content:
        'A lighthouse on the cliff at dusk, in flat poster colours. Say if you want another palette or a wider crop.',
    },
    { role: 'user', content: 'Make it night, with the lamp on.', at: iso(updated - 20_000) },
    { role: 'assistant', content: '', toolCalls: [{ id: 't2', tool: 'image_edit', args: change }] },
    {
      role: 'tool',
      content: changed,
      toolCallID: 't2',
      durationMs: 13_210,
      images: [{ ref: NIGHT_REF, mime: 'image/png' }],
    },
    {
      role: 'assistant',
      at: iso(updated),
      content: 'Night now: the lantern is lit and its beam crosses the sky over the water.',
    },
  ];
  const tools: ToolNode[][] = [
    [{ id: 7, parent: 0, tool: 'image_generate', args: draw, result: drawn, durationMs: 11_840 }],
    [{ id: 8, parent: 0, tool: 'image_edit', args: change, result: changed, durationMs: 13_210 }],
  ];
  return {
    meta: {
      id: 'b3c4d5e6f7a8',
      name: 'Lighthouse poster',
      source: 'user',
      created: iso(created),
      updated: iso(updated),
      read: iso(updated),
      turns: 2,
      preview: 'Night now: the lantern is lit and its beam crosses the sky over the water.',
      model: 'standard',
    },
    messages,
    tools,
  };
}
