/**
 * Whether this build is the demo site: the app published on GitHub Pages under /nocturn/demo/, where
 * a visitor lands in the demo at once (is-demo.ts reads it; app.routes.ts, app.config.ts and the
 * connection guard follow it).
 *
 * False in every build that ships: the native apps and the bundle a daemon serves. Only the
 * `demo-site` configuration in angular.json swaps this file for demo-site.on.ts, so no setting, URL
 * or stored value can turn a real installation into the demo.
 */
export const DEMO_SITE: boolean = false;
