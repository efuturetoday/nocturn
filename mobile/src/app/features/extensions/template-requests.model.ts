import type { TemplateRequest } from '../../core/protocol/nocturn-protocol';

/** One call of a template's request, in a person's words. */
export interface TemplateCallLine {
  tool: string;
  /** The arguments: `fuel diesel · place any of your places`. */
  args: string;
  /** Who sets it off: a refresh, with nobody asked, or a key you press, which asks you. */
  how: string;
}

/** What a template's request says, line by line: what the install review shows. */
export interface TemplateLines {
  /** `Every 15 min, in the background` or `Every 2 min, only while on screen`. */
  refresh: string;
  /** `In a chat, on Home`. */
  places: string;
  calls: TemplateCallLine[];
  /** `Reaches creativecommons.tankerkoenig.de through http_read`, or nothing. */
  reach: string;
}

const PLACES = '{{places}}';
const FREE = /^\{\{param\.([a-z][a-zA-Z0-9_]*)\}\}$/;

/** An interval in whole minutes or hours, as a person says it. */
export function everyWords(seconds: number): string {
  if (seconds % 3600 === 0) return seconds === 3600 ? 'every hour' : `every ${seconds / 3600} h`;
  if (seconds % 60 === 0) return seconds === 60 ? 'every minute' : `every ${seconds / 60} min`;
  return `every ${seconds} s`;
}

const PLACE_WORDS: Record<string, string> = { chat: 'in a chat', item: 'with a work item', pinned: 'on Home' };

/** A call's arguments: each key with its value, a parameter that is any place or free said so. */
export function argWords(args: string): string {
  let parsed: unknown;
  try {
    parsed = JSON.parse(args);
  } catch {
    return args;
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return args;
  return Object.entries(parsed as Record<string, unknown>)
    .map(([k, v]) => {
      if (v === PLACES) return `${k} any of your places`;
      const free = typeof v === 'string' ? FREE.exec(v) : null;
      if (free) return `${k} any ${free[1]}`;
      return `${k} ${typeof v === 'string' ? v : JSON.stringify(v)}`;
    })
    .join(' · ');
}

/** A template's request as the review lists it. */
export function templateLines(r: TemplateRequest): TemplateLines {
  const every = everyWords(r.everySeconds);
  const refresh = `${every[0].toUpperCase()}${every.slice(1)}, ${r.runs === 'watched' ? 'only while on screen' : 'in the background'}`;
  const places = r.places.map((p) => PLACE_WORDS[p] ?? p).join(', ');
  const reach = r.hosts.length
    ? `Its code reaches ${r.hosts.join(', ')}${r.uses.length ? ` through ${r.uses.join(', ')}` : ''}`
    : '';
  return {
    refresh,
    places: places ? `${places[0].toUpperCase()}${places.slice(1)}` : '',
    calls: r.calls.map((c) => ({
      tool: c.tool,
      args: argWords(c.args),
      how: c.attended ? 'a key you press calls it; it asks you' : 'its refreshes call it, with nobody asked',
    })),
    reach,
  };
}
