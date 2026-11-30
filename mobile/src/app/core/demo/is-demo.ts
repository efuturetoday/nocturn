/**
 * The demo switch, and the one place that decides what "demo" means.
 *
 * App Review cannot reach a nocturn daemon: it runs on the user's own machine, on a network the
 * reviewer does not have, and there is no account to hand over instead. So the app carries a
 * self-contained demo — a scripted daemon behind the same wire protocol (see `demo-daemon.ts`),
 * which the REAL reducers render. Nothing about it is a parallel UI, so it cannot show something
 * the app itself could not.
 *
 * It is reached through the host name alone: "Look around with sample data" (or "Enter address" with
 * the host `demo`) builds `ws://demo:8765/ws`, and everything downstream — remembering the host, the
 * connection guard re-dialling it on a cold start — works unchanged. Nothing else marks the mode,
 * so there is no flag to leave set by accident.
 *
 * The one exception is a build, not a setting: the demo site (demo-site.ts), the app on GitHub Pages,
 * where the demo is all there is. Its differences are the constants at the end of this file.
 */

import { DEMO_SITE } from './demo-site';

/** The host name that selects the demo instead of a real daemon. */
export const DEMO_HOST = 'demo';

/** The stand-in bearer for the demo. It never leaves the app — no socket, no fetch carries it. */
export const DEMO_BEARER = 'demo';

/** True when this ws:// URL addresses the in-app demo rather than a daemon. */
export function isDemoUrl(url: string | null | undefined): boolean {
  if (!url) return false;
  try {
    return new URL(url).hostname === DEMO_HOST;
  } catch {
    return false; // not a URL at all — certainly not the demo
  }
}

/** What the demo runs on, for "nothing leaves this …": a phone, or on the demo site a browser. */
export const DEMO_DEVICE = DEMO_SITE ? 'browser' : 'phone';

/**
 * Where the demo strip's "Connect" leads on the demo site: the docs' Getting started. A page on GitHub
 * Pages has no daemon to try (and a ws:// one would be blocked from https anyway), so the way to your
 * own nocturn is to install it. In the apps "Connect" goes to Discover (null here).
 */
export const DEMO_CONNECT_URL: string | null = DEMO_SITE
  ? 'https://efuturetoday.github.io/nocturn/start/getting-started'
  : null;
