// @ts-check
// Fuel prices near one of the household's places, from Tankerkönig (creativecommons.tankerkoenig.de).
//
// Where the place is comes from the household profile (the "places" field, which the owner shares
// with this plugin); how far to look is the "radius" setting. The API key is not in here: the
// manifest binds a credential to Tankerkönig's host, put into the URL's apikey parameter host-side.
// This code always sends Tankerkönig's public demo key, and a stored key replaces it on the way out.
// Without a stored key, or when Tankerkönig does not answer ok, it answers sample stations, flagged
// "sample": true, so a widget shows what it will look like.

const API = "https://creativecommons.tankerkoenig.de/json/list.php";
const DEMO_KEY = "00000000-0000-0000-0000-000000000002";
const FUELS = ["e5", "e10", "diesel"];
const MAX_STATIONS = 10;

/**
 * @typedef {{ name: string, lat?: number, lon?: number }} Place
 * @typedef {{ settings: { radius?: number }, profile: { places?: Place[] } }} Context
 * @typedef {{ name: string, brand: string, street: string, dist: number, price: number, open: boolean }} Station
 */

/**
 * coordinates finds a place of the household profile by name.
 * @param {Context} ctx
 * @param {string} name
 * @returns {{ lat: number, lon: number }}
 */
function coordinates(ctx, name) {
  const places = (ctx.profile && ctx.profile.places) || [];
  const place = places.find((p) => p.name === name);
  if (!place) {
    throw new Error(
      'No place "' + name + '" is shared with fuel-prices — set it under Settings → Household ' +
        "(and allow fuel-prices to read your places)."
    );
  }
  if (typeof place.lat !== "number" || typeof place.lon !== "number") {
    throw new Error('The place "' + name + '" has no coordinates — set it under Settings → Household.');
  }
  return { lat: place.lat, lon: place.lon };
}

/**
 * samples are the stations answered when Tankerkönig gives none: made up, and flagged.
 * @param {string} fuel
 * @returns {Station[]}
 */
function samples(fuel) {
  const base = fuel === "diesel" ? 1.589 : fuel === "e10" ? 1.669 : 1.729;
  return [
    { name: "Sample station Nord", brand: "Sample", street: "Hauptstraße 1", dist: 0.8, price: base, open: true },
    { name: "Sample station Mitte", brand: "Sample", street: "Bahnhofstraße 12", dist: 1.6, price: base + 0.02, open: true },
    { name: "Sample station Süd", brand: "Sample", street: "Ringstraße 40", dist: 2.9, price: base + 0.05, open: false },
  ];
}

/**
 * fetchStations asks Tankerkönig for the stations around a point, or null when it gives none.
 * @param {{ lat: number, lon: number }} at
 * @param {number} radius
 * @param {string} fuel
 * @returns {Promise<Station[] | null>}
 */
async function fetchStations(at, radius, fuel) {
  const url =
    API + "?lat=" + at.lat + "&lng=" + at.lon + "&rad=" + radius + "&sort=price&type=" + fuel + "&apikey=" + DEMO_KEY;
  let r;
  try {
    r = await fetch(url);
  } catch (e) {
    // No key stored yet: the credential is declared, so the host sends nothing without it.
    if (String(e && /** @type {Error} */ (e).message).indexOf("secret not found") >= 0) return null;
    throw e;
  }
  if (!r.ok) return null;
  /** @type {any} */
  let answer;
  try {
    answer = await r.json();
  } catch (e) {
    return null;
  }
  if (!answer || answer.ok !== true || !Array.isArray(answer.stations)) return null;
  return answer.stations
    .filter((/** @type {any} */ s) => typeof s.price === "number" && s.price > 0)
    .map((/** @type {any} */ s) => ({
      name: String(s.name || "").trim(),
      brand: String(s.brand || "").trim(),
      street: (String(s.street || "") + " " + String(s.houseNumber || "")).trim(),
      dist: Number(s.dist) || 0,
      price: s.price,
      open: s.isOpen === true,
    }));
}

globalThis.plugin = {
  tools: {
    /**
     * stations answers the stations near a place, cheapest first.
     * @param {{ place: string, fuel?: string }} args
     * @param {Context} ctx
     */
    stations: async (args, ctx) => {
      const place = String(args.place || "").trim();
      if (!place) throw new Error("a place is required, such as home");
      const fuel = String(args.fuel || "e5").toLowerCase();
      if (FUELS.indexOf(fuel) < 0) throw new Error("fuel must be one of " + FUELS.join(", "));
      const radius = Math.min(25, Math.max(1, Number((ctx.settings && ctx.settings.radius) || 5)));

      const live = await fetchStations(coordinates(ctx, place), radius, fuel);
      const sample = live === null;
      const stations = (live || samples(fuel)).sort((a, b) => a.price - b.price).slice(0, MAX_STATIONS);
      const first = stations[0];
      return JSON.stringify({
        place: place,
        fuel: fuel,
        sample: sample,
        cheapest: first
          ? { name: first.name, brand: first.brand, street: first.street, dist: first.dist, price: first.price }
          : null,
        stations: stations,
      });
    },
  },
};
