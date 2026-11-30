/**
 * What a workspace is extended with: its skills (and their bodies), its MCP servers, its plugins and
 * the catalog they are installed from — and the commands that list, read, switch, add, remove,
 * install and reload them.
 *
 * The sets are real: every mutation changes this domain's own copy and the lists are answered from
 * it, so the pages behave under review instead of looking broken. They are bound to the demo's one
 * workspace, as every list of the demo is.
 */

import type {
  Block,
  CountdownModel,
  LibraryCategory,
  LibraryEntry,
  LibraryTool,
  ListModel,
  MCPServer,
  Payload,
  Plugin,
  Skill,
  StatModel,
  StatusModel,
  TemplateRequest,
} from '../../protocol/nocturn-protocol';
import type { DemoContext, DemoDomain } from '../demo-domain';
import { catalogTemplates, DEMO_PLUGINS } from './widgets';

/** One skill on and one off, because "off is not gone" is the thing the page has to teach and an
    all-enabled list could not show it. `release-notes` also demonstrates the folder/name split. */
export function demoSkills(): Skill[] {
  return [
    {
      name: 'release-notes',
      folder: 'notes',
      description: 'Turns a diff into notes a human would read.',
      enabled: true,
      bytes: 1_840,
    },
    {
      name: 'standup',
      folder: 'standup',
      description: 'Writes the daily standup from yesterday’s chats.',
      enabled: false,
      bytes: 620,
    },
  ];
}

export function demoSkillBody(name: string): string {
  if (name === 'standup') {
    return [
      '---',
      'name: standup',
      'description: Writes the daily standup from yesterday’s chats.',
      '---',
      '',
      '# Standup',
      '',
      'Read yesterday’s conversations, then answer three things: what moved, what is next,',
      'and what is blocked. One line each. Say "nothing blocked" rather than omitting the line.',
    ].join('\n');
  }
  return [
    '---',
    'name: release-notes',
    'description: Turns a diff into notes a human would read.',
    '---',
    '',
    '# Release notes',
    '',
    'Group the changes by what a user would notice, not by which file moved. Lead each entry',
    'with the effect, then the reason. Drop refactors nobody can see from the outside.',
    '',
    '## Tone',
    '',
    'Past tense, no adjectives, no "we are excited to". A fix says what was broken.',
  ].join('\n');
}

/** One connected server, one waiting on a sign-in — `needs auth` is a state the page renders
    differently from a failure, so the demo has to contain one — and one whose token is missing, which
    its credential sheet gives it. */
export function demoServers(): MCPServer[] {
  return [
    { name: 'github', url: 'https://api.githubcopilot.com/mcp/', state: 'connected', tools: 7, auth: 'oauth' },
    {
      name: 'linear',
      url: 'https://mcp.linear.app/sse',
      state: 'needs auth',
      tools: 0,
      auth: 'oauth',
      note: 'run: nocturn auth linear',
    },
    {
      name: 'portainer',
      url: 'https://portainer.home.example/mcp',
      state: 'failed',
      tools: 0,
      auth: 'token',
      needsCredential: true,
      note: 'credential "ext:portainer@portainer.home.example/oauth" for portainer.home.example: not found',
    },
  ];
}

/** The Library's shelves, as the daemon sends them (`library.Categories`). */
export const DEMO_CATEGORIES: LibraryCategory[] = [
  { id: 'everyday', label: 'Everyday' },
  { id: 'on-the-go', label: 'On the go' },
  { id: 'home', label: 'Home' },
  { id: 'mail-calendar', label: 'Mail & calendar' },
  { id: 'money', label: 'Money' },
  { id: 'work', label: 'Work' },
  { id: 'reading', label: 'Reading & research' },
  { id: 'developer', label: 'Developer' },
];

/** A skill's whole SKILL.md: its preamble and its instructions. */
function skillMd(name: string, description: string, ...body: string[]): string {
  return ['---', `name: ${name}`, `description: ${description}`, '---', '', ...body].join('\n');
}

/** A Vega-Lite chart as a chart view's model carries it: a block with its records inline. */
function chartModel(title: string, spec: Record<string, unknown>, values: unknown[]): { block: Block } {
  return { block: { kind: 'chart', title, body: JSON.stringify({ ...spec, data: { values } }) } };
}

/** A template of a demo-only plugin as the catalog lists it: its request and its preview. */
function template(
  plugin: string,
  id: string,
  title: string,
  description: string,
  hosts: string[],
  preview: { view: string; model: unknown },
  tool: string,
  args: Record<string, string> = {},
): TemplateRequest {
  return {
    plugin,
    id,
    title,
    description,
    holder: `widget:${plugin}/${id}`,
    hash: `${plugin}-${id}-demo`,
    calls: [{ tool: `${plugin}_${tool}`, args: JSON.stringify(args), attended: false }],
    params: Object.fromEntries(
      Object.keys(args).map((k) => [k, args[k] === '{{places}}' ? "the household's places" : 'any']),
    ),
    everySeconds: 3600,
    runs: 'background',
    places: ['chat', 'pinned'],
    hosts,
    uses: ['http_read'],
    accepted: false,
    preview,
  };
}

/** Today's electricity price by the hour, in cents: cheap at night and at noon, dear at six. */
function powerPrices(now: number): { time: string; price: number }[] {
  const start = new Date(now);
  start.setHours(0, 0, 0, 0);
  return Array.from({ length: 24 }, (_, h) => ({
    time: new Date(start.getTime() + h * 3_600_000).toISOString(),
    price: Math.round((24 + 9 * Math.sin(((h - 13) / 24) * 2 * Math.PI) - (h >= 11 && h <= 14 ? 6 : 0)) * 10) / 10,
  }));
}

/** The shelf of each of the three widget plugins, as their entry.json says. */
const PLUGIN_SHELF: Record<string, Partial<LibraryEntry>> = {
  'fuel-prices': {
    category: 'on-the-go',
    featured: true,
    pitch: 'The cheapest fuel near home, always on your Home page.',
    example: 'Where is diesel cheapest near home right now?',
  },
  'db-departures': {
    category: 'on-the-go',
    pitch: 'The next trains from the stop nearest home, on your Home page.',
    example: 'When does the next train leave from home?',
  },
  'open-meteo': {
    category: 'everyday',
    pitch: "The sky at home now on your Home page, and the day's temperature as a curve.",
    example: 'How warm will it get at home today?',
  },
};

/** A demo catalog that looks like a shop: every shelf holds something, three entries are featured,
    the three widget plugins (installed) and four more (not) draw their widgets from demo data, skills
    and servers say what to ask them. github and linear are installed, linear waiting on a sign-in.
    The skill bodies are whole, as the real catalog serves them: the product page shows the entire
    body before installing, so a truncated one would misrepresent it. */
export function demoCatalog(now = Date.now()): {
  version: string;
  categories: LibraryCategory[];
  entries: LibraryEntry[];
} {
  const ours = { publisher: 'nocturn', signed: true, serial: 1 } as const;
  const entries: DemoEntry[] = [
    // The widget plugins (catalog/extensions/fuel-prices, db-departures, open-meteo), installed.
    ...DEMO_PLUGINS.map((p): DemoEntry => ({
      id: p.name,
      title: p.title,
      description: p.description,
      tags: ['everyday', 'widgets'],
      carries: ['plugin'],
      ...ours,
      version: '1',
      ...PLUGIN_SHELF[p.name],
      tools: p.tools,
      toolInfo: p.tools.map((t) => ({ name: t, description: TOOL_WORDS[t] })),
      uses: ['http_read'],
      reach: p.hosts,
      hosts: (p.credentials ?? []).map((c) => c.host),
      secrets: (p.credentials ?? []).map((c) => ({ name: c.name, label: c.label, host: c.host })),
      profile: p.profile,
      templates: catalogTemplates(p, now),
      script: '// the plugin source, shown whole in the real catalog',
    })),
    {
      id: 'power-price',
      title: 'Electricity price',
      description:
        'The hourly spot price of electricity in Germany from aWATTar, with the cheapest hours marked, for running the dishwasher and charging the car when power is cheap. No account, no key.',
      homepage: 'https://www.awattar.de/services/api',
      tags: ['money', 'energy'],
      carries: ['plugin'],
      category: 'money',
      featured: true,
      pitch: 'When power is cheapest today, so the dishwasher runs then.',
      example: 'When is electricity cheapest today?',
      ...ours,
      version: '2',
      tools: ['power-price_read'],
      toolInfo: [
        {
          name: 'power-price_read',
          description: "Today's and tomorrow's hourly electricity price in Germany, in cents per kWh, cheapest first.",
        },
      ],
      uses: ['http_read'],
      reach: ['api.awattar.de'],
      templates: [
        template(
          'power-price',
          'today',
          'Price today',
          "Today's price by the hour.",
          ['api.awattar.de'],
          {
            view: 'chart',
            model: chartModel(
              'Today',
              {
                mark: { type: 'bar' },
                encoding: {
                  x: { field: 'time', type: 'temporal', title: null, axis: { format: '%H', tickCount: 6 } },
                  y: { field: 'price', type: 'quantitative', title: 'ct/kWh' },
                },
                height: 120,
              },
              powerPrices(now),
            ),
          },
          'read',
        ),
        template(
          'power-price',
          'now',
          'Price now',
          'The price this hour.',
          ['api.awattar.de'],
          {
            view: 'stat',
            model: { value: 21.4, unit: 'ct/kWh', caption: 'Cheapest today 13:00 · 15.8 ct' } satisfies StatModel,
          },
          'read',
        ),
      ],
      script: '// the plugin source, shown whole in the real catalog',
    },
    {
      id: 'parcels',
      title: 'Parcel tracking',
      description:
        'Where your parcels are, from DHL, Hermes and DPD, with a widget per parcel until it arrives. Give it a tracking number in a chat; it needs no account.',
      tags: ['everyday', 'post'],
      carries: ['plugin', 'skill'],
      category: 'on-the-go',
      pitch: 'Where your parcels are, until they arrive.',
      example: 'Where is the parcel from the camera shop?',
      ...ours,
      version: '1',
      tools: ['parcels_status'],
      toolInfo: [
        {
          name: 'parcels_status',
          description: 'The status and history of one parcel by carrier and tracking number.',
        },
      ],
      uses: ['http_read'],
      reach: ['api-eu.dhl.com', 'api.hermesworld.com', 'tracking.dpd.de'],
      templates: [
        template(
          'parcels',
          'parcel',
          'Parcel',
          'One parcel until it arrives.',
          ['api-eu.dhl.com'],
          {
            view: 'status',
            model: {
              level: 'info',
              state: 'Out for delivery',
              label: 'DHL · camera shop',
              detail: 'Arrives today between 14:00 and 16:00.',
            } satisfies StatusModel,
          },
          'status',
          { number: '{{param.number}}' },
        ),
      ],
      skill: skillMd(
        'parcels',
        'How to follow a parcel with parcels_status.',
        '# Parcels',
        '',
        'When the owner names a tracking number, ask which carrier if it is not plain from the number,',
        'then offer a widget for it on Home. Say when it is out for delivery; do not repeat every scan.',
      ),
      script: '// the plugin source, shown whole in the real catalog',
    },
    {
      id: 'waste-calendar',
      title: 'Waste collection',
      description:
        'The next collection days of your street from your council’s calendar (ICS), with a countdown to the next bin and a reminder the evening before.',
      tags: ['home'],
      carries: ['plugin'],
      category: 'home',
      pitch: 'Which bin goes out next, and when.',
      example: 'Which bin goes out this week?',
      ...ours,
      version: '1',
      tools: ['waste-calendar_next'],
      toolInfo: [{ name: 'waste-calendar_next', description: 'The next collection days at a place, by kind of bin.' }],
      uses: ['http_read'],
      reach: ['abfall.example-council.de'],
      settings: [
        { name: 'ics_url', type: 'url', label: 'Your street’s calendar (ICS)', example: 'https://…/abfuhr.ics' },
      ],
      templates: [
        template(
          'waste-calendar',
          'next',
          'Next collection',
          'A countdown to the next bin.',
          ['abfall.example-council.de'],
          {
            view: 'countdown',
            model: {
              at: new Date(now + 38 * 3_600_000).toISOString(),
              seconds: 38 * 3600,
              label: 'Paper',
              caption: 'Out by 6:00',
            } satisfies CountdownModel,
          },
          'next',
          { place: '{{places}}' },
        ),
      ],
      script: '// the plugin source, shown whole in the real catalog',
    },
    {
      id: 'caldav',
      title: 'Calendar (CalDAV)',
      description:
        'Your calendars over CalDAV (iCloud with an app password, Nextcloud, Fastmail): what is on today, free times, new events. Each calendar is a target in the permission tree.',
      tags: ['calendar'],
      carries: ['plugin'],
      category: 'mail-calendar',
      pitch: "Today's events on Home, and the assistant knows when you are free.",
      example: 'Am I free on Thursday afternoon?',
      ...ours,
      version: '1',
      tools: ['caldav_events', 'caldav_free', 'caldav_add'],
      toolInfo: [
        { name: 'caldav_events', description: 'The events of a calendar between two dates.' },
        { name: 'caldav_free', description: 'The free times of every calendar between two dates.' },
        { name: 'caldav_add', description: 'Adds an event to a calendar; asks first.' },
      ],
      uses: ['http_read', 'http_write'],
      reach: ['caldav.icloud.com'],
      hosts: ['caldav.icloud.com'],
      secrets: [{ name: 'password', label: 'App password for your calendar', host: 'caldav.icloud.com' }],
      settings: [{ name: 'user', type: 'string', label: 'Your calendar account', example: 'anna@example.org' }],
      templates: [
        template(
          'caldav',
          'today',
          'Today',
          'What is on today.',
          ['caldav.icloud.com'],
          {
            view: 'list',
            model: {
              items: [
                { title: 'Dentist', subtitle: 'Dr. Weber, Kantstraße', trailing: '09:30' },
                { title: 'Lunch with Jonas', subtitle: 'Café Einstein', trailing: '12:30' },
                { title: 'Parents’ evening', subtitle: 'School, room 104', trailing: '18:00' },
              ],
            } satisfies ListModel,
          },
          'events',
          { calendar: 'home' },
        ),
      ],
      script: '// the plugin source, shown whole in the real catalog',
    },
    {
      id: 'budget',
      title: 'Monthly budget',
      description: 'Totals a month of bank exports (CSV) by category and holds them against the budget you set.',
      tags: ['money'],
      carries: ['skill'],
      category: 'money',
      pitch: 'Where the money went this month, by category.',
      example: 'How much did we spend on groceries in November?',
      ...ours,
      skill: skillMd(
        'budget',
        'Totals a month of bank exports by category against a budget.',
        '# Budget',
        '',
        'Read the CSV with the data tools, never by eye. Group by the category column, or by payee',
        'when there is none, and say which rows you could not place. Compare with budget.md if it exists.',
      ),
    },
    {
      id: 'travel',
      title: 'Travel planning',
      description: 'Plans a trip and keeps the constraints straight.',
      tags: ['life'],
      carries: ['skill'],
      category: 'everyday',
      pitch: 'Plans a trip around the dates that cannot move.',
      example: 'Plan a weekend in Lisbon in March.',
      ...ours,
      skill: skillMd(
        'travel',
        'Plans a trip and keeps the constraints straight.',
        '# Travel',
        '',
        'Ask for the fixed points first — dates that cannot move, people who must be there.',
        'Everything else is negotiable and should be offered as options, with the cost of each.',
      ),
    },
    {
      id: 'proofread',
      title: 'Proofread',
      description: "Corrects and tightens text while keeping the writer's voice. Uses no tools at all.",
      tags: ['writing'],
      carries: ['skill'],
      category: 'everyday',
      pitch: 'Tighter text in your own voice.',
      example: 'Proofread this email before I send it.',
      ...ours,
      skill: skillMd(
        'proofread',
        "Corrects and tightens text while keeping the writer's voice.",
        '# Proofread',
        '',
        'Fix what is wrong, cut what is slack, keep the voice. Show the text, then list the changes',
        'that were more than a comma, one line each.',
      ),
    },
    {
      id: 'daily-brief',
      title: 'Daily brief',
      description: 'The morning round-up: date, what is due, what matters today. Built to be run by a scheduled agent.',
      tags: ['routine'],
      carries: ['skill'],
      category: 'everyday',
      pitch: 'A morning round-up of what is due and what matters today.',
      example: 'Give me my brief for today.',
      ...ours,
      skill: skillMd(
        'daily-brief',
        'The morning round-up.',
        '# Daily brief',
        '',
        'The date, what is due today from the work items, the weather if a widget has it, and the one',
        'thing that matters most. Five lines at most.',
      ),
    },
    {
      id: 'summarize-url',
      title: 'Summarize a URL',
      description: 'Fetch a web page and summarize it faithfully.',
      tags: ['web', 'reading'],
      carries: ['skill'],
      category: 'reading',
      pitch: 'Any web page, summarized faithfully.',
      example: 'Summarize this page for me.',
      ...ours,
      skill: skillMd(
        'summarize-url',
        'Fetch a web page and summarize it faithfully.',
        '# Summarize a URL',
        '',
        'Read the page with http_read. Say what it claims, not what you think of it, and name what it',
        'leaves out when that matters.',
      ),
    },
    {
      id: 'commit-messages',
      title: 'Commit messages',
      description: 'Writes commit messages that say why, not what.',
      tags: ['git', 'writing'],
      carries: ['skill'],
      category: 'developer',
      pitch: 'Commit messages that say why, not what.',
      example: 'Write the commit message for these changes.',
      ...ours,
      skill: skillMd(
        'commit-messages',
        'Writes commit messages that say why, not what.',
        '# Commit messages',
        '',
        'The subject line says what changed for someone reading `git log`, in the imperative.',
        'The body says why it was worth changing. The diff already says what moved.',
      ),
    },
    {
      id: 'gmail',
      title: 'Gmail (read-only)',
      description: 'Search and read your mail. Needs your own Google OAuth client, connected once on the host.',
      homepage: 'https://developers.google.com/gmail/api/guides',
      tags: ['mail', 'work'],
      carries: ['plugin', 'skill'],
      category: 'mail-calendar',
      pitch: 'Search and read your Gmail; it never sends or deletes.',
      example: 'Did Anna write about the invoice this week?',
      ...ours,
      version: '1',
      tools: ['gmail_search', 'gmail_read', 'gmail_labels'],
      toolInfo: [
        {
          name: 'gmail_search',
          description: "Searches the mailbox with Gmail's own query syntax; returns ids, senders and subjects.",
        },
        { name: 'gmail_read', description: 'Reads one message by id: its headers and its text.' },
        { name: 'gmail_labels', description: "Lists the mailbox's labels." },
      ],
      uses: ['http_read'],
      hosts: ['gmail.googleapis.com'],
      reach: ['gmail.googleapis.com'],
      secrets: [{ name: 'oauth', label: 'Google account', host: 'gmail.googleapis.com' }],
      scopes: ['https://www.googleapis.com/auth/gmail.readonly'],
      script: '// the plugin source, shown whole in the real catalog',
      skill: skillMd(
        'gmail',
        "How to search and read the user's mail with the gmail_* tools.",
        '# Gmail',
        '',
        "`gmail_search` takes Gmail's own query syntax: `is:unread`, `from:anna newer_than:7d`.",
      ),
    },
    {
      id: 'github',
      title: 'GitHub',
      description: 'Repositories, issues and pull requests, through GitHub’s own MCP server.',
      homepage: 'https://github.com/github/github-mcp-server',
      tags: ['work', 'git'],
      carries: ['mcp'],
      category: 'developer',
      publisher: 'GitHub',
      pitch: 'Issues, pull requests and code search in your GitHub.',
      example: 'Which pull requests wait for my review?',
      signed: true,
      serial: 1,
      url: 'https://api.githubcopilot.com/mcp/',
      scopes: ['repo', 'read:org'],
      tools: [
        'github_add_issue_comment',
        'github_create_issue',
        'github_create_pull_request',
        'github_get_file_contents',
        'github_list_issues',
        'github_merge_pull_request',
        'github_search_repositories',
      ],
    },
    {
      id: 'sentry',
      title: 'Sentry',
      description:
        "Errors, issues and releases from Sentry, including Seer's root-cause analysis. Signs in with OAuth.",
      homepage: 'https://docs.sentry.io/product/sentry-mcp/',
      tags: ['dev'],
      carries: ['mcp'],
      category: 'developer',
      publisher: 'Sentry',
      pitch: 'Errors and releases from Sentry, with their root causes.',
      example: "What broke in yesterday's release?",
      signed: true,
      serial: 1,
      url: 'https://mcp.sentry.dev/mcp',
      scopes: ['org:read', 'project:read', 'event:read'],
    },
    {
      id: 'linear',
      title: 'Linear',
      description: 'Issues, projects and cycles.',
      homepage: 'https://linear.app',
      tags: ['work'],
      carries: ['mcp'],
      category: 'work',
      publisher: 'Linear',
      pitch: 'Your issues, projects and cycles in Linear.',
      example: 'What is left in this cycle?',
      signed: true,
      serial: 1,
      url: 'https://mcp.linear.app/sse',
      scopes: ['read', 'write:issue'],
    },
    {
      id: 'notion',
      title: 'Notion',
      description: 'Search and edit Notion pages and databases. Signs in with OAuth.',
      homepage: 'https://developers.notion.com/docs/mcp',
      tags: ['work', 'writing'],
      carries: ['mcp'],
      category: 'work',
      publisher: 'Notion',
      pitch: 'Search and edit your Notion pages and databases.',
      example: "Add today's decisions to the project page.",
      signed: true,
      serial: 1,
      url: 'https://mcp.notion.com/mcp',
      scopes: ['read', 'write'],
    },
    {
      id: 'meeting-notes',
      title: 'Meeting notes',
      description: 'Raw notes in, decisions and owned action items out — with reminders offered, never assumed.',
      tags: ['work', 'writing'],
      carries: ['skill'],
      category: 'work',
      pitch: 'Raw notes in, decisions and owned action items out.',
      example: 'Here are my notes from the planning call.',
      ...ours,
      skill: skillMd(
        'meeting-notes',
        'Raw notes in, decisions and owned action items out.',
        '# Meeting notes',
        '',
        'Decisions first, then action items each with one owner and a date. Offer reminders; never set one',
        'without a yes.',
      ),
    },
    {
      id: 'stripe',
      title: 'Stripe',
      description: "Stripe's own MCP server: customers, payments, invoices and the docs. Signs in with OAuth.",
      homepage: 'https://docs.stripe.com/mcp',
      tags: ['work'],
      carries: ['mcp'],
      category: 'money',
      publisher: 'Stripe',
      pitch: 'Customers, payments and invoices in your Stripe account.',
      example: 'Which invoices are overdue?',
      signed: true,
      serial: 1,
      url: 'https://mcp.stripe.com',
      scopes: ['read_only'],
    },
    {
      id: 'weather',
      title: 'Weather',
      description: 'Forecasts, no account needed.',
      tags: ['life'],
      carries: ['mcp'],
      category: 'everyday',
      publisher: 'Open-Meteo',
      pitch: 'Current weather and a short forecast, no account needed.',
      example: 'Do I need an umbrella tomorrow?',
      signed: true,
      serial: 1,
      url: 'https://weather.example/mcp',
      tools: ['weather_forecast', 'weather_current', 'weather_alerts'],
    },
    {
      id: 'home-assistant',
      title: 'Home Assistant',
      description: 'Read and control the house — lights, heating, sensors — through your own server.',
      homepage: 'https://developers.home-assistant.io/docs/api/rest/',
      tags: ['home'],
      carries: ['skill'],
      category: 'home',
      featured: true,
      pitch: 'Lights, heating and sensors, through your own Home Assistant.',
      example: 'Is any window open downstairs?',
      ...ours,
      settings: [
        {
          name: 'base_url',
          type: 'url',
          label: 'Address of your Home Assistant',
          example: 'https://hass.example.com',
        },
      ],
      hosts: ['{{config.base_url}}'],
      secrets: [
        {
          name: 'token',
          label: 'Long-lived access token (profile → Long-lived access tokens)',
          host: '{{config.base_url}}',
        },
      ],
      skill: skillMd(
        'home-assistant',
        'Read and control the house through Home Assistant.',
        '# Home Assistant',
        '',
        'Find the entity before touching it, and never write state directly — call a service.',
      ),
    },
  ];
  return { version: 'demo', categories: DEMO_CATEGORIES, entries: entries.map(withChatDefaults) };
}

/** A catalog entry as written here: its tools without the cell a chat will hold at them. */
type DemoEntry = Omit<LibraryEntry, 'toolInfo'> & { toolInfo?: Omit<LibraryTool, 'chat'>[] };

/** An entry as the daemon lists it (view.Entry): each listed tool with the cell a chat will hold at it
    and a server with the cell at the tools it lists once connected, from the workspace's default
    layer (workspace.ChatDefault): a plugin's tools are allowed, a server's ask. */
function withChatDefaults({ toolInfo, ...e }: DemoEntry): LibraryEntry {
  return {
    ...e,
    ...(toolInfo ? { toolInfo: toolInfo.map((t) => ({ ...t, chat: 'allow' as const })) } : {}),
    ...(e.carries.includes('mcp') ? { serverChat: 'ask' as const } : {}),
  };
}

/** What each widget plugin's tool does, as its plugin.json says. */
const TOOL_WORDS: Record<string, string> = {
  'fuel-prices_stations':
    'Fuel prices at the stations near one of the household’s places (Tankerkönig, Germany), cheapest first, at most 10.',
  'db-departures_departures':
    'The next departures (90 minutes, at most 12) from a station, or from the stop nearest one of the household’s places.',
  'open-meteo_forecast':
    'The temperature now and its forecast at one of the household’s places: hourly for 24 hours, or daily highs and lows for 7 days.',
};

export function extensionsDomain(ctx: DemoContext): DemoDomain {
  const WS = ctx.ws;
  let skills = demoSkills();
  let servers = demoServers();
  const catalog = demoCatalog();
  /** The installed plugins, as plugin.list reports them. */
  let plugins: Plugin[] = DEMO_PLUGINS.map((p) => ({ name: p.name, tools: p.tools.length }));

  // ── skills ─────────────────────────────────────────────────────────────────

  function sendSkills(): void {
    ctx.soon({ type: 'skill.list', ws: WS, items: skills.map((s) => ({ ...s })) });
  }

  function enableSkill(name: string, on: boolean): void {
    skills = skills.map((s) => (s.name === name ? { ...s, enabled: on } : s));
    sendSkills();
  }

  function removeSkill(name: string): void {
    skills = skills.filter((s) => s.name !== name);
    sendSkills();
  }

  // ── servers ────────────────────────────────────────────────────────────────

  /**
   * Answer an MCP mutation the way the daemon does: the set as it stands, carrying `connecting` for
   * anything just declared, and the outcome a beat later. The delay is the whole reason this state
   * exists on the wire, so a demo that collapsed it would show a screen the real app never has.
   */
  function sendServers(pending: MCPServer[] = []): void {
    const items = [...servers, ...pending].map((s) => ({ ...s }));
    ctx.soon({ type: 'mcp.list', ws: WS, items });
  }

  function settle(server: MCPServer): void {
    ctx.schedule(1_200, () => {
      servers = [...servers, server];
      ctx.emit({ type: 'mcp.list', ws: WS, items: servers.map((s) => ({ ...s })) });
    });
  }

  function addServer(name: string, url: string, auth?: string, secret?: string): void {
    if (servers.some((s) => s.name === name)) {
      ctx.soon({ type: 'error', text: `mcp server "${name}" already exists` });
      return;
    }
    const how = secret
      ? { auth: 'secret' as const, secret }
      : { auth: auth === 'oauth' ? ('oauth' as const) : ('none' as const) };
    sendServers([{ name, url, state: 'connecting', tools: 0, ...how }]);
    // What a real handshake would find: an OAuth server nobody has signed into needs auth, and one
    // without auth, or with its secret, comes up with tools.
    settle(
      auth === 'oauth'
        ? { name, url, state: 'needs auth', tools: 0, note: `run: nocturn auth ${name}`, ...how }
        : { name, url, state: 'connected', tools: 3, ...how },
    );
  }

  /** A server given one of the owner's secrets connects with it, as a reload after the bind finds. */
  function bindServer(name: string, alias: string): boolean {
    const s = servers.find((x) => x.name === name);
    if (!s) return false;
    ctx.soon({ type: 'secret.bound', ws: WS, consumer: name, alias });
    servers = servers.map((x) =>
      x.name === name ? { name: x.name, url: x.url, state: 'connected', tools: 4, auth: 'secret', secret: alias } : x,
    );
    ctx.schedule(600, () => ctx.emit({ type: 'mcp.list', ws: WS, items: servers.map((x) => ({ ...x })) }));
    return true;
  }

  function removeServer(name: string): void {
    servers = servers.filter((s) => s.name !== name);
    skills = skills.filter((s) => s.partOf !== name);
    sendSkills();
    sendServers();
  }

  /** Re-read the workspace: both lists follow, because discovery decides both. */
  function reload(): void {
    sendSkills();
    sendServers();
    ctx.schedule(1_200, () => {
      ctx.emit({ type: 'mcp.list', ws: WS, items: servers.map((s) => ({ ...s })) });
    });
  }

  // ── plugins and the catalog ────────────────────────────────────────────────

  function sendPlugins(): void {
    ctx.soon({ type: 'plugin.list', ws: WS, items: plugins.map((p) => ({ ...p })) });
  }

  /** Delete a plugin and broadcast the set that is left, as the daemon does for every device. */
  function removePlugin(name: string): void {
    plugins = plugins.filter((p) => p.name !== name);
    // One folder: the skill that came with the plugin goes with it, as it does on the daemon.
    skills = skills.filter((s) => s.partOf !== name);
    sendSkills();
    sendPlugins();
  }

  /**
   * Install a catalog entry. One folder, whatever it carries — so an entry that brings a server AND
   * the instructions for it lands as one thing, and each list it belongs to is refreshed. A
   * duplicate is refused in words, as the daemon does: a silent no-op reads as a broken button.
   */
  function install(id: string): void {
    const item = catalog.entries.find((e) => e.id === id);
    if (!item) {
      ctx.soon({ type: 'error', text: `no catalog entry ${id}` });
      return;
    }
    const carries = (p: Payload) => item.carries.includes(p);

    if (carries('plugin')) {
      if (plugins.some((p) => p.name === item.id)) {
        ctx.soon({ type: 'error', text: `${item.id} is already installed` });
        return;
      }
      plugins = [...plugins, { name: item.id, tools: item.tools?.length ?? 0 }];
      sendPlugins();
    }
    if (carries('skill')) {
      if (skills.some((s) => s.name === item.id)) {
        ctx.soon({ type: 'error', text: `skill "${item.id}" is already installed` });
        return;
      }
      skills = [
        ...skills,
        {
          name: item.id,
          folder: item.id,
          description: item.description,
          enabled: true,
          bytes: (item.skill ?? '').length,
          // A skill in the folder of code or a server belongs to it: no switch, no delete of its own.
          ...(carries('plugin') || carries('mcp') ? { partOf: item.id } : {}),
        },
      ];
      sendSkills();
    }
    if (carries('mcp')) {
      // Scopes on the listing are what a sign-in would ask for, so their presence IS the sign that
      // this server wants one — the entry carries no separate auth field to read.
      addServer(item.id, item.url ?? '', (item.scopes ?? []).length ? 'oauth' : undefined);
    }
  }

  return {
    handle(cmd) {
      switch (cmd.cmd) {
        case 'skill.list':
          sendSkills();
          return true;
        case 'skill.read':
          ctx.soon({
            type: 'skill.body',
            ws: WS,
            name: cmd.name,
            body: catalog.entries.find((e) => e.id === cmd.name)?.skill ?? demoSkillBody(cmd.name),
          });
          return true;
        case 'skill.enable':
          enableSkill(cmd.name, cmd.on);
          return true;
        case 'skill.remove':
          removeSkill(cmd.name);
          return true;
        case 'plugin.list':
          sendPlugins();
          return true;
        case 'plugin.remove':
          removePlugin(cmd.name);
          return true;
        case 'mcp.list':
          sendServers();
          return true;
        case 'mcp.add':
          addServer(cmd.name, cmd.url, cmd.auth, cmd.secret);
          return true;
        case 'secret.bind':
          return bindServer(cmd.consumer, cmd.alias);
        case 'mcp.remove':
          removeServer(cmd.name);
          return true;
        case 'workspace.reload':
          reload();
          return true;
        case 'library.list':
        case 'library.refresh':
          ctx.soon({ type: 'library.catalog', ...catalog });
          return true;
        case 'library.install':
          install(cmd.id);
          return true;
      }
      return false;
    },
  };
}
