/**
 * Work items in the demo (ADR-32): the morning's drafts an agent parked for review, a question, a
 * reminder that came due and one still to come, and the collections — recipes as cards and the
 * shopping list their ingredients go to. The demo answers `work.*` as the daemon does: a sent-back
 * draft is answered by the agent with a new, shorter one that replaces it; an item's mini-chat is
 * answered in a conversation the item keeps; a recipe's ticked ingredients go on the shopping list.
 *
 * It also is a source of the inbox (`ctx.inbox`), as the daemon's is a box of registered sources:
 * what waits on the owner, and what came due.
 */

import type {
  CallFile,
  ClientCommand,
  InboxEntry,
  ServerEvent,
  WorkAttach,
  WorkCollection,
  WorkFileRef,
  WorkItem,
  WorkType,
} from '../../protocol/nocturn-protocol';
import type { DemoChat, DemoContext, DemoDomain, Step } from '../demo-domain';
import { demoFile, demoKeep } from './chat-media';
import { changedFields, content, DemoRevisions } from './work-revisions';

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;
const iso = (t: number): string => new Date(t).toISOString();

/** The ids the demo's items have, for the other domains and the tests. */
export const DEMO_WORK = {
  draftAlice: 'w-draft-alice',
  draftBob: 'w-draft-bob',
  question: 'w-question',
  dentist: 'w-dentist',
  parcel: 'w-parcel',
  shakshuka: 'w-shakshuka',
  risotto: 'w-risotto',
  pancakes: 'w-pancakes',
  oats: 'w-oats',
  recipes: 'c-recipes',
  shopping: 'c-shopping',
  run: 'm0a1b2c3d4e5',
} as const;

/** The mail tool's input schema, as the daemon renders it (agentkit.Schema.Render). */
const MAIL_SCHEMA = {
  type: 'object',
  properties: {
    body: {
      type: 'string',
      format: 'markdown',
      description:
        'Message text in Markdown: **bold**, *italics*, lists (- or 1.), [links](https://…) and > quotes. ' +
        'A line break stays a line break. No HTML: it is sent as the text it is.',
    },
    subject: { type: 'string', description: 'Subject line' },
    to: {
      type: 'array',
      description: 'Recipient addresses',
      items: { type: 'string', description: 'A recipient address', format: 'email' },
    },
    attachments: {
      type: 'array',
      description: 'Files to attach, at most 10 and 10 MiB together',
      items: {
        type: 'object',
        format: 'attachment',
        properties: {
          path: { type: 'string', description: 'A workspace-relative path, e.g. knowledge/invoice.pdf' },
          ref: { type: 'string', description: 'The ref of a picture this conversation carries, instead of a path' },
          name: { type: 'string', description: "The file name it is sent under (default: the path's own name)" },
        },
      },
    },
  },
  required: ['to', 'subject', 'body'],
};

// ── the workspace's files, as a mail's attachments find them ─────────────────

/** A PDF of about the size a scanned page has: a header and padding, which is all the demo shows. */
function pdf(title: string, bytes: number): Blob {
  const head = `%PDF-1.4\n% ${title}\n`;
  return new Blob([head, ' '.repeat(Math.max(0, bytes - head.length))], { type: 'application/pdf' });
}

/** What the demo's workspace (the daemon's mnt/) holds that a draft names by path. */
const MOUNT: Record<string, () => Blob> = {
  'knowledge/recipes/lemon-tart.pdf': () => pdf('Lemon tart', 48_213),
};

/** The picture of the tart the owner sent into the morning's conversation, kept by its ref. */
const TART_REF = 'demo-tart';

/** What the demo says of a draft's files, as the daemon's work.files does: the name each goes out
    under, its type, its size, a picture to show it by, or why it cannot go. */
export function describeDemoFiles(files: readonly WorkFileRef[]): CallFile[] {
  let left = 10 * 1024 * 1024;
  return files.map((f, i): CallFile => {
    const name = f.name || f.path?.split('/').pop() || 'attachment';
    const blob = f.path ? (MOUNT[f.path]?.() ?? null) : f.ref ? demoFile(f.ref) : null;
    if (!blob) return { name, size: 0, problem: 'not found' };
    // The demo's photos are drawn as SVG stand-ins; they are described as the JPEGs they stand for.
    const mime = blob.type === 'image/svg+xml' ? 'image/jpeg' : blob.type || 'application/octet-stream';
    if (i >= 10) return { name, mime, size: blob.size, problem: 'a message carries at most 10 files' };
    if (blob.size > left) return { name, mime, size: blob.size, problem: 'more than the 10 MiB a message carries' };
    left -= blob.size;
    return { name, mime, size: blob.size, ...(mime.startsWith('image/') && f.ref ? { preview: f.ref } : {}) };
  });
}

/** The built-in types, as `work.list` carries them (internal/work, Builtins). */
export const DEMO_TYPES: WorkType[] = [
  {
    name: 'note',
    label: 'Note',
    short: 'note',
    layout: [{ block: 'images' }, { block: 'markdown' }, { block: 'place' }, { block: 'attachments' }],
  },
  {
    name: 'task',
    label: 'Task',
    short: 'task',
    workflow: true,
    layout: [{ block: 'markdown' }, { block: 'place' }, { block: 'images' }, { block: 'attachments' }],
  },
  {
    name: 'question',
    label: 'Question',
    short: 'ask',
    workflow: true,
    waits: true,
    layout: [{ block: 'markdown' }, { block: 'images' }, { block: 'attachments' }],
  },
  {
    name: 'draft',
    label: 'Draft',
    short: 'draft',
    workflow: true,
    parked: true,
    layout: [{ block: 'call' }, { block: 'markdown' }, { block: 'attachments' }],
  },
  {
    name: 'recipe',
    label: 'Recipe',
    short: 'dish',
    card: true,
    schema: {
      type: 'object',
      properties: {
        description: { type: 'string' },
        yield: { type: 'string' },
        totalTime: { type: 'string' },
        ingredients: {
          type: 'array',
          items: {
            type: 'object',
            properties: { text: { type: 'string' }, done: { type: 'boolean' } },
            required: ['text'],
          },
        },
        steps: { type: 'array', items: { type: 'string' } },
        url: { type: 'string' },
      },
      required: ['ingredients', 'steps'],
    },
    layout: [
      { block: 'images' },
      {
        block: 'facts',
        facts: [
          { label: 'Time', path: '/totalTime' },
          { label: 'Yield', path: '/yield' },
        ],
      },
      { block: 'markdown', path: '/description' },
      {
        block: 'checklist',
        path: '/ingredients',
        label: 'Ingredients',
        actions: [{ action: 'addTo', collection: 'Shopping list', label: 'Add ticked to shopping list' }],
      },
      { block: 'steps', path: '/steps', label: 'Steps' },
      { block: 'links', path: '/url', label: 'Source' },
      { block: 'markdown', label: 'Notes' },
      { block: 'attachments' },
    ],
  },
];

// ── pictures ─────────────────────────────────────────────────────────────────

/** A flat picture of a dish: a pan seen from above in the dish's colours, as an SVG. */
function dish(base: string, accents: string[], pan = '#2b2a28'): Blob {
  const dots = accents
    .map((c, i) => {
      const a = (i / accents.length) * Math.PI * 2;
      const x = 200 + Math.cos(a) * 70;
      const y = 150 + Math.sin(a) * 52;
      return `<ellipse cx="${x.toFixed(0)}" cy="${y.toFixed(0)}" rx="26" ry="20" fill="${c}"/>`;
    })
    .join('');
  return new Blob(
    [
      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 300"><rect width="400" height="300" fill="#d9d4c7"/>` +
        `<rect x="0" y="230" width="400" height="70" fill="#c9c2b2"/><ellipse cx="200" cy="150" rx="150" ry="112" fill="${pan}"/>` +
        `<ellipse cx="200" cy="150" rx="128" ry="94" fill="${base}"/>${dots}<rect x="335" y="140" width="65" height="18" fill="${pan}"/></svg>`,
    ],
    { type: 'image/svg+xml' },
  );
}

/** A referral letter, photographed. */
function letter(): Blob {
  const lines = Array.from(
    { length: 9 },
    (_, i) => `<rect x="70" y="${110 + i * 18}" width="${180 + ((i * 37) % 80)}" height="6" fill="#9a968c"/>`,
  ).join('');
  return new Blob(
    [
      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 300"><rect width="400" height="300" fill="#5b5a55"/>` +
        `<rect x="50" y="30" width="300" height="260" fill="#f4f1ea" transform="rotate(-2 200 160)"/>` +
        `<rect x="70" y="55" width="120" height="10" fill="#3b3a36"/><rect x="70" y="75" width="80" height="6" fill="#9a968c"/>${lines}</svg>`,
    ],
    { type: 'image/svg+xml' },
  );
}

const PICTURES: Record<string, () => Blob> = {
  'demo-shakshuka': () => dish('#b8452f', ['#f2d9a0', '#f2d9a0', '#f2d9a0', '#4d7a3a', '#f2d9a0']),
  'demo-risotto': () => dish('#e8dcb4', ['#f0e27a', '#a7b56a', '#f0e27a', '#ffffff']),
  'demo-pancakes': () => dish('#c98d44', ['#7a2f3b', '#3d4a8c', '#7a2f3b'], '#8a8478'),
  'demo-letter': letter,
  // As heavy as the phone's photo it stands for, so its row reads as one.
  [TART_REF]: () =>
    new Blob(
      [dish('#d9b45a', ['#f5e9a8', '#f5e9a8', '#fff6c8', '#f5e9a8'], '#b98d4a'), `<!--${' '.repeat(214_000)}-->`],
      {
        type: 'image/svg+xml',
      },
    ),
};

function keepPictures(): void {
  for (const [ref, make] of Object.entries(PICTURES)) if (!demoFile(ref)) demoKeep(ref, make(), 'image/svg+xml');
}

// ── the items ────────────────────────────────────────────────────────────────

const ALICE_BODY =
  'Hi Alice,\n\nthank you so much for the invitation. **Friday works for us** — we would love to come.\n\n' +
  'Shall we bring something? Whichever fits your menu:\n\n' +
  '- the *lemon tart* you liked last time\n- a bowl of berries with cream\n- a bottle of the Riesling from our trip\n\n' +
  'We could be there around seven, unless you would rather start earlier.\n\n' +
  'Looking forward to it,\nSam';

function draft(
  id: string,
  at: number,
  to: string,
  subject: string,
  body: string,
  history = true,
  attachments: WorkFileRef[] = [],
): WorkItem {
  return {
    id,
    title: `mail_send · ${to}`,
    type: 'draft',
    status: 'waiting',
    assignee: 'owner',
    by: 'agent:mail-morning',
    body: '',
    link: { id: DEMO_WORK.run, run: true, upto: 6 },
    chat: { id: DEMO_WORK.run, run: true },
    attachments: [],
    expires: iso(at + 7 * DAY),
    call: {
      tool: 'mail_send',
      args: JSON.stringify({ to: [to], subject, body, ...(attachments.length ? { attachments } : {}) }),
      kind: 'mail.send',
      target: to,
      holder: 'agent:mail-morning',
      run: DEMO_WORK.run,
      schema: MAIL_SCHEMA,
    },
    created: iso(at),
    updated: iso(at),
    history: history ? [{ at: iso(at), status: 'waiting', by: 'agent:mail-morning' }] : [],
  };
}

function recipe(
  id: string,
  at: number,
  title: string,
  /** The picture's ref, or null for a recipe kept without one (typed in, or pasted from a chat). */
  picture: string | null,
  data: { [key: string]: unknown },
  by = 'chat:c1a2b3c4d5e6',
): WorkItem {
  return {
    id,
    title,
    type: 'recipe',
    collection: DEMO_WORK.recipes,
    data,
    by,
    attachments: picture ? [{ ref: picture, mime: 'image/svg+xml', name: `${title}.svg` }] : [],
    created: iso(at),
    updated: iso(at),
    history: [{ at: iso(at), by }],
  };
}

const ing = (...texts: string[]) => texts.map((text) => ({ text, done: false }));

/** What the demo's work holds when it starts. */
export function demoWork(now: number): { items: WorkItem[]; collections: WorkCollection[] } {
  const morning = now - 3 * HOUR;
  const items: WorkItem[] = [
    draft(DEMO_WORK.draftAlice, morning + 2 * MINUTE, 'alice@example.com', 'Re: Dinner on Friday', ALICE_BODY, true, [
      { path: 'knowledge/recipes/lemon-tart.pdf' },
      { ref: TART_REF, name: 'lemon-tart.jpg' },
    ]),
    draft(
      DEMO_WORK.draftBob,
      morning + MINUTE,
      'bob@hausverwaltung.example',
      'Re: Heating maintenance on 4 December',
      'Hello Mr. Bauer,\n\n**the 4th of December between 8 and 12** works for us. Someone will be at home.\n\nBest regards,\nSam',
    ),
    {
      id: DEMO_WORK.question,
      title: 'Which address should the invoice for the bike repair go to?',
      type: 'question',
      status: 'waiting',
      assignee: 'owner',
      by: 'agent:mail-morning',
      body: 'Radhaus Müller asks where to send the invoice for order 2026-114: the home address, or the office?',
      link: { id: DEMO_WORK.run, run: true, upto: 6 },
      attachments: [],
      created: iso(morning),
      updated: iso(morning),
      history: [{ at: iso(morning), status: 'waiting', by: 'agent:mail-morning' }],
    },
    {
      id: DEMO_WORK.dentist,
      title: 'Dentist: check-up with Dr. Weber',
      type: 'task',
      status: 'open',
      assignee: 'owner',
      by: 'chat:f7e8d9c0b1a2',
      body: 'Check-up at 10:30. Bring the **referral letter** (attached) and the insurance card.',
      place: 'Praxis Dr. Weber, Hauptstraße 12',
      remindAt: iso(now - 20 * MINUTE),
      popped: true,
      unread: true,
      attachments: [{ ref: 'demo-letter', mime: 'image/svg+xml', name: 'referral.svg' }],
      created: iso(now - 4 * DAY),
      updated: iso(now - 20 * MINUTE),
      history: [{ at: iso(now - 4 * DAY), status: 'open', by: 'chat:f7e8d9c0b1a2' }],
    },
    {
      id: DEMO_WORK.parcel,
      title: 'Pick up the parcel at the post office',
      type: 'task',
      status: 'open',
      assignee: 'owner',
      by: 'owner',
      place: 'Post office, Lindenstraße 4',
      remindAt: iso(now + 3 * HOUR),
      attachments: [],
      created: iso(now - DAY),
      updated: iso(now - DAY),
      history: [{ at: iso(now - DAY), status: 'open' }],
    },
    {
      id: 'w-permit',
      title: 'Renew the parking permit',
      type: 'task',
      status: 'done',
      assignee: 'owner',
      by: 'owner',
      attachments: [],
      created: iso(now - 9 * DAY),
      updated: iso(now - 2 * DAY),
      history: [
        { at: iso(now - 9 * DAY), status: 'open' },
        { at: iso(now - 2 * DAY), status: 'done' },
      ],
    },
    recipe(DEMO_WORK.shakshuka, now - 2 * DAY, 'Shakshuka with feta', 'demo-shakshuka', {
      description: 'Eggs poached in a spiced tomato and pepper sauce, finished with feta and parsley.',
      yield: '2 portions',
      totalTime: '35 min',
      ingredients: ing(
        '4 eggs',
        '1 can chopped tomatoes',
        '2 red peppers',
        '1 onion',
        '2 cloves garlic',
        '1 tsp cumin',
        '1 tsp smoked paprika',
        '80 g feta',
        'Parsley',
      ),
      steps: [
        'Soften the onion and the peppers in olive oil, 8 minutes.',
        'Add the garlic and the spices; cook for a minute.',
        'Add the tomatoes and simmer until thick, 10 minutes.',
        'Make four hollows, crack an egg into each, cover and cook 6–8 minutes.',
        'Crumble the feta over it, scatter the parsley, serve from the pan.',
      ],
      url: 'https://www.example-recipes.com/shakshuka',
    }),
    recipe(DEMO_WORK.risotto, now - 6 * DAY, 'Lemon risotto', 'demo-risotto', {
      yield: '4 portions',
      totalTime: '40 min',
      ingredients: ing(
        '320 g risotto rice',
        '1.2 l vegetable stock',
        '1 shallot',
        '2 lemons',
        '60 g parmesan',
        '40 g butter',
        '100 ml white wine',
      ),
      steps: [
        'Sweat the shallot in butter.',
        'Toast the rice, deglaze with the wine.',
        'Add the stock a ladle at a time, 18 minutes.',
        'Stir in lemon zest, juice, parmesan and the rest of the butter.',
      ],
    }),
    recipe(DEMO_WORK.pancakes, now - 12 * DAY, 'Buttermilk pancakes', 'demo-pancakes', {
      yield: '12 pancakes',
      totalTime: '25 min',
      ingredients: ing(
        '250 g flour',
        '2 eggs',
        '400 ml buttermilk',
        '2 tbsp sugar',
        '1 tsp baking powder',
        'Butter for the pan',
      ),
      steps: [
        'Whisk the dry ingredients.',
        'Whisk the eggs into the buttermilk and fold in.',
        'Fry small rounds in butter until bubbles show; turn once.',
      ],
    }),
    recipe(DEMO_WORK.oats, now - 15 * DAY, 'Overnight oats', null, {
      yield: '2 jars',
      totalTime: '5 min + a night',
      ingredients: ing('100 g oats', '200 ml milk', '150 g yoghurt', '1 apple', 'Cinnamon'),
      steps: [
        'Stir oats, milk and yoghurt together.',
        'Grate in the apple, add cinnamon.',
        'Leave in the fridge overnight.',
      ],
    }),
    {
      id: 'w-oil',
      title: 'Olive oil',
      type: 'task',
      status: 'open',
      assignee: 'owner',
      by: 'owner',
      collection: DEMO_WORK.shopping,
      attachments: [],
      created: iso(now - DAY),
      updated: iso(now - DAY),
      history: [],
    },
    {
      id: 'w-coffee',
      title: 'Coffee beans',
      type: 'task',
      status: 'done',
      assignee: 'owner',
      by: 'owner',
      collection: DEMO_WORK.shopping,
      attachments: [],
      created: iso(now - 2 * DAY),
      updated: iso(now - DAY),
      history: [],
    },
  ];
  const collections: WorkCollection[] = [
    { id: DEMO_WORK.recipes, name: 'Recipes', type: 'recipe', view: 'cards', open: 0 },
    { id: DEMO_WORK.shopping, name: 'Shopping list', type: 'task', view: 'list', open: 0 },
  ];
  return { items, collections };
}

/** The run the morning's drafts came from: what the agent did before it parked them. */
function morningRun(now: number): DemoChat {
  const at = now - 3 * HOUR;
  return {
    meta: {
      id: DEMO_WORK.run,
      name: 'mail-morning',
      source: 'agent',
      agent: 'mail-morning',
      created: iso(at - 2 * MINUTE),
      updated: iso(at + 3 * MINUTE),
      read: iso(at + 3 * MINUTE),
      turns: 1,
      preview: 'Two replies drafted, one question for you.',
    },
    messages: [
      { role: 'user', content: 'Run now.' },
      {
        role: 'assistant',
        content:
          'Two replies drafted for your review (Alice, the property management) and one question about an invoice address.',
      },
    ],
    tools: [
      [
        { id: 901, parent: 0, tool: 'mail_list', args: '{"limit":10}', result: '[7 messages]', durationMs: 640 },
        {
          id: 904,
          parent: 0,
          tool: 'mail_read',
          args: '{"uid":4711}',
          result: JSON.stringify({
            uid: 4711,
            from: 'rechnung@radhaus-mueller.example',
            to: ['sam@example.com'],
            subject: 'Rechnung zu Auftrag 2026-114',
            date: iso(at - 14 * HOUR),
            body: 'Guten Tag, anbei die Rechnung zur Reparatur. Wohin dürfen wir sie schicken? Viele Grüße, Radhaus Müller',
            attachments: [{ id: '1', name: 'Rechnung-2026-114.pdf', type: 'application/pdf', size: 48213 }],
          }),
          durationMs: 410,
        },
        {
          id: 902,
          parent: 0,
          tool: 'mail_send',
          args: '{"to":["alice@example.com"]}',
          result: 'Not done yet: the owner reviews this call first (work item w-draft-alice).',
          durationMs: 12,
        },
        {
          id: 903,
          parent: 0,
          tool: 'mail_send',
          args: '{"to":["bob@hausverwaltung.example"]}',
          result: 'Not done yet: the owner reviews this call first (work item w-draft-bob).',
          durationMs: 11,
        },
      ],
    ],
  };
}

// ── the domain ───────────────────────────────────────────────────────────────

export function workDomain(ctx: DemoContext): DemoDomain {
  keepPictures();
  ctx.chats.push(morningRun(ctx.now()));
  const seed = demoWork(ctx.now());
  let items = seed.items;
  let collections = seed.collections;

  const closed = (it: WorkItem) => it.status === 'done' || it.status === 'dropped';
  const counted = (): WorkCollection[] =>
    collections.map((c) => ({ ...c, open: items.filter((i) => i.collection === c.id && !closed(i)).length }));
  const get = (id: string) => items.find((i) => i.id === id);
  const revisions = new DemoRevisions();

  /** Keep it; a change of what it says is a revision by `by`. */
  function put(it: WorkItem, by = 'owner'): WorkItem {
    const next = { ...it, updated: iso(ctx.now()) };
    const i = items.findIndex((x) => x.id === it.id);
    revisions.record(i >= 0 ? items[i] : undefined, next, by, next.updated);
    if (i >= 0) items[i] = next;
    else items = [next, ...items];
    return next;
  }

  /** Something changed: devices re-list their work and their inbox. */
  function changed(): void {
    ctx.soon({ type: 'work.changed', ws: ctx.ws });
    ctx.soon({ type: 'notification.changed', ws: ctx.ws });
  }

  function reply(it: WorkItem): void {
    ctx.soon({ type: 'work.item', ws: ctx.ws, item: it });
  }

  function status(it: WorkItem, s: string, note?: string, by = 'owner'): WorkItem {
    return {
      ...it,
      status: s,
      history: [...it.history, { at: iso(ctx.now()), status: s, by, ...(note ? { note } : {}) }],
    };
  }

  // ── the inbox: what waits on the owner, and what came due ──
  ctx.inbox.push({
    items: (): InboxEntry[] =>
      items.flatMap((it): InboxEntry[] => {
        const detail = {
          itemId: it.id,
          type: it.type,
          ...(it.call ? { tool: it.call.tool, target: it.call.target } : {}),
        };
        if (it.status === 'waiting' && it.assignee === 'owner') {
          return [
            {
              id: `work:${it.id}`,
              kind: 'work',
              at: it.created,
              read: false,
              waiting: true,
              title: it.title,
              message: it.body,
              chatId: it.chat?.id,
              detail,
            },
          ];
        }
        if (it.popped && !closed(it)) {
          return [
            {
              id: `remind:${it.id}`,
              kind: 'remind',
              at: it.updated,
              read: !it.unread,
              title: it.title,
              message: it.place ?? it.body,
              detail,
            },
          ];
        }
        return [];
      }),
    markRead: (ids) => {
      let n = 0;
      items = items.map((it) => {
        if (!it.popped || !it.unread || (ids && !ids.includes(`remind:${it.id}`))) return it;
        n++;
        return { ...it, unread: false };
      });
      return n;
    },
  });

  // ── a turn in an item's conversation ──
  function turn(
    chatId: string,
    input: string,
    answer: string,
    tool?: { name: string; args: string; result: string },
    done?: () => void,
  ): void {
    const t = ctx.beginTurn(chatId, input);
    const steps: Step[] = [{ after: 120, event: { type: 'chat.turnStart', chatId, frame: 0 } }];
    if (tool) {
      steps.push({
        after: 300,
        event: { type: 'chat.tool', chatId, phase: 'start', frame: 0, id: 951, tool: tool.name, args: tool.args },
      });
      steps.push({
        after: 400,
        event: {
          type: 'chat.tool',
          chatId,
          phase: 'end',
          frame: 0,
          id: 951,
          tool: tool.name,
          args: tool.args,
          result: tool.result,
          durationMs: 14,
        },
      });
    }
    for (const piece of answer.match(/\s*\S+/g) ?? [])
      steps.push({ after: 40, event: { type: 'chat.token', chatId, frame: 0, text: piece } });
    steps.push({ after: 100, event: { type: 'chat.turnEnd', chatId, frame: 0, tokens: 812 } });
    ctx.run(chatId, t, steps, () => {
      ctx.finish(chatId, t);
      done?.();
    });
  }

  /** The owner sent a draft back: the run is told, and the agent writes a new one that replaces it. */
  function sendBack(it: WorkItem, instruction: string): WorkItem {
    const call = { ...it.call!, answer: 'sendBack' };
    const back = put({ ...status(it, 'dropped', `sent back: ${instruction}`), call });
    const args = JSON.parse(it.call!.args) as { to: string[]; subject: string; body: string };
    const shorter = shorten(args.body, instruction);
    const nextId = ctx.mint('w-');
    const input = `[work item ${it.id} · mail_send] The owner did not send this. They ask: ${instruction}\nMake the call again with that in mind; it is parked for them as a new draft.`;
    const newArgs = JSON.stringify({ ...args, body: shorter });
    turn(
      it.call!.run,
      input,
      'Here is the new version. It is parked for you to review.',
      {
        name: 'mail_send',
        args: newArgs,
        result: `Not done yet: the owner reviews this call first (work item ${nextId}).`,
      },
      () => {
        const fresh = draft(nextId, ctx.now(), args.to[0], args.subject, shorter);
        fresh.replaces = it.id;
        fresh.call = { ...fresh.call!, args: newArgs };
        put(fresh);
        put({ ...get(it.id)!, replacedBy: nextId });
        changed();
      },
    );
    return back;
  }

  /** An item's conversation: the first message makes it (a chat with the item as its context). */
  function say(it: WorkItem, text: string): WorkItem {
    if (it.type === 'draft' && it.status === 'waiting') return sendBack(it, text);
    let chatId = it.chat?.id;
    let item = it;
    if (!chatId) {
      chatId = ctx.mint('');
      const chat = ctx.ensureChat(chatId, it.title);
      chat.meta = { ...chat.meta, name: it.title };
      item = put({ ...it, chat: { id: chatId } });
    }
    const { answer, change } = answerFor(item, text);
    turn(
      chatId,
      text,
      answer,
      change
        ? { name: 'work_update', args: JSON.stringify({ id: item.id, data: '…' }), result: '{"ok":true}' }
        : undefined,
      () => {
        if (change) {
          put({ ...get(item.id)!, data: change }, `chat:${chatId}`);
          changed();
        }
      },
    );
    return item;
  }

  function addTo(it: WorkItem, block: number): WorkItem[] {
    const type = DEMO_TYPES.find((t) => t.name === it.type);
    const b = type?.layout[block];
    if (!b || b.block !== 'checklist' || !b.actions?.length) return [];
    const key = (b.path ?? '').replace(/^\//, '');
    const list = ((it.data ?? {})[key] as { text: string; done?: boolean }[] | undefined) ?? [];
    const ticked = list.filter((e) => e.done);
    if (!ticked.length) return [];
    let target = collections.find((c) => c.name.toLowerCase() === b.actions![0].collection.toLowerCase());
    if (!target) {
      target = { id: ctx.mint('c-'), name: b.actions[0].collection, type: 'task', view: 'list', open: 0 };
      collections = [...collections, target];
    }
    const made = ticked.map((e) =>
      put({
        id: ctx.mint('w-'),
        title: e.text,
        type: 'task',
        status: 'open',
        assignee: 'owner',
        by: 'owner',
        collection: target!.id,
        body: `From ${it.title}.`,
        attachments: [],
        created: iso(ctx.now()),
        updated: iso(ctx.now()),
        history: [{ at: iso(ctx.now()), status: 'open' }],
      }),
    );
    put({
      ...it,
      data: { ...(it.data ?? {}), [key]: list.map((e) => ({ ...e, done: false })) },
      history: [...it.history, { at: iso(ctx.now()), by: 'owner', note: `${made.length} added to ${target.name}` }],
    });
    return made;
  }

  function attachments(list: WorkAttach[] | undefined, it: WorkItem): WorkItem['attachments'] {
    if (!list) return it.attachments;
    return list.flatMap((a) => {
      const had = it.attachments.find((x) => x.ref === a.ref);
      if (had) return [had];
      const blob = demoFile(a.ref);
      return blob ? [{ ref: a.ref, mime: blob.type || 'application/octet-stream', name: a.name }] : [];
    });
  }

  return {
    handle(cmd: ClientCommand): boolean {
      switch (cmd.cmd) {
        case 'work.list':
          ctx.soon({
            type: 'work.list',
            ws: ctx.ws,
            items: [...items],
            collections: counted(),
            types: DEMO_TYPES,
            defaultType: 'task',
          });
          return true;
        case 'work.get': {
          const it = get(cmd.id);
          if (it) reply(it);
          else ctx.soon({ type: 'error', text: 'work.get: work: no such item' });
          return true;
        }
        case 'work.create': {
          if (!cmd.title.trim()) {
            ctx.soon({ type: 'error', text: 'work.create: work: an item needs a title' });
            return true;
          }
          const type = DEMO_TYPES.find((t) => t.name === (cmd.type || 'task'));
          const it = put({
            id: ctx.mint('w-'),
            title: cmd.title,
            type: type?.name ?? 'task',
            ...(cmd.collection ? { collection: cmd.collection } : {}),
            ...(cmd.body ? { body: cmd.body } : {}),
            ...(cmd.data ? { data: cmd.data } : {}),
            ...(type?.workflow ? { status: 'open', assignee: cmd.assignee || 'owner' } : {}),
            ...(cmd.remindAt ? { remindAt: cmd.remindAt } : {}),
            ...(cmd.place ? { place: cmd.place } : {}),
            by: 'owner',
            attachments: [],
            created: iso(ctx.now()),
            updated: iso(ctx.now()),
            history: [{ at: iso(ctx.now()), ...(type?.workflow ? { status: 'open' } : {}) }],
          });
          reply(it);
          changed();
          return true;
        }
        case 'work.update': {
          const it = get(cmd.id);
          if (!it) return true;
          let next: WorkItem = { ...it };
          if (cmd.title?.trim()) next.title = cmd.title.trim();
          if (cmd.body !== undefined) next.body = cmd.body;
          if (cmd.data) next.data = cmd.data;
          if (cmd.status && cmd.status !== it.status) next = status(next, cmd.status);
          if (cmd.collection !== undefined) next.collection = cmd.collection || undefined;
          if (cmd.remindAt !== undefined) {
            next.remindAt = cmd.remindAt || undefined;
            next.popped = false;
            next.unread = false;
          }
          if (cmd.place !== undefined) next.place = cmd.place;
          if (cmd.markRead) next.unread = false;
          next.attachments = attachments(cmd.attachments, it);
          reply(put(next));
          changed();
          return true;
        }
        case 'work.answer': {
          const it = get(cmd.id);
          if (!it || it.type !== 'draft' || it.status !== 'waiting') {
            ctx.soon({ type: 'error', text: 'work.answer: work: the item is not a draft waiting for an answer' });
            return true;
          }
          let next: WorkItem;
          const to = it.call!.target ?? '';
          switch (cmd.action) {
            case 'approve':
            case 'approveEdited': {
              const edited = cmd.action === 'approveEdited' && !!cmd.args && cmd.args !== it.call!.args;
              next = put({
                ...status(it, 'done', 'ran'),
                call: {
                  ...it.call!,
                  answer: cmd.action,
                  args: edited ? cmd.args! : it.call!.args,
                  edited,
                  result: `Sent to ${to}.`,
                },
              });
              turn(
                it.call!.run,
                `[work item ${it.id} · mail_send] The owner approved the call${edited ? ' after changing it' : ''}, and it ran.\nResult: Sent to ${to}.`,
                'Noted: the reply is sent.',
              );
              break;
            }
            case 'sendBack':
              next = sendBack(it, cmd.instruction ?? '');
              break;
            default:
              next = put({
                ...status(it, 'dropped', cmd.reason ? `refused: ${cmd.reason}` : 'refused'),
                call: { ...it.call!, answer: 'reject' },
              });
          }
          reply(next);
          changed();
          return true;
        }
        case 'work.say': {
          const it = get(cmd.id);
          if (!it) return true;
          reply(say(it, cmd.text));
          changed();
          return true;
        }
        case 'work.action': {
          const it = get(cmd.id);
          if (!it) return true;
          const made = addTo(it, cmd.block);
          ctx.soon({
            type: 'work.acted',
            ws: ctx.ws,
            id: it.id,
            collection: made[0]?.collection,
            made,
          } satisfies ServerEvent);
          reply(get(it.id)!);
          changed();
          return true;
        }
        case 'work.files': {
          const it = get(cmd.id);
          if (!it?.call || it.status !== 'waiting') {
            ctx.soon({
              type: 'error',
              text: 'work.files: only a draft waiting for its answer has attachments to show',
            });
            return true;
          }
          ctx.soon({
            type: 'work.files',
            ws: ctx.ws,
            id: it.id,
            files: describeDemoFiles(cmd.files),
          } satisfies ServerEvent);
          return true;
        }
        case 'work.revisions': {
          const it = get(cmd.id);
          if (!it) {
            ctx.soon({ type: 'error', text: 'work.revisions: work: no such item' });
            return true;
          }
          ctx.soon({
            type: 'work.revisions',
            ws: ctx.ws,
            id: it.id,
            revisions: revisions.list(it, DEMO_TYPES, counted()),
          } satisfies ServerEvent);
          return true;
        }
        case 'work.restore': {
          const it = get(cmd.id);
          const old = it && revisions.get(it, cmd.rev);
          if (!it || !old) {
            ctx.soon({ type: 'error', text: `work.restore: work: no such revision: rev ${cmd.rev}` });
            return true;
          }
          if (it.call || !changedFields(it, old).length) {
            ctx.soon({ type: 'error', text: 'work.restore: work: that revision is what the item says now' });
            return true;
          }
          const note = `restored rev ${cmd.rev}`;
          reply(put({ ...it, ...content(old), history: [...it.history, { at: iso(ctx.now()), by: 'owner', note }] }));
          changed();
          return true;
        }
        case 'work.collectionCreate': {
          if (!cmd.name.trim() || collections.some((c) => c.name.toLowerCase() === cmd.name.trim().toLowerCase())) {
            ctx.soon({
              type: 'error',
              text: `work.collectionCreate: work: there is a collection called "${cmd.name}" already`,
            });
            return true;
          }
          const type = cmd.type || 'task';
          collections = [
            ...collections,
            {
              id: ctx.mint('c-'),
              name: cmd.name.trim(),
              type,
              view: cmd.view ?? (type === 'recipe' ? 'cards' : 'list'),
              open: 0,
            },
          ];
          changed();
          return true;
        }
        case 'work.collectionUpdate':
          collections = collections.map((c) =>
            c.id === cmd.id
              ? { ...c, ...(cmd.name ? { name: cmd.name } : {}), ...(cmd.view ? { view: cmd.view } : {}) }
              : c,
          );
          changed();
          return true;
        case 'work.collectionDelete':
          collections = collections.filter((c) => c.id !== cmd.id);
          items = items.map((i) => (i.collection === cmd.id ? { ...i, collection: undefined } : i));
          changed();
          return true;
      }
      return false;
    },
  };
}

/** The new body of a draft sent back: its first lines and the close, with what was asked for. */
export function shorten(body: string, instruction: string): string {
  const paras = body.split(/\n\n/);
  const greeting = paras[0] ?? '';
  const close = paras.at(-1) ?? '';
  const away = /friday|away/i.test(instruction) ? ' I am away until Thursday evening, so I will see you there.' : '';
  return `${greeting}\n\nthank you — Friday works, we will be there at seven and bring dessert.${away}\n\n${close}`;
}

/** What the assistant answers in an item's conversation, and the item's new data when it changes it. */
export function answerFor(it: WorkItem, text: string): { answer: string; change?: { [key: string]: unknown } } {
  if (it.type === 'recipe' && /vegetarian|vegan|without meat/i.test(text)) {
    const data = { ...(it.data ?? {}) } as { ingredients?: { text: string }[]; description?: string };
    return {
      answer: 'It already is vegetarian; I swapped the feta for halloumi so it holds up in the pan, and noted it.',
      change: {
        ...data,
        ingredients: (data.ingredients ?? []).map((e) =>
          /feta/.test(e.text) ? { ...e, text: '100 g halloumi, cubed' } : e,
        ),
      },
    };
  }
  if (it.place && /who|where|bring/i.test(text)) {
    return {
      answer: `It is with Dr. Weber, ${it.place}, at 10:30. Bring the referral letter — it is attached to this item — and your insurance card.`,
    };
  }
  return { answer: `Noted for “${it.title}”. Tell me what to change and I will update the item.` };
}
