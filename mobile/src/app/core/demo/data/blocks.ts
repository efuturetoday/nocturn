/**
 * The demo's chat with blocks (ADR-33): one turn per kind a show tool puts into a transcript — a
 * chart, a table, a diagram and a page — and a turn that shows a new version of the chart, as the
 * daemon persists them, on the calls of the turn's forest, so they come back through
 * `buildForestTools` like a real reloaded chat's. It answers no command of its own: listing and
 * opening it is the chat domain's.
 */

import type { Block, Message, ToolNode } from '../../protocol/nocturn-protocol';
import type { DemoChat, DemoContext, DemoDomain } from '../demo-domain';

const MINUTE = 60_000;
const iso = (t: number): string => new Date(t).toISOString();

/** The chat's id, for a test or a screenshot to open it by. */
export const BLOCKS_CHAT_ID = 'b10c4a5e1d00';

const RAIN = [
  ['Jan', 99, 159],
  ['Feb', 87, 127],
  ['Mar', 57, 97],
  ['Apr', 64, 111],
  ['May', 41, 83],
  ['Jun', 13, 34],
].flatMap(([month, lisbon, porto]) => [
  { month, city: 'Lisbon', mm: lisbon },
  { month, city: 'Porto', mm: porto },
]);

/** One block per kind, each as a show tool would hand it over, and a new version of the chart. */
export const DEMO_BLOCKS: readonly { tool: string; question: string; answer: string; block: Block }[] = [
  {
    tool: 'show_chart',
    question: 'How much does it rain in Lisbon and Porto in the first half of the year?',
    answer: 'Porto gets about twice the rain of Lisbon in every month; both dry out by June.',
    block: {
      id: 'r4inmo',
      kind: 'chart',
      title: 'Rain by month, 2026',
      body: JSON.stringify({
        $schema: 'https://vega.github.io/schema/vega-lite/v6.json',
        data: { values: RAIN },
        mark: { type: 'line', point: true },
        encoding: {
          x: { field: 'month', type: 'ordinal', sort: null, title: null },
          y: { field: 'mm', type: 'quantitative', title: 'mm' },
          color: { field: 'city', type: 'nominal', title: null },
          strokeDash: { field: 'city', type: 'nominal' },
        },
      }),
    },
  },
  {
    tool: 'show_chart',
    question: 'Change Rain by month, 2026: bars, and only Porto.',
    answer: 'Porto alone, as bars: January is its wettest month, June its driest.',
    block: {
      id: 'p2rtob',
      kind: 'chart',
      title: 'Rain in Porto by month, 2026',
      replaces: 'r4inmo',
      body: JSON.stringify({
        data: { values: RAIN.filter((r) => r.city === 'Porto') },
        mark: 'bar',
        encoding: {
          x: { field: 'month', type: 'ordinal', sort: null, title: null },
          y: { field: 'mm', type: 'quantitative', title: 'mm' },
        },
      }),
    },
  },
  {
    tool: 'show_table',
    question: 'And the flights for October?',
    answer: 'The week of **13 October** is the cheapest, with two direct options under €150.',
    block: {
      id: 'f4ight',
      kind: 'table',
      title: 'Flights to Lisbon, October',
      body: JSON.stringify({
        columns: ['week', 'airline', 'stops', 'eur'],
        rows: [
          ['6 Oct', 'TAP', 0, 212],
          ['13 Oct', 'TAP', 0, 146],
          ['13 Oct', 'easyJet', 0, 139],
          ['20 Oct', 'Lufthansa', 1, 187],
          ['27 Oct', 'TAP', 0, 268],
          ['27 Oct', 'Ryanair', 0, 171],
        ],
      }),
    },
  },
  {
    tool: 'show_diagram',
    question: 'How do my mail rules work again?',
    answer: 'A mail with a link from somebody unknown waits in quarantine until you say so on the phone.',
    block: {
      id: 'ma7rul',
      kind: 'diagram',
      title: 'What happens to a mail',
      body: [
        'flowchart TD',
        '  M[Mail arrives] --> S{Known sender?}',
        '  S -- yes --> I[Inbox]',
        '  S -- no --> L{Has a link?}',
        '  L -- yes --> Q[Quarantine]',
        '  L -- no --> I',
        '  Q --> A[Ask on the phone]',
      ].join('\n'),
    },
  },
  {
    tool: 'show_html',
    question: 'We were three at dinner, 86.40 — split it with a tip?',
    answer: 'About **31.68 EUR** each with a 10 % tip; change the numbers above to try others.',
    block: {
      id: 'b7l7sp',
      kind: 'html',
      title: 'Split the bill',
      body: `<!doctype html><html><head><style>
  label{display:block;margin:0 0 10px;font:11px var(--mono);text-transform:uppercase;letter-spacing:.08em;color:var(--muted)}
  input{display:block;width:100%;box-sizing:border-box;margin-top:4px;padding:8px;border:1px solid var(--line);border-radius:2px;background:transparent;color:var(--fg);font:15px var(--mono)}
  output{display:block;margin-top:14px;font:600 22px var(--font)}
</style></head><body>
  <label>Bill, EUR <input id="bill" type="number" value="86.40"></label>
  <label>People <input id="people" type="number" value="3" min="1"></label>
  <label>Tip, % <input id="tip" type="number" value="10"></label>
  <output id="out"></output>
  <script>
    const $ = (id) => document.getElementById(id);
    function update() {
      const each = ($('bill').valueAsNumber * (1 + $('tip').valueAsNumber / 100)) / Math.max(1, $('people').valueAsNumber);
      $('out').textContent = isFinite(each) ? each.toFixed(2) + ' EUR each' : '—';
    }
    document.querySelectorAll('input').forEach((i) => i.addEventListener('input', update));
    update();
  </script>
</body></html>`,
    },
  },
];

/** The chat: a question per block, each answered by a call that showed it, then a sentence. */
export function blocksChat(now: number): DemoChat {
  const start = now - 40 * MINUTE;
  const messages: (Message & { at?: string })[] = [];
  const tools: ToolNode[][] = [];
  DEMO_BLOCKS.forEach(({ tool, question, answer, block }, i) => {
    const at = start + i * 6 * MINUTE;
    const result = `Shown to the person as block ${block.id}: ${block.kind} "${block.title}"`;
    messages.push(
      { role: 'user', content: question, at: iso(at) },
      { role: 'assistant', content: '', toolCalls: [{ id: `b${i + 1}`, tool, args: '{}' }] },
      { role: 'tool', content: result, toolCallID: `b${i + 1}`, durationMs: 3 },
      { role: 'assistant', content: answer, at: iso(at + 20_000) },
    );
    // Call ids of their own, so no approval the demo keeps waiting in another chat names one of them.
    tools.push([{ id: 501 + i, parent: 0, tool, args: '{}', result, durationMs: 3, blocks: [block] }]);
  });
  const updated = start + (DEMO_BLOCKS.length - 1) * 6 * MINUTE + 20_000;
  return {
    meta: {
      id: BLOCKS_CHAT_ID,
      name: 'Rain, flights, mail rules and the bill',
      source: 'user',
      created: iso(start),
      updated: iso(updated),
      read: iso(updated),
      turns: DEMO_BLOCKS.length,
      preview: 'About 31.68 EUR each with a 10 % tip;',
    },
    messages,
    tools,
  };
}

export function blocksDomain(ctx: DemoContext): DemoDomain {
  ctx.chats.push(blocksChat(ctx.now()));
  return { handle: () => false };
}
