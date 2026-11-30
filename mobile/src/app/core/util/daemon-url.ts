/**
 * The two directions between a daemon's WebSocket URL and its HTTP origin, and what a typed address
 * means.
 *
 * The app addresses a daemon by ONE thing: the `ws://host:port/ws` URL it discovered or was given
 * (`wss://` behind TLS: a reverse proxy).
 * Pairing, push registration and the daemon descriptor are plain HTTP on that same host, so every
 * one of them needs the same conversion, and doing it in three places is how two of them end up
 * disagreeing about `wss:`.
 */

/** The daemon's WebSocket path. The daemon reports it in `daemon.json`; this is the fallback. */
export const WS_PATH = '/ws';

/** `ws://host:port/ws` → `http://host:port` (and `wss:` → `https:`). */
export function httpBase(wsUrl: string): string {
  const u = new URL(wsUrl);
  return `${u.protocol === 'wss:' ? 'https:' : 'http:'}//${u.host}`;
}

/**
 * The WebSocket URL of the daemon that served this page.
 *
 * Only meaningful in a browser the daemon itself is serving, which is the whole point: a page has no
 * way to be told where its daemon is, but it does not need one — it came from there. Deriving the
 * scheme from `location` rather than hardcoding `ws:` is what keeps this correct the day the daemon
 * is put behind TLS, where a `ws:` socket from an `https:` page is blocked as mixed content.
 */
export function sameOriginWsUrl(path = WS_PATH): string {
  const scheme = location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${scheme}//${location.host}${path}`;
}

/** The daemon's own port (cmd/nocturn/cli.go, --port): what a bare host means. */
export const DEFAULT_PORT = 8080;
/** The port of TLS: a reverse proxy's, where `https://` lands. */
export const TLS_PORT = 443;

/** A daemon as a person gave it: where to open its socket, and a pairing code the text carried. */
export interface DaemonAddress {
  /** `ws://host:port/ws`, or `wss://host[:port]/ws` behind TLS. */
  url: string;
  /** The host alone, as a person reads it. */
  host: string;
  /** A pairing code from `#c=…`: the link `nocturn pair` prints, pasted whole. */
  code?: string;
}

/** The schemes an address may be typed with; any other is no daemon's. */
const SCHEMES = ['http', 'https', 'ws', 'wss'];

/** Split typed text into its scheme (lower case, or none) and the rest. */
function schemeOf(text: string): { scheme?: string; rest: string } {
  const m = /^([a-z][a-z0-9+.-]*):\/\//i.exec(text);
  return m ? { scheme: m[1].toLowerCase(), rest: text.slice(m[0].length) } : { rest: text };
}

/**
 * The port an address means before a port is chosen: the one written in it, 443 for `https://` or
 * `wss://`, the daemon's own otherwise. The address sheet shows it in its port field until the person
 * types one.
 */
export function defaultPortOf(text: string): number {
  const { scheme, rest } = schemeOf(text.trim());
  const written = /^(?:\[[^\]]*\]|[^/:#?]*):(\d{1,5})(?:[/#?]|$)/.exec(rest)?.[1];
  if (written) return Number(written);
  return scheme === 'https' || scheme === 'wss' ? TLS_PORT : DEFAULT_PORT;
}

/**
 * What a typed address means (the address sheet, the demo's host): a host or an IP with a port, a
 * `https://` address of a reverse proxy, or the whole link `nocturn pair` printed.
 *
 * TLS (`wss://`) when the address says so (`https://`, `wss://`) or, without a scheme, when its port
 * is 443; `http://`, `ws://` and every other port stay plain `ws://`, as on the LAN and loopback. A
 * port written in the address wins over `port`; with neither, `https://` means 443 and anything else
 * the daemon's own 8080. A path is not kept: the daemon answers at `/ws` (and pairs at `/pair`) on
 * its origin, so a proxy forwards the whole origin. Null for text that is no address.
 */
export function daemonAddress(text: string, port?: number): DaemonAddress | null {
  const { scheme, rest } = schemeOf(text.trim());
  if (!rest || (scheme && !SCHEMES.includes(scheme))) return null;
  let u: URL;
  try {
    // A scheme of no special meaning keeps every port as written (an http: URL drops :80).
    u = new URL(`nocturn-address://${rest}`);
  } catch {
    return null;
  }
  if (!u.hostname || u.username || u.password) return null;
  const given = u.port ? Number(u.port) : port;
  const tls = scheme === 'https' || scheme === 'wss' || (!scheme && given === TLS_PORT);
  const at = given ?? (tls ? TLS_PORT : DEFAULT_PORT);
  if (!Number.isInteger(at) || at < 1 || at > 65535) return null;
  const host = u.hostname.toLowerCase();
  const authority = tls && at === TLS_PORT ? host : `${host}:${at}`;
  const code = /(?:^|[#&])c=(\d{6})\b/.exec(u.hash)?.[1];
  return { url: `${tls ? 'wss' : 'ws'}://${authority}${WS_PATH}`, host, ...(code ? { code } : {}) };
}
