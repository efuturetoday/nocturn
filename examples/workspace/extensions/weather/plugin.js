// @ts-check
// A plugin is JavaScript in the sandbox. It has no filesystem, no sockets and no clock — the only
// thing it can do is call the tools its manifest declared in "uses", and each of those is gated
// exactly as it would be for the model.
//
// Read plugin.json first: that manifest is the whole authority story, and it can be reviewed
// without running a line of this file.
//
// The tools are registered on globalThis.plugin.tools, by their names in plugin.json; the model
// sees this one as weather_forecast.
globalThis.plugin = {
  tools: {
    /**
     * @param {{ city: string }} args
     * @returns {Promise<string>}
     */
    forecast: async (args) => {
      const city = String(args.city || "").trim();
      if (!city) throw new Error("city is required");

      // fetch goes through http_read, decided as if the model had called it: the first request to
      // a host asks, and your answer is remembered at the scope you pick.
      const geo = await fetch(
        "https://geocoding-api.open-meteo.com/v1/search?count=1&name=" + encodeURIComponent(city),
      );
      if (!geo.ok) throw new Error("place lookup failed: " + geo.status);
      const place = ((await geo.json()).results || [])[0];
      if (!place) return "No place called " + city + ".";

      const wx = await fetch(
        "https://api.open-meteo.com/v1/forecast?current=temperature_2m&latitude=" +
          place.latitude + "&longitude=" + place.longitude,
      );
      if (!wx.ok) throw new Error("forecast failed: " + wx.status);
      const now = (await wx.json()).current;
      return place.name + ": " + now.temperature_2m + "°C";
    },
  },
};
