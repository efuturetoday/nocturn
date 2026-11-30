// @ts-check
// The temperature at one of the household's places, from Open-Meteo (api.open-meteo.com; no account,
// no key).
//
// What the sky does is answered as Open-Meteo gives it: the WMO weather code and whether it is day
// (now.code, now.day, 1 or 0). The widget templates' mappings turn them into a glyph and an ambience.
//
// Where the place is comes from the household profile (the "places" field, shared with this plugin by
// the owner): its coordinates, never a name looked up. Times are the place's own (timezone=auto).

const API = "https://api.open-meteo.com/v1/forecast";

/**
 * @typedef {{ name: string, lat?: number, lon?: number }} Place
 * @typedef {{ settings: object, profile: { places?: Place[] } }} Context
 * @typedef {{ time: string, temp: number, kind: string }} Point
 */

/** What the WMO weather codes Open-Meteo answers with mean. */
const CODES = /** @type {Record<number, string>} */ ({
  0: "Clear sky",
  1: "Mainly clear",
  2: "Partly cloudy",
  3: "Overcast",
  45: "Fog",
  48: "Freezing fog",
  51: "Light drizzle",
  53: "Drizzle",
  55: "Heavy drizzle",
  56: "Freezing drizzle",
  57: "Freezing drizzle",
  61: "Light rain",
  63: "Rain",
  65: "Heavy rain",
  66: "Freezing rain",
  67: "Freezing rain",
  71: "Light snow",
  73: "Snow",
  75: "Heavy snow",
  77: "Snow grains",
  80: "Rain showers",
  81: "Rain showers",
  82: "Violent rain showers",
  85: "Snow showers",
  86: "Heavy snow showers",
  95: "Thunderstorm",
  96: "Thunderstorm with hail",
  99: "Thunderstorm with hail",
});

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
      'No place "' + name + '" is shared with open-meteo — set it under Settings → Household ' +
        "(and allow open-meteo to read your places)."
    );
  }
  if (typeof place.lat !== "number" || typeof place.lon !== "number") {
    throw new Error('The place "' + name + '" has no coordinates — set it under Settings → Household.');
  }
  return { lat: place.lat, lon: place.lon };
}

/**
 * series pairs Open-Meteo's parallel arrays of times and values into points of one kind.
 * @param {unknown} times
 * @param {unknown} values
 * @param {string} kind
 * @returns {Point[]}
 */
function series(times, values, kind) {
  if (!Array.isArray(times) || !Array.isArray(values)) return [];
  /** @type {Point[]} */
  const out = [];
  for (let i = 0; i < times.length && i < values.length; i++) {
    if (typeof values[i] === "number") out.push({ time: String(times[i]), temp: values[i], kind: kind });
  }
  return out;
}

globalThis.plugin = {
  tools: {
    /**
     * forecast answers the temperature now and over the next hours or days.
     * @param {{ place: string, span?: string }} args
     * @param {Context} ctx
     */
    forecast: async (args, ctx) => {
      const place = String(args.place || "").trim();
      if (!place) throw new Error("a place is required, such as home");
      const span = String(args.span || "hours");
      if (span !== "hours" && span !== "days") throw new Error("span must be hours or days");
      const at = coordinates(ctx, place);

      let url = API + "?latitude=" + at.lat + "&longitude=" + at.lon + "&current=temperature_2m,weather_code,is_day&timezone=auto";
      url += span === "hours" ? "&hourly=temperature_2m&forecast_hours=24" : "&daily=temperature_2m_max,temperature_2m_min&forecast_days=7";
      const r = await fetch(url);
      if (!r.ok) throw new Error("Open-Meteo answered " + (r.statusText || String(r.status)));
      /** @type {any} */
      const answer = await r.json();

      const current = answer.current || {};
      const code = typeof current.weather_code === "number" ? current.weather_code : null;
      const points =
        span === "hours"
          ? series(answer.hourly && answer.hourly.time, answer.hourly && answer.hourly.temperature_2m, "temp")
          : series(answer.daily && answer.daily.time, answer.daily && answer.daily.temperature_2m_max, "max").concat(
              series(answer.daily && answer.daily.time, answer.daily && answer.daily.temperature_2m_min, "min")
            );
      return JSON.stringify({
        place: place,
        now: {
          temp: typeof current.temperature_2m === "number" ? current.temperature_2m : null,
          code: code,
          day: current.is_day === 0 || current.is_day === 1 ? current.is_day : null,
          text: code === null ? "" : CODES[code] || "",
        },
        series: points,
      });
    },
  },
};
