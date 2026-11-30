// @ts-check
// Zero-build plugin authoring: plain JS + JSDoc, type-checked against nocturn.d.ts.
// This is the default — no bundler, no transpile. Nocturn loads this file as-is.
//
// A plugin defines its tools on globalThis.plugin.tools, by their names in plugin.json;
// each is `(args, ctx) => result` (ctx: its settings and granted profile fields), and
// the model sees it as <plugin>_<tool>, here weather_forecast. Every fetch/fs call
// routes through the built-in tool it wraps (fetch GET → http_read) and is decided
// there as the model's own call would be; a denied effect throws. The plugin's cage
// is plugin.json: "uses", the built-in tools it may call at all, and "hosts", the only
// hosts it reaches.

globalThis.plugin = {
  tools: {
    /**
     * @param {{ city: string }} args
     * @returns {Promise<string>}
     */
    forecast: async (args) => {
      const r = await fetch("https://wttr.in/" + encodeURIComponent(args.city) + "?format=3");
      if (!r.ok) throw new Error("weather lookup failed: " + r.status);
      return await r.text();
    },
  },
};
