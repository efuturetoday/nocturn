/**
 * Widgets, their plugins' settings and the household profile in the demo (ADR-37, -38, -39).
 *
 * Nothing here is a special case: every widget comes from a template in a plugin manifest's
 * `widgets` entry (DEMO_PLUGINS, the extension points of the three catalog plugins: fuel prices,
 * departures, the weather), the templates the daemon lists are read off those manifests, and a
 * widget's request is enumerated from its source and its choices as the engine does it. What the
 * demo adds is sample answers, already mapped into each view's model. Home's arrangement is kept as
 * the daemon keeps it (`widget.layout`): every widget once, in order, at a size its view allows
 * (VIEW_SIZES, generated from the daemon's register).
 */

import type {
  Ambient,
  Block,
  ClientCommand,
  CountdownModel,
  FormSchema,
  Glyph,
  ListModel,
  Option,
  PluginSettings,
  Profile,
  ServerEvent,
  StatModel,
  TemplateRequest,
  Widget,
  WidgetControl,
  WidgetPin,
  WidgetRequest,
  WidgetRequestTool,
  WidgetTemplate,
} from '../../protocol/nocturn-protocol';
import { VIEW_SIZES } from '../../protocol/view-sizes';
import type { DemoContext, DemoDomain } from '../demo-domain';
import { DEMO_WORK } from './work';

/** A template as plugin.json declares it, for the parts the demo reads. */
interface DemoTemplate {
  id: string;
  title: string;
  description: string;
  params?: FormSchema;
  source: { tool: string; args: Record<string, string> };
  view: Record<string, unknown>;
  controls: Record<string, Record<string, unknown>>[];
}

/** The extension points of one demo plugin.json. */
export interface DemoPlugin {
  name: string;
  title: string;
  description: string;
  tools: string[];
  hosts: string[];
  profile: string[];
  settings?: FormSchema;
  credentials?: { name: string; label: string; host: string }[];
  widgets: DemoTemplate[];
}

const FUELS: Option[] = [
  { label: 'E5', value: 'e5' },
  { label: 'E10', value: 'e10' },
  { label: 'Diesel', value: 'diesel' },
];
const SPANS: Option[] = [
  { label: 'Hours', value: 'hours' },
  { label: 'Days', value: 'days' },
];

/** The weather templates' glyph and ambience, chosen by their mappings' lookups of the sky. */
const SKY = { from: 'sky' };
const AIR = { from: 'air' };

/** The three catalog plugins' extension points, as their plugin.json declare them. */
export const DEMO_PLUGINS: readonly DemoPlugin[] = [
  {
    name: 'fuel-prices',
    title: 'Fuel prices',
    description:
      'Fuel prices at the stations near one of your places in Germany, cheapest first, from Tankerkönig. Needs your places shared with it (Settings → Household) and, for live prices, a free Tankerkönig API key; without one it shows sample stations.',
    tools: ['fuel-prices_stations'],
    hosts: ['creativecommons.tankerkoenig.de'],
    profile: ['places'],
    settings: {
      type: 'object',
      properties: {
        radius: { type: 'integer', title: 'Search radius (km)', minimum: 1, maximum: 25, default: 5 },
      },
    },
    credentials: [{ name: 'apikey', label: 'Tankerkönig API key', host: 'creativecommons.tankerkoenig.de' }],
    widgets: [
      {
        id: 'cheapest',
        title: 'Cheapest fuel',
        description: 'The cheapest station near a place, for one fuel.',
        params: {
          type: 'object',
          properties: {
            place: { type: 'string', title: 'Place', default: 'home', maxLength: 64 },
            fuel: { type: 'string', title: 'Fuel', enum: ['e5', 'e10', 'diesel'], default: 'e5' },
          },
        },
        source: { tool: 'stations', args: { place: '{{param.place}}', fuel: '{{param.fuel}}' } },
        view: { stat: { value: 'price', unit: '€', caption: 'name', glyph: 'fuel' } },
        controls: [
          { segment: { param: 'fuel', options: FUELS } },
          { picker: { param: 'place', places: true } },
          { drill: { label: 'All stations', view: { list: { items: 'stations', title: 'name' } } } },
        ],
      },
      {
        id: 'nearby',
        title: 'Fuel nearby',
        description: 'The stations near a place, cheapest first, for one fuel.',
        params: {
          type: 'object',
          properties: {
            place: { type: 'string', title: 'Place', default: 'home', maxLength: 64 },
            fuel: { type: 'string', title: 'Fuel', enum: ['e5', 'e10', 'diesel'], default: 'e5' },
          },
        },
        source: { tool: 'stations', args: { place: '{{param.place}}', fuel: '{{param.fuel}}' } },
        view: { list: { items: 'stations', title: 'name' } },
        controls: [{ segment: { param: 'fuel', options: FUELS } }, { picker: { param: 'place', places: true } }],
      },
    ],
  },
  {
    name: 'db-departures',
    title: 'Train departures',
    description:
      'The next trains and buses from a station in Germany, or from the stop nearest one of your places, through the community-run v6.db.transport.rest. No account, no key; a place needs to be shared with it (Settings → Household).',
    tools: ['db-departures_departures'],
    hosts: ['v6.db.transport.rest'],
    profile: ['places'],
    widgets: [
      {
        id: 'departures',
        title: 'Departures',
        description: 'The next trains and buses from a station, or from the stop nearest a place.',
        params: {
          type: 'object',
          properties: { station: { type: 'string', title: 'Station or place', default: 'home', maxLength: 64 } },
        },
        source: { tool: 'departures', args: { station: '{{param.station}}' } },
        view: { list: { items: 'departures', title: 'line' } },
        controls: [
          { picker: { param: 'station', places: true } },
          { drill: { label: 'Next', view: { countdown: { at: 'next', glyph: 'train-front' } } } },
        ],
      },
    ],
  },
  {
    name: 'open-meteo',
    title: 'Temperature (Open-Meteo)',
    description:
      'The temperature now and over the next day or week at one of your places, from Open-Meteo, with widgets for the home panel. No account, no key; a place with coordinates needs to be shared with it (Settings → Household).',
    tools: ['open-meteo_forecast'],
    hosts: ['api.open-meteo.com'],
    profile: ['places'],
    widgets: [
      {
        id: 'now',
        title: 'Temperature now',
        description: 'The temperature at a place now, and what the sky is doing.',
        params: {
          type: 'object',
          properties: { place: { type: 'string', title: 'Place', default: 'home', maxLength: 64 } },
        },
        source: { tool: 'forecast', args: { place: '{{param.place}}', span: 'hours' } },
        view: { stat: { value: 'temp', unit: '°C', caption: 'text', glyph: SKY, ambient: AIR } },
        controls: [{ picker: { param: 'place', places: true } }],
      },
      {
        id: 'curve',
        title: 'Temperature',
        description: 'The temperature over the next day or the next week at a place.',
        params: {
          type: 'object',
          properties: {
            place: { type: 'string', title: 'Place', default: 'home', maxLength: 64 },
            span: { type: 'string', title: 'Span', enum: ['hours', 'days'], default: 'hours' },
          },
        },
        source: { tool: 'forecast', args: { place: '{{param.place}}', span: '{{param.span}}' } },
        view: { chart: { data: 'series' } },
        controls: [
          { segment: { param: 'span', options: SPANS } },
          { picker: { param: 'place', places: true } },
          { drill: { label: 'Now', view: { stat: { value: 'temp', unit: '°C', glyph: SKY, ambient: AIR } } } },
        ],
      },
    ],
  },
];

/** The templates as widget.list lists them, each with its request as the install accepted it (the
    three plugins are installed). */
export function demoTemplates(): WidgetTemplate[] {
  return DEMO_PLUGINS.flatMap((p) => {
    const requests = catalogTemplates(p, Date.now());
    return p.widgets.map((t, i) => {
      const { preview: _preview, ...request } = requests[i];
      return {
        plugin: p.name,
        id: t.id,
        title: t.title,
        description: t.description,
        view: Object.keys(t.view)[0],
        ...(t.params ? { params: t.params } : {}),
        request: { ...request, accepted: true },
      };
    });
  });
}

// ── sample answers, mapped ────────────────────────────────────────────────────

type Fuel = 'e5' | 'e10' | 'diesel';

interface Station {
  name: string;
  street: string;
  dist: number;
  e5: number;
  e10: number;
  diesel: number;
}

const STATIONS: Record<string, Station[]> = {
  home: [
    { name: 'Aral', street: 'Hauptstraße 12', dist: 0.8, e5: 1.729, e10: 1.669, diesel: 1.599 },
    { name: 'Shell', street: 'Kantstraße 3', dist: 1.4, e5: 1.749, e10: 1.689, diesel: 1.619 },
    { name: 'Jet', street: 'Am Ring 40', dist: 2.1, e5: 1.699, e10: 1.639, diesel: 1.579 },
    { name: 'Esso', street: 'Lindenallee 7', dist: 3.0, e5: 1.759, e10: 1.699, diesel: 1.629 },
    { name: 'Total', street: 'Bahnhofstraße 21', dist: 4.6, e5: 1.739, e10: 1.679, diesel: 1.609 },
  ],
  work: [
    { name: 'HEM', street: 'Friedrichstraße 80', dist: 0.5, e5: 1.779, e10: 1.719, diesel: 1.649 },
    { name: 'Star', street: 'Torstraße 9', dist: 1.9, e5: 1.709, e10: 1.649, diesel: 1.589 },
  ],
};

function stationsOf(place: string, fuel: string): (Station & { price: number })[] {
  const f: Fuel = fuel === 'e10' || fuel === 'diesel' ? fuel : 'e5';
  return (STATIONS[place] ?? STATIONS['home']).map((s) => ({ ...s, price: s[f] })).sort((a, b) => a.price - b.price);
}

const euro = (n: number): string => `${n.toFixed(3)} €`;

interface Departure {
  line: string;
  direction: string;
  min: number;
  delay: number;
}

const DEPARTURES: Record<string, Departure[]> = {
  home: [
    { line: 'S5', direction: 'Potsdam Hbf', min: 3, delay: 0 },
    { line: 'RE1', direction: 'Magdeburg Hbf', min: 9, delay: 3 },
    { line: 'S7', direction: 'Ahrensfelde', min: 12, delay: 0 },
    { line: 'U2', direction: 'Pankow', min: 15, delay: 0 },
    { line: 'S5', direction: 'Strausberg Nord', min: 21, delay: 1 },
    { line: 'RB14', direction: 'Nauen', min: 27, delay: 0 },
  ],
  work: [
    { line: 'U6', direction: 'Alt-Tegel', min: 2, delay: 0 },
    { line: 'S1', direction: 'Wannsee', min: 6, delay: 2 },
    { line: 'M1', direction: 'Rosenthal Nord', min: 11, delay: 0 },
  ],
};

const STOPS: Record<string, string> = { home: 'Berlin-Charlottenburg', work: 'Berlin Friedrichstraße' };

function clock(at: number): string {
  const d = new Date(at);
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

/** The sky at each place, as the template's lookups map Open-Meteo's weather code and whether it is
    day: a glyph and an ambience. Home's rains. */
const NOW: Record<string, { temp: number; text: string; glyph: Glyph; ambient?: Ambient }> = {
  home: { temp: 7, text: 'Light rain', glyph: 'cloud-rain', ambient: 'rain' },
  work: { temp: 8, text: 'Overcast', glyph: 'cloud' },
};

/** A place's sky as the stat of the weather templates draws it. */
function skyStat(place: string): StatModel {
  const n = NOW[place] ?? NOW['home'];
  return { value: n.temp, unit: '°C', caption: n.text, glyph: n.glyph, ...(n.ambient ? { ambient: n.ambient } : {}) };
}

/** The temperature curve: 24 hourly points, or seven days of highs and lows. */
function series(place: string, span: string, now: number): { time: string; temp: number; kind: string }[] {
  const base = (NOW[place] ?? NOW['home']).temp;
  const start = new Date(now);
  start.setMinutes(0, 0, 0);
  if (span === 'days') {
    const out: { time: string; temp: number; kind: string }[] = [];
    for (let d = 0; d < 7; d++) {
      const day = new Date(start);
      day.setDate(day.getDate() + d);
      day.setHours(12);
      const swing = Math.round(Math.sin(d / 1.6) * 3);
      out.push({ time: day.toISOString(), temp: base + 4 + swing, kind: 'max' });
      out.push({ time: day.toISOString(), temp: base - 3 + swing, kind: 'min' });
    }
    return out;
  }
  return Array.from({ length: 24 }, (_, h) => {
    const at = new Date(start.getTime() + h * 3_600_000);
    const temp = base + Math.round(Math.sin(((at.getHours() - 9) / 24) * 2 * Math.PI) * 40) / 10;
    return { time: at.toISOString(), temp, kind: 'temp' };
  });
}

/** The chart view's model: a Vega-Lite spec with the records put in as its inline data, exactly as
    the daemon's chart view renders one. */
function chartBlock(title: string, values: unknown[], span: string): Block {
  return {
    kind: 'chart',
    title,
    body: JSON.stringify({
      mark: { type: 'line', interpolate: 'monotone', point: span === 'days' },
      encoding: {
        x: {
          field: 'time',
          type: 'temporal',
          title: null,
          axis: { format: span === 'days' ? '%a' : '%H:%M', tickCount: span === 'days' ? 7 : 4 },
        },
        y: { field: 'temp', type: 'quantitative', title: '°C', scale: { zero: false } },
        color: { field: 'kind', type: 'nominal', legend: span === 'days' ? { title: null, orient: 'top' } : null },
      },
      height: 140,
      data: { values },
    }),
  };
}

/** A widget's state the demo keeps: its template, its parameters, its run. */
export interface DemoWidget {
  name: string;
  title: string;
  plugin: string;
  template: string;
  params: Record<string, string>;
  status: string;
  lastRun?: number;
  /** The run before's figure, for the trend. */
  previous?: number;
}

/** What a template's source answers, mapped: its view's model and its drill-ins' details by index. */
interface Answer {
  model: unknown;
  details: Record<number, { kind: string; model: unknown }>;
}

/** The sample answer of each template, by `<plugin>/<template>`: data, as a fixture would be. */
const ANSWERS: Record<string, (w: DemoWidget, place: string, now: number) => Answer> = {
  'fuel-prices/cheapest': (w, place) => {
    const fuel = w.params['fuel'] ?? 'e5';
    const list = stationsOf(place, fuel);
    const best = list[0];
    const stat: StatModel = {
      value: best.price,
      unit: '€',
      label: FUELS.find((f) => f.value === fuel)?.label,
      caption: `${best.name} · ${best.street}`,
      glyph: 'fuel',
    };
    if (w.previous !== undefined && w.previous !== best.price) {
      stat.trend = {
        direction: best.price > w.previous ? 'up' : 'down',
        delta: Math.round((best.price - w.previous) * 1000) / 1000,
      };
    }
    return { model: stat, details: { 2: { kind: 'list', model: stationRows(list) } } };
  },
  'fuel-prices/nearby': (w, place) => ({
    model: stationRows(stationsOf(place, w.params['fuel'] ?? 'e5')),
    details: {},
  }),
  'db-departures/departures': (_w, place, now) => {
    const deps = DEPARTURES[place] ?? DEPARTURES['home'];
    const list: ListModel = {
      items: deps.slice(0, 5).map((d) => ({
        title: d.line,
        subtitle: d.direction,
        trailing: clock(now + (d.min + d.delay) * 60_000),
        badge: d.delay ? `+${d.delay}` : '',
      })),
      more: Math.max(0, deps.length - 5),
    };
    const next = deps[0];
    const at = now + (next.min + next.delay) * 60_000;
    const cd: CountdownModel = {
      at: new Date(at).toISOString(),
      seconds: (at - now) / 1000,
      label: STOPS[place] ?? place,
      caption: `${next.line} → ${next.direction}`,
      glyph: 'train-front',
    };
    return { model: list, details: { 1: { kind: 'countdown', model: cd } } };
  },
  'open-meteo/curve': (w, place, now) => {
    const span = w.params['span'] ?? 'hours';
    return {
      model: { block: chartBlock(span === 'days' ? 'Next 7 days' : 'Next 24 hours', series(place, span, now), span) },
      details: { 2: { kind: 'stat', model: skyStat(place) } },
    };
  },
  'open-meteo/now': (_w, place) => ({ model: skyStat(place), details: {} }),
};

function stationRows(list: (Station & { price: number })[]): ListModel {
  return {
    items: list.map((s) => ({ title: s.name, subtitle: s.street, trailing: euro(s.price), badge: `${s.dist} km` })),
  };
}

function answer(w: DemoWidget, now: number): Answer {
  const place = w.params['place'] ?? w.params['station'] ?? 'home';
  return ANSWERS[`${w.plugin}/${w.template}`]?.(w, place, now) ?? { model: undefined, details: {} };
}

function templateOf(w: DemoWidget): DemoTemplate | undefined {
  return DEMO_PLUGINS.find((p) => p.name === w.plugin)?.widgets.find((t) => t.id === w.template);
}

/** A control's kind and configuration, as a one-key object names them. */
function variant(c: Record<string, Record<string, unknown>>): [string, Record<string, unknown>] {
  return Object.entries(c)[0];
}

/** The values a choice offers: its options, or the household's places. */
function offered(cfg: Record<string, unknown>, places: string[]): Option[] {
  return cfg['places'] ? places.map((p) => ({ label: p, value: p })) : ((cfg['options'] as Option[]) ?? []);
}

/** A control as widget.list shows it: its kind and its model, places offered from the profile. */
function controlsOf(w: DemoWidget, places: string[]): WidgetControl[] {
  return (templateOf(w)?.controls ?? []).map((c) => {
    const [kind, cfg] = variant(c);
    if (kind === 'segment' || kind === 'picker') {
      const param = String(cfg['param']);
      const label = cfg['label'] as string | undefined;
      return {
        kind,
        model: { param, ...(label ? { label } : {}), options: offered(cfg, places), selected: w.params[param] ?? '' },
      };
    }
    return { kind, model: { label: String(cfg['label'] ?? kind) } };
  });
}

/** Every value a control may set, as the engine enumerates a request. */
function choicesOf(w: DemoWidget, places: string[]): Record<string, string[]> {
  const out: Record<string, string[]> = {};
  for (const c of templateOf(w)?.controls ?? []) {
    const [kind, cfg] = variant(c);
    if (kind === 'segment' || kind === 'picker') out[String(cfg['param'])] = offered(cfg, places).map((o) => o.value);
  }
  return out;
}

function hashOf(text: string): string {
  let h = 0x811c9dc5;
  for (let i = 0; i < text.length; i++) h = Math.imul(h ^ text.charCodeAt(i), 0x01000193) >>> 0;
  return h.toString(16).padStart(8, '0') + text.length.toString(16).padStart(8, '0');
}

/** The widget's request: its source tool with every target its choices reach, and the plugin's own
    reach (the hosts it declares), each proposed Allow, as accepting would write them. */
export function requestOf(w: DemoWidget, places: string[]): WidgetRequest {
  const t = templateOf(w);
  const plugin = DEMO_PLUGINS.find((p) => p.name === w.plugin);
  const tool = `${w.plugin}_${t?.source.tool ?? ''}`;
  const target = /param\.(\w+)/.exec(Object.values(t?.source.args ?? {})[0] ?? '')?.[1] ?? '';
  const choices = choicesOf(w, places);
  const targets = target ? [...new Set([w.params[target], ...(choices[target] ?? [])])].filter(Boolean) : [];
  const accepted = w.status !== 'pending';
  const held = accepted ? 'allow' : 'off';
  const tools: WidgetRequestTool[] = [
    { tool, node: `plugin/${w.plugin}/${t?.source.tool}`, targets, proposed: 'allow', held },
    {
      tool: 'http_read',
      node: 'base/http_read',
      targets: plugin?.hosts ?? [],
      proposed: 'allow',
      held,
      via: tool,
    } as WidgetRequestTool,
  ];
  return {
    name: w.name,
    kind: 'widget',
    holder: `widget:${w.name}`,
    hash: hashOf(JSON.stringify([w.name, w.params, tools.map((x) => [x.tool, x.targets])])),
    accepted,
    tools,
  };
}

/**
 * A plugin's templates as the catalog lists them before it is installed (`LibraryEntry.templates`):
 * each one's request, a parameter a picker sets over the household's places said as `{{places}}`, one
 * a segment sets enumerated, and its preview: the template's widget drawn from the sample answer at
 * its default parameters, as the daemon draws it from the template's demo answer.
 */
export function catalogTemplates(p: DemoPlugin, now: number): TemplateRequest[] {
  return p.widgets.map((t) => {
    const params = Object.fromEntries(
      Object.entries(t.params?.properties ?? {}).map(([k, v]) => [
        k,
        String((v as { default?: unknown }).default ?? ''),
      ]),
    );
    const w: DemoWidget = { name: t.id, title: t.title, plugin: p.name, template: t.id, params, status: 'ok' };
    const choices = choicesOf(w, ['{{places}}']);
    let calls: Record<string, string>[] = [{}];
    for (const [k, v] of Object.entries(t.source.args)) {
      const free = /^\{\{param\.(\w+)\}\}$/.exec(v)?.[1];
      const values = free ? (choices[free] ?? [`{{param.${free}}}`]) : [v];
      calls = calls.flatMap((c) => values.map((x) => ({ ...c, [k]: x })));
    }
    const a = answer(w, now);
    return {
      plugin: p.name,
      id: t.id,
      title: t.title,
      description: t.description,
      holder: `widget:${p.name}/${t.id}`,
      hash: hashOf(JSON.stringify([p.name, t.id, t.source])),
      calls: calls.map((c) => ({ tool: `${p.name}_${t.source.tool}`, args: JSON.stringify(c), attended: false })),
      params: Object.fromEntries(
        Object.keys(params).map((k) => [
          k,
          choices[k]?.[0] === '{{places}}' ? "the household's places" : (choices[k] ?? ['any']).join(', '),
        ]),
      ),
      everySeconds: p.name === 'db-departures' ? 120 : p.name === 'open-meteo' ? 1800 : 900,
      runs: p.name === 'db-departures' ? 'watched' : 'background',
      places: ['chat', 'pinned'],
      hosts: p.hosts,
      uses: ['http_read'],
      accepted: false,
      ...(a.model === undefined ? {} : { preview: { view: Object.keys(t.view)[0], model: a.model } }),
    };
  });
}

// ── the watches ───────────────────────────────────────────────────────────────

/** A watch the demo keeps: what it follows, its description as the assistant wrote it (a source, a
    refresh, a mapping, a condition and actions), the calls its request lists, and where it stands. */
export interface DemoWatch {
  name: string;
  title: string;
  item?: string;
  status: string;
  lastRun?: number;
  spec: Record<string, unknown>;
  /** The request's calls; `held` follows the status. */
  tools: Omit<WidgetRequestTool, 'held'>[];
}

const DHL = 'https://api-eu.dhl.com/track/shipments?trackingNumber=00340434161094042557';

/** The demo's watches: the parcel the assistant follows (accepted, running), and the pickup it
    proposed in the same chat, whose request waits for the owner. */
export function demoWatches(now: number): DemoWatch[] {
  const parcel = (more: Record<string, unknown>) => ({
    source: { tool: 'http_read', args: { url: DHL } },
    refresh: { interval: { every: '30m', from: '07:00', to: '21:00' } },
    map: { values: { status: '$.shipments[0].status.statusCode' } },
    item: DEMO_WORK.parcel,
    ...more,
  });
  const reach: DemoWatch['tools'] = [
    { tool: 'http_read', node: 'builtin/http_read', targets: ['api-eu.dhl.com'], proposed: 'allow' },
  ];
  return [
    {
      name: 'parcel',
      title: 'Parcel tracking',
      item: DEMO_WORK.parcel,
      status: 'ok',
      lastRun: now - 12 * 60_000,
      spec: parcel({
        name: 'parcel',
        title: 'Parcel tracking',
        when: { changed: { value: 'status' } },
        then: [{ append_history: { line: 'DHL: {{value.status}}' } }],
      }),
      tools: reach,
    },
    {
      name: 'parcel-pickup',
      title: 'Parcel ready for pickup',
      item: DEMO_WORK.parcel,
      status: 'pending',
      spec: parcel({
        name: 'parcel-pickup',
        title: 'Parcel ready for pickup',
        when: { predicate: { all: [{ value: 'status', op: 'eq', to: 'ready-for-pickup' }] } },
        then: [
          { notify: { title: 'Your parcel is ready to pick up', message: 'At the post office, Lindenstraße 4' } },
          { update_item: { fields: { place: 'Post office, Lindenstraße 4' } } },
        ],
      }),
      tools: reach,
    },
  ];
}

/** A watch as widget.list shows it. */
export function watchView(w: DemoWatch, now: number): Widget {
  return {
    name: w.name,
    title: w.title,
    kind: 'watch',
    status: w.status,
    ...(w.item ? { item: w.item } : {}),
    ...(w.lastRun ? { lastRun: new Date(w.lastRun).toISOString() } : {}),
    ...(w.status === 'ok' ? { nextRun: new Date(now + 18 * 60_000).toISOString() } : {}),
    by: 'chat:f7e8d9c0b1a2',
    spec: w.spec,
  };
}

/** A watch's request: its source's reach, held once it is accepted. */
export function watchRequest(w: DemoWatch): WidgetRequest {
  const held = w.status === 'pending' ? 'off' : 'allow';
  const tools: WidgetRequestTool[] = w.tools.map((t) => ({ ...t, held }));
  return {
    name: w.name,
    kind: 'watch',
    holder: `watch:${w.name}`,
    hash: hashOf(JSON.stringify([w.name, w.spec, tools.map((x) => [x.tool, x.targets])])),
    accepted: w.status !== 'pending',
    tools,
  };
}

// ── the profile ───────────────────────────────────────────────────────────────

function demoProfile(): Profile {
  return {
    places: [
      { name: 'home', address: 'Hauptstraße 1, 10827 Berlin', lat: 52.4862, lon: 13.3517 },
      { name: 'work', address: 'Friedrichstraße 100, 10117 Berlin', lat: 52.5191, lon: 13.3888 },
    ],
    language: 'de-DE',
    units: 'metric',
    timeZone: 'Europe/Berlin',
    missing: [],
    access: DEMO_PLUGINS.map((p) => ({
      extension: p.name,
      fields: p.profile.map((f) => ({ field: f, granted: true })),
    })),
  };
}

/** What the profile lacks, as profile.Missing says it. */
export function missingOf(p: Profile): string[] {
  const out: string[] = [];
  if (!p.places.some((pl) => pl.name.toLowerCase() === 'home')) out.push('places.home');
  if (!p.language) out.push('language');
  if (!p.units) out.push('units');
  if (!p.timeZone) out.push('timeZone');
  return out;
}

// ── the domain ────────────────────────────────────────────────────────────────

/** The demo's first widgets: one of each plugin's, already accepted and run. */
function demoWidgets(now: number): DemoWidget[] {
  const ran = now - 4 * 60_000;
  const at = (name: string, title: string, plugin: string, template: string, params: Record<string, string>) => ({
    name,
    title,
    plugin,
    template,
    params,
    status: 'ok',
    lastRun: ran,
  });
  return [
    { ...at('fuel-home', 'Cheapest fuel', 'fuel-prices', 'cheapest', { place: 'home', fuel: 'e5' }), previous: 1.719 },
    at('temperature-now', 'Temperature now', 'open-meteo', 'now', { place: 'home' }),
    { ...at('trains-home', 'Departures', 'db-departures', 'departures', { station: 'home' }), lastRun: now - 60_000 },
    at('temperature', 'Temperature', 'open-meteo', 'curve', { place: 'home', span: 'hours' }),
  ];
}

/** The view kind a demo widget draws. */
function viewOf(w: DemoWidget): string {
  return Object.keys(templateOf(w)?.view ?? {})[0] ?? '';
}

/** Home with every widget once: a pin whose widget is gone leaves, a widget without one follows at
    its view's default size. */
export function settledHome(home: readonly WidgetPin[], widgets: readonly DemoWidget[]): WidgetPin[] {
  const names = new Set(widgets.map((w) => w.name));
  const out = home.filter((p) => names.has(p.name));
  for (const w of widgets) {
    if (!out.some((p) => p.name === w.name)) out.push({ name: w.name, size: VIEW_SIZES[viewOf(w)]?.size ?? 'wide' });
  }
  return out;
}

/** An arrangement as the daemon takes it: Home in the pins' order, the widgets they leave out after
    them; or why it is refused (a widget that is none, named twice, at a size its view refuses). */
export function arranged(
  home: readonly WidgetPin[],
  pins: readonly WidgetPin[],
  widgets: readonly DemoWidget[],
): WidgetPin[] | string {
  const seen = new Set<string>();
  for (const p of pins) {
    const w = widgets.find((x) => x.name === p.name);
    if (!w) return `no widget "${p.name}"`;
    if (seen.has(p.name)) return `"${p.name}" is named twice`;
    seen.add(p.name);
    const sizes = VIEW_SIZES[viewOf(w)]?.sizes ?? [];
    if (!sizes.includes(p.size)) return `"${p.name}": a ${viewOf(w)} is drawn ${sizes.join(' or ')}, not ${p.size}`;
  }
  return [...pins.map((p) => ({ ...p })), ...home.filter((p) => !seen.has(p.name))];
}

export function widgetsDomain(ctx: DemoContext): DemoDomain {
  let profile = demoProfile();
  let widgets = demoWidgets(ctx.now());
  let watches = demoWatches(ctx.now());
  const findWatch = (name: string): DemoWatch | undefined => watches.find((w) => w.name === name);
  const watchUpdate = (w: DemoWatch): void =>
    ctx.soon({ type: 'widget.update', ws: ctx.ws, name: w.name, widget: watchView(w, ctx.now()) });
  let home = settledHome([], widgets);
  /** Each plugin's stored settings, and which of its credentials hold a value (never the value). */
  const stored: Record<
    string,
    { values: Record<string, string>; held: Set<string>; secrets?: Record<string, string> }
  > = {
    'fuel-prices': { values: { radius: '5' }, held: new Set() },
  };

  function settingsOf(name: string): PluginSettings | null {
    const p = DEMO_PLUGINS.find((x) => x.name === name);
    if (!p) return null;
    const s = stored[name] ?? { values: {}, held: new Set<string>() };
    const credentials = (p.credentials ?? []).map((c) => ({
      name: c.name,
      label: c.label,
      host: c.host,
      set: s.held.has(c.name),
      ...(s.secrets?.[c.name] ? { secret: s.secrets[c.name] } : {}),
    }));
    return {
      plugin: name,
      ...(p.settings ? { schema: p.settings } : {}),
      values: { ...s.values },
      credentials,
      missing: credentials.filter((c) => !c.set).map((c) => c.name),
    };
  }

  const places = (): string[] => profile.places.map((p) => p.name);
  const find = (name: string): DemoWidget | undefined => widgets.find((w) => w.name === name);

  function widgetView(w: DemoWidget): Widget {
    const t = templateOf(w);
    const model = w.status === 'pending' ? undefined : answer(w, ctx.now()).model;
    return {
      name: w.name,
      title: w.title,
      kind: 'widget',
      status: w.status,
      ...(t ? { view: Object.keys(t.view)[0] } : {}),
      ...(model !== undefined ? { model } : {}),
      controls: controlsOf(w, places()),
      template: `${w.plugin}/${w.template}`,
      ...(w.lastRun ? { lastRun: new Date(w.lastRun).toISOString() } : {}),
      ...(w.status === 'ok' ? { nextRun: new Date(ctx.now() + 10 * 60_000).toISOString() } : {}),
      by: 'owner',
      spec: {
        name: w.name,
        title: w.title,
        source: { tool: `${w.plugin}_${t?.source.tool}`, args: t?.source.args },
        params: { ...w.params },
        view: t?.view,
        controls: t?.controls,
        template: { plugin: w.plugin, id: w.template, params: { ...w.params } },
      },
    };
  }

  const update = (w: DemoWidget): void =>
    ctx.soon({ type: 'widget.update', ws: ctx.ws, name: w.name, widget: widgetView(w) });
  /** Home after the widgets changed: told to every device when it moved. */
  const resettle = (): void => {
    const next = settledHome(home, widgets);
    const same =
      next.length === home.length && next.every((p, i) => p.name === home[i].name && p.size === home[i].size);
    home = next;
    if (!same) ctx.soon({ type: 'widget.layout', ws: ctx.ws, home: [...home] });
  };
  const sendRequest = (w: DemoWidget): void =>
    ctx.soon({ type: 'widget.request', ws: ctx.ws, request: requestOf(w, places()) });
  const refused = (text: string): true => {
    ctx.soon({ type: 'error', text });
    return true;
  };
  const profileEvent = (): ServerEvent => ({
    type: 'profile',
    ws: ctx.ws,
    profile: { ...profile, missing: missingOf(profile) },
  });

  return {
    handle(cmd: ClientCommand): boolean {
      switch (cmd.cmd) {
        case 'widget.list':
          ctx.soon({
            type: 'widget.list',
            ws: cmd.ws,
            widgets: [...widgets.map(widgetView), ...watches.map((w) => watchView(w, ctx.now()))],
            home: [...home],
            templates: demoTemplates(),
          });
          return true;
        case 'widget.layout': {
          const next = arranged(home, cmd.home ?? [], widgets);
          if (typeof next === 'string') return refused(`widget.layout: ${next}`);
          home = next;
          ctx.soon({ type: 'widget.layout', ws: cmd.ws, home: [...home] });
          return true;
        }
        case 'widget.refresh': {
          const watch = findWatch(cmd.name);
          if (watch) {
            if (watch.status === 'ok') watch.lastRun = ctx.now();
            watchUpdate(watch);
            return true;
          }
          const w = find(cmd.name);
          if (!w) return refused(`widget.refresh: no widget "${cmd.name}"`);
          if (w.status === 'ok') w.lastRun = ctx.now();
          update(w);
          return true;
        }
        case 'widget.delete':
          widgets = widgets.filter((w) => w.name !== cmd.name);
          watches = watches.filter((w) => w.name !== cmd.name);
          ctx.soon({ type: 'widget.update', ws: cmd.ws, name: cmd.name, removed: true });
          resettle();
          return true;
        case 'widget.request': {
          const watch = findWatch(cmd.name);
          if (watch) {
            ctx.soon({ type: 'widget.request', ws: ctx.ws, request: watchRequest(watch) });
            return true;
          }
          const w = find(cmd.name);
          if (!w) return refused(`widget.request: no widget "${cmd.name}"`);
          sendRequest(w);
          return true;
        }
        case 'widget.create': {
          const from = cmd.from;
          const t = from && DEMO_PLUGINS.find((p) => p.name === from.plugin)?.widgets.find((x) => x.id === from.id);
          if (!from || !t) return refused('widget.create: no such template');
          if (find(cmd.name)) return refused(`widget.create: a widget "${cmd.name}" exists`);
          const params: Record<string, string> = {};
          for (const [k, p] of Object.entries(t.params?.properties ?? {})) {
            if (p.default !== undefined) params[k] = String(p.default);
          }
          Object.assign(params, from.params ?? {});
          const w: DemoWidget = {
            name: cmd.name,
            title: cmd.title || t.title,
            plugin: from.plugin,
            template: from.id,
            params,
            status: 'pending',
          };
          widgets = [...widgets, w];
          update(w);
          resettle();
          sendRequest(w);
          return true;
        }
        case 'widget.set': {
          const spec = (cmd.widget ?? {}) as { name?: string; title?: string; params?: Record<string, string> };
          const w = spec.name ? find(spec.name) : undefined;
          if (!w) return refused('widget.set: no such widget');
          w.title = spec.title || w.title;
          w.params = { ...w.params, ...(spec.params ?? {}) };
          w.status = 'pending';
          update(w);
          sendRequest(w);
          return true;
        }
        case 'widget.accept': {
          const watch = findWatch(cmd.name);
          if (watch) {
            if (watchRequest(watch).hash !== cmd.hash) {
              return refused('widget.accept: the request changed since it was shown; look at it again');
            }
            watch.status = 'ok';
            watch.lastRun = ctx.now();
            watchUpdate(watch);
            ctx.soon({ type: 'widget.request', ws: ctx.ws, request: watchRequest(watch) });
            ctx.soon({ type: 'permission.changed', ws: cmd.ws });
            return true;
          }
          const w = find(cmd.name);
          if (!w) return refused(`widget.accept: no widget "${cmd.name}"`);
          if (requestOf(w, places()).hash !== cmd.hash) {
            return refused('widget.accept: the request changed since it was shown; look at it again');
          }
          w.status = 'ok';
          w.lastRun = ctx.now();
          update(w);
          sendRequest(w);
          ctx.soon({ type: 'permission.changed', ws: cmd.ws });
          return true;
        }
        case 'widget.control': {
          const w = find(cmd.name);
          const c = w && templateOf(w)?.controls[cmd.index];
          if (!w || !c) return refused('widget.control: no such control');
          const [kind, cfg] = variant(c);
          if (kind === 'segment' || kind === 'picker') {
            const value = String((cmd.input as { value?: unknown } | undefined)?.value ?? '');
            const param = String(cfg['param']);
            if (!(choicesOf(w, places())[param] ?? []).includes(value)) {
              return refused(`widget.control: "${value}" is not one of the options`);
            }
            const before = answer(w, ctx.now()).model as StatModel | undefined;
            w.params = { ...w.params, [param]: value };
            w.previous = typeof before?.value === 'number' ? before.value : undefined;
            w.lastRun = ctx.now();
            ctx.soon({ type: 'widget.control', ws: cmd.ws, name: w.name, index: cmd.index });
            update(w);
            return true;
          }
          const result = answer(w, ctx.now()).details[cmd.index];
          ctx.soon({ type: 'widget.control', ws: cmd.ws, name: w.name, index: cmd.index, result });
          return true;
        }
        case 'plugin.settings': {
          const s = settingsOf(cmd.plugin);
          if (!s) return refused(`plugin.settings: no plugin "${cmd.plugin}"`);
          ctx.soon({ type: 'plugin.settings', ws: cmd.ws, settings: s });
          return true;
        }
        case 'secret.bind': {
          // A plugin's credential given one of the owner's secrets points at it (`<plugin>/<credential>`).
          const [plugin, credential] = cmd.consumer.split('/');
          const p = DEMO_PLUGINS.find((x) => x.name === plugin);
          const cred = p && (p.credentials ?? []).find((c) => !credential || c.name === credential);
          if (!p || !cred) return false;
          const s = (stored[p.name] ??= { values: {}, held: new Set() });
          s.held.add(cred.name);
          s.secrets = { ...s.secrets, [cred.name]: cmd.alias };
          ctx.soon({ type: 'secret.bound', ws: cmd.ws, consumer: cmd.consumer, alias: cmd.alias });
          ctx.soon({ type: 'plugin.settings', ws: cmd.ws, settings: settingsOf(p.name)! });
          return true;
        }
        case 'plugin.configure': {
          const p = DEMO_PLUGINS.find((x) => x.name === cmd.plugin);
          if (!p) return refused(`plugin.configure: no plugin "${cmd.plugin}"`);
          const known = new Set((p.credentials ?? []).map((c) => c.name));
          const unknown = [...Object.keys(cmd.secrets ?? {}), ...(cmd.forget ?? [])].find((n) => !known.has(n));
          if (unknown) return refused(`plugin.configure: ${cmd.plugin} declares no credential "${unknown}"`);
          const s = (stored[p.name] ??= { values: {}, held: new Set() });
          s.values = { ...(cmd.values ?? {}) };
          // The value is kept nowhere here: the demo only remembers that one was given.
          for (const name of Object.keys(cmd.secrets ?? {})) s.held.add(name);
          for (const name of cmd.forget ?? []) s.held.delete(name);
          ctx.soon({ type: 'plugin.settings', ws: cmd.ws, settings: settingsOf(p.name)! });
          return true;
        }
        case 'profile.get':
          ctx.soon(profileEvent());
          return true;
        case 'profile.set':
          profile = { ...cmd.profile, access: profile.access };
          ctx.soon(profileEvent());
          // The places a picker offers changed: the widgets' options follow, as the daemon's do.
          for (const w of widgets) update(w);
          return true;
        case 'profile.grant':
          profile = {
            ...profile,
            access: profile.access.map((a) =>
              a.extension !== cmd.extension
                ? a
                : { ...a, fields: a.fields.map((f) => (f.field === cmd.field ? { ...f, granted: cmd.allow } : f)) },
            ),
          };
          ctx.soon(profileEvent());
          ctx.soon({ type: 'permission.changed', ws: cmd.ws });
          return true;
      }
      return false;
    },
  };
}
