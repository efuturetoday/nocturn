// @ts-check
// The next departures from a station, through v6.db.transport.rest (a community-run REST API over
// Deutsche Bahn's data; no account, no key).
//
// The station is a place of the household profile (the "places" field, shared with this plugin by
// the owner), whose nearest stop is used, or a station's name, looked up.

const API = "https://v6.db.transport.rest";
const DURATION_MIN = 90;
const MAX_DEPARTURES = 12;

/**
 * @typedef {{ name: string, lat?: number, lon?: number }} Place
 * @typedef {{ settings: object, profile: { places?: Place[] } }} Context
 * @typedef {{ id: string, name: string }} Stop
 */

/**
 * get fetches one API path and returns the parsed JSON.
 * @param {string} path
 * @returns {Promise<any>}
 */
async function get(path) {
  const r = await fetch(API + path);
  if (!r.ok) throw new Error("the departures service answered " + (r.statusText || String(r.status)));
  return await r.json();
}

/**
 * stop resolves what was asked for: the stop nearest a place with coordinates, else a station by name.
 * @param {string} station
 * @param {Context} ctx
 * @returns {Promise<Stop>}
 */
async function stop(station, ctx) {
  const places = (ctx.profile && ctx.profile.places) || [];
  const place = places.find((p) => p.name === station);
  /** @type {any[]} */
  let found;
  if (place && typeof place.lat === "number" && typeof place.lon === "number") {
    found = await get("/stops/nearby?latitude=" + place.lat + "&longitude=" + place.lon + "&results=1");
    if (!Array.isArray(found) || found.length === 0) {
      throw new Error('No stop near the place "' + station + '".');
    }
  } else {
    found = await get("/locations?query=" + encodeURIComponent(station) + "&results=1");
    if (!Array.isArray(found) || found.length === 0 || !found[0].id) {
      if (place) {
        throw new Error('The place "' + station + '" has no coordinates — set it under Settings → Household.');
      }
      throw new Error('No station called "' + station + '".');
    }
  }
  return { id: String(found[0].id), name: String(found[0].name || station) };
}

/**
 * delayText is a delay in seconds as minutes late ("+3"), "" when on time or unknown.
 * @param {unknown} seconds
 * @returns {string}
 */
function delayText(seconds) {
  if (typeof seconds !== "number" || seconds < 60) return "";
  return "+" + Math.round(seconds / 60);
}

globalThis.plugin = {
  tools: {
    /**
     * departures answers the next departures from a station.
     * @param {{ station: string }} args
     * @param {Context} ctx
     */
    departures: async (args, ctx) => {
      const station = String(args.station || "").trim();
      if (!station) throw new Error("a station or a place is required, such as home");
      const s = await stop(station, ctx);
      const answer = await get(
        "/stops/" + encodeURIComponent(s.id) + "/departures?duration=" + DURATION_MIN + "&results=" + MAX_DEPARTURES
      );
      /** @type {any[]} */
      const list = Array.isArray(answer) ? answer : (answer && answer.departures) || [];
      const departures = list
        .filter((d) => d && !d.cancelled && (d.when || d.plannedWhen))
        .slice(0, MAX_DEPARTURES)
        .map((d) => {
          const when = String(d.when || d.plannedWhen);
          const line = String((d.line && d.line.name) || "").trim();
          const direction = String(d.direction || "").trim();
          return {
            line: line,
            direction: direction,
            when: when,
            time: when.slice(11, 16),
            platform: String(d.platform || d.plannedPlatform || ""),
            delay: delayText(d.delay),
            trip: direction ? line + " → " + direction : line,
          };
        });
      return JSON.stringify({ station: { name: s.name }, departures: departures });
    },
  },
};
