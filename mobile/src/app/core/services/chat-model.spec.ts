import { describe, it, expect } from 'vitest';
import type { Message, ToolNode, ServerEvent, ChatSnapshot } from '../protocol/nocturn-protocol';
import {
  EMPTY,
  aboutOf,
  seed,
  applyEvent,
  pushUser,
  retryTurn,
  buildSnapshotMessages,
  buildForestTools,
  type ChatView,
} from './chat-model';

// Fold a live event sequence from a start state (default EMPTY) — the same path the service drives.
function fold(events: ServerEvent[], from: ChatView = EMPTY, now = 1000): ChatView {
  return events.reduce((v, e) => applyEvent(v, e, now), from);
}

describe('buildSnapshotMessages', () => {
  it('merges a multi-message assistant turn into ONE bubble', () => {
    // assistant(tool_calls) · tool(result) · assistant(text) — one rendered turn.
    const messages: Message[] = [
      { role: 'user', content: 'hi' },
      { role: 'assistant', content: '', toolCalls: [{ id: 'a', tool: 'http_read', args: '{}' }] },
      { role: 'tool', content: 'ok', toolCallID: 'a' },
      { role: 'assistant', content: 'done' },
    ];
    const forest: ToolNode[][] = [[{ id: 1, parent: 0, tool: 'http_read', args: '{}', result: 'ok' }]];

    const out = buildSnapshotMessages(messages, forest);

    expect(out).toHaveLength(2); // user + one merged assistant bubble
    expect(out[0]).toMatchObject({ role: 'user', content: 'hi' });
    expect(out[1].role).toBe('assistant');
    expect(out[1].content).toBe('done'); // empty first content, then the text round
    expect(out[1].tools).toHaveLength(1); // tools come from the forest group, not the flat toolCalls
    expect(out[1].tools[0]).toMatchObject({ key: 's1', tool: 'http_read', depth: 0 });
  });

  it('joins text across assistant rounds of the same turn', () => {
    const messages: Message[] = [
      { role: 'user', content: 'q' },
      { role: 'assistant', content: 'first' },
      { role: 'assistant', content: 'second' },
    ];
    const out = buildSnapshotMessages(messages, [[]]);
    expect(out[1].content).toBe('first\nsecond');
  });

  it('restores nested depth + parentId from the forest group', () => {
    const messages: Message[] = [
      { role: 'user', content: 'go' },
      { role: 'assistant', content: 'ok' },
    ];
    // code_run (id 1) around a nested http_read (id 2, parent 1).
    const forest: ToolNode[][] = [
      [
        { id: 1, parent: 0, tool: 'code_run', args: '{}' },
        { id: 2, parent: 1, tool: 'http_read', args: '{}' },
      ],
    ];
    const tools = buildSnapshotMessages(messages, forest)[1].tools;
    expect(tools.map((t) => [t.tool, t.depth, t.parentId])).toEqual([
      ['code_run', 0, undefined],
      ['http_read', 1, 1],
    ]);
  });

  it('gives a turn with no forest group empty tools', () => {
    const messages: Message[] = [
      { role: 'user', content: 'q' },
      { role: 'assistant', content: 'a' },
    ];
    const out = buildSnapshotMessages(messages, []); // no forest at all
    expect(out[1].tools).toEqual([]);
  });

  it('skips tool + system messages as bubbles', () => {
    const messages: Message[] = [
      { role: 'system', content: 'persona' },
      { role: 'user', content: 'hi' },
      { role: 'assistant', content: 'yo' },
    ];
    const out = buildSnapshotMessages(messages, [[]]);
    expect(out.map((m) => m.role)).toEqual(['user', 'assistant']);
  });
});

describe('buildForestTools', () => {
  const nodes: ToolNode[] = [
    { id: 1, parent: 0, tool: 'code_run', args: '{}' },
    { id: 2, parent: 1, tool: 'http_read', args: '{}', durationMs: 42 },
  ];

  it('uses snapshot `s` keys, is never running, restores depth + duration', () => {
    const tools = buildForestTools(nodes);
    expect(tools.map((t) => t.key)).toEqual(['s1', 's2']);
    expect(tools.every((t) => t.running === false)).toBe(true);
    expect(tools.map((t) => t.depth)).toEqual([0, 1]);
    expect(tools[1].durationMs).toBe(42);
  });
});

describe('seed', () => {
  it('replays the running turn (input + events) onto the transcript with live-keyed tools', () => {
    const snap: ChatSnapshot = {
      type: 'chat.snapshot',
      id: 'c1',
      messages: [
        { role: 'user', content: 'earlier' },
        { role: 'assistant', content: 'reply' },
      ],
      tools: [[], []],
      inflightRunning: true,
      inflightInput: 'now',
      inflightEvents: [
        { type: 'chat.turnStart', chatId: 'c1', frame: 0 },
        { type: 'chat.thinking', chatId: 'c1', frame: 0, text: 'hmm' },
        { type: 'chat.token', chatId: 'c1', frame: 0, text: 'partial' },
        { type: 'chat.tool', chatId: 'c1', phase: 'start', frame: 0, id: 5, tool: 'http_read', args: '{}' },
      ],
    };
    const v = seed(snap, 1000);
    expect(v.running).toBe(true);
    expect(v.messages.map((m) => m.role)).toEqual(['user', 'assistant', 'user', 'assistant']);
    const pending = v.messages[3];
    expect(pending).toMatchObject({ content: 'partial', thinking: 'hmm', pending: true });
    expect(pending.tools[0]).toMatchObject({ key: 'l5', running: true }); // live-keyed so a live ToolEnd updates it
  });

  it('shows a pending assistant bubble in the Submit→turnStart window (input, no events yet)', () => {
    const snap: ChatSnapshot = {
      type: 'chat.snapshot',
      id: 'c1',
      messages: [],
      tools: [],
      inflightRunning: true,
      inflightInput: 'just sent',
    };
    const v = seed(snap, 1000);
    expect(v.running).toBe(true);
    expect(v.messages.map((m) => [m.role, m.pending])).toEqual([
      ['user', false],
      ['assistant', true], // opened even before the first event streams, so the composer shows running
    ]);
  });

  it('is idle with no running turn', () => {
    const snap: ChatSnapshot = { type: 'chat.snapshot', id: 'c1', messages: [], tools: [] };
    expect(seed(snap, 1000)).toEqual(EMPTY);
  });
});

describe('applyEvent (live fold)', () => {
  it('opens the bubble on turnStart, streams token + thinking, ends the turn', () => {
    const v = fold([
      { type: 'chat.turnStart', chatId: 'c', frame: 0 },
      { type: 'chat.token', chatId: 'c', frame: 0, text: 'hel' },
      { type: 'chat.token', chatId: 'c', frame: 0, text: 'lo' },
      { type: 'chat.thinking', chatId: 'c', frame: 0, text: 'think' },
      { type: 'chat.turnEnd', chatId: 'c', frame: 0, tokens: 3 },
    ]);
    expect(v.running).toBe(false);
    expect(v.messages).toHaveLength(1);
    expect(v.messages[0]).toMatchObject({ role: 'assistant', content: 'hello', thinking: 'think', pending: false });
  });

  it('nests a tool by its enclosing frame and freezes duration on end', () => {
    const v = fold([
      { type: 'chat.turnStart', chatId: 'c', frame: 0 },
      { type: 'chat.tool', chatId: 'c', phase: 'start', frame: 0, id: 1, tool: 'code_run', args: '{}' },
      { type: 'chat.tool', chatId: 'c', phase: 'start', frame: 1, id: 2, tool: 'http_read', args: '{}' },
      {
        type: 'chat.tool',
        chatId: 'c',
        phase: 'end',
        frame: 1,
        id: 2,
        tool: 'http_read',
        args: '{}',
        result: 'ok',
        durationMs: 12,
      },
    ]);
    const tools = v.messages[0].tools;
    expect(tools.map((t) => [t.key, t.depth, t.parentId])).toEqual([
      ['l1', 0, undefined],
      ['l2', 1, 1],
    ]);
    expect(tools[1]).toMatchObject({ running: false, durationMs: 12 });
    expect(tools[0].running).toBe(true); // still open
  });

  it('ignores events for non-frame-0 answer text and unknown types', () => {
    const v = fold([
      { type: 'chat.turnStart', chatId: 'c', frame: 0 },
      { type: 'chat.token', chatId: 'c', frame: 1, text: 'nested' }, // sub-agent text — not the main bubble
    ]);
    expect(v.messages[0].content).toBe('');
  });
});

// The whole point of the unification: a live sequence and the snapshot of its end state must reduce
// to the SAME rendered messages — pinning the two paths together so they cannot drift.
describe('convergence: live fold vs snapshot seed', () => {
  it('a completed turn folds equal to its persisted snapshot', () => {
    // Live: user submits, one tool round, then the answer.
    const live = pushUser(EMPTY, 'q');
    const streamed = fold(
      [
        { type: 'chat.turnStart', chatId: 'c', frame: 0 },
        { type: 'chat.tool', chatId: 'c', phase: 'start', frame: 0, id: 1, tool: 'http_read', args: '{}' },
        {
          type: 'chat.tool',
          chatId: 'c',
          phase: 'end',
          frame: 0,
          id: 1,
          tool: 'http_read',
          args: '{}',
          result: 'ok',
          durationMs: 7,
        },
        { type: 'chat.token', chatId: 'c', frame: 0, text: 'answer' },
        { type: 'chat.turnEnd', chatId: 'c', frame: 0, tokens: 2 },
      ],
      live,
    );

    // Snapshot: the same turn as the daemon persists it (transcript + per-turn forest, no inflight).
    const snap: ChatSnapshot = {
      type: 'chat.snapshot',
      id: 'c',
      messages: [
        { role: 'user', content: 'q' },
        { role: 'assistant', content: '', toolCalls: [{ id: 'http_read', tool: 'http_read', args: '{}' }] },
        { role: 'tool', content: 'ok', toolCallID: 'http_read' },
        { role: 'assistant', content: 'answer' },
      ],
      tools: [[{ id: 1, parent: 0, tool: 'http_read', args: '{}', result: 'ok', durationMs: 7 }]],
    };
    const seeded = seed(snap, 0);

    // Keys differ by namespace (live `l` vs snapshot `s`) and live tools carry startedAt — normalize
    // those away; everything that renders (roles, text, nesting, durations) must match.
    const norm = (v: ChatView) =>
      v.messages.map((m) => ({
        role: m.role,
        content: m.content,
        pending: m.pending,
        tools: m.tools.map((t) => ({
          tool: t.tool,
          depth: t.depth,
          parentId: t.parentId,
          durationMs: t.durationMs,
          running: t.running,
        })),
      }));

    expect(norm(streamed)).toEqual(norm(seeded));
    expect(streamed.running).toBe(seeded.running); // both idle at turn end
  });
});

describe('the pictures a message carries', () => {
  const img = { ref: 'a'.repeat(64), mime: 'image/jpeg' };

  it('come back with the owner’s message from a snapshot', () => {
    const msgs = buildSnapshotMessages([{ role: 'user', content: 'look', images: [img] }], []);
    expect(msgs[0].images).toEqual([img]);
  });

  it('ride the echoed bubble, and a mid-turn reopen shows them', () => {
    expect(pushUser(EMPTY, '', [img]).messages[0]).toMatchObject({ role: 'user', content: '', images: [img] });
    const v = seed(
      { type: 'chat.snapshot', id: 'c', messages: [], tools: [], inflightRunning: true, inflightImages: [img] },
      0,
    );
    expect(v.messages[0].images).toEqual([img]);
  });
});

describe('the pictures an image tool made', () => {
  const made = { ref: 'b'.repeat(64), mime: 'image/png' };
  const args = '{"prompt":"a lighthouse"}';

  it('are the answer’s, live and from the snapshot alike', () => {
    const live = fold([
      { type: 'chat.turnStart', chatId: 'c', frame: 0 },
      { type: 'chat.tool', chatId: 'c', phase: 'start', frame: 0, id: 1, tool: 'image_generate', args },
      {
        type: 'chat.tool',
        chatId: 'c',
        phase: 'end',
        frame: 0,
        id: 1,
        tool: 'image_generate',
        args,
        result: '{}',
        images: [made],
      },
      { type: 'chat.token', chatId: 'c', frame: 0, text: 'Here it is.' },
      { type: 'chat.turnEnd', chatId: 'c', frame: 0, tokens: 9 },
    ]);
    expect(live.messages[0].images).toEqual([made]);

    const snap = buildSnapshotMessages(
      [
        { role: 'user', content: 'draw' },
        { role: 'assistant', content: '', toolCalls: [{ id: 'a', tool: 'image_generate', args }] },
        { role: 'tool', content: '{}', toolCallID: 'a', images: [made] },
        { role: 'assistant', content: 'Here it is.' },
      ],
      [[{ id: 1, parent: 0, tool: 'image_generate', args, result: '{}' }]],
    );
    expect(snap[1]).toMatchObject({ role: 'assistant', content: 'Here it is.', images: [made] });
    expect(snap[0].images).toBeUndefined();
  });

  it('a nested call’s pictures arrive with the top-level call around it, once', () => {
    const v = fold([
      { type: 'chat.turnStart', chatId: 'c', frame: 0 },
      { type: 'chat.tool', chatId: 'c', phase: 'start', frame: 0, id: 1, tool: 'code_run', args: '{}' },
      { type: 'chat.tool', chatId: 'c', phase: 'start', frame: 1, id: 2, tool: 'image_generate', args },
      { type: 'chat.tool', chatId: 'c', phase: 'end', frame: 1, id: 2, tool: 'image_generate', args, images: [made] },
      { type: 'chat.tool', chatId: 'c', phase: 'end', frame: 0, id: 1, tool: 'code_run', args: '{}', images: [made] },
    ]);
    expect(v.messages[0].images).toEqual([made]);
  });
});

describe('a voice note', () => {
  const audio = { ref: 'b'.repeat(64), mime: 'audio/ogg', durationMs: 4200 };

  it('comes back from a snapshot with its words as the text', () => {
    const msgs = buildSnapshotMessages([{ role: 'user', content: 'lights off', audio }], []);
    expect(msgs[0]).toMatchObject({ content: 'lights off', audio });
  });

  it('rides the echoed bubble, and a mid-turn reopen shows it', () => {
    expect(pushUser(EMPTY, 'lights off', [], audio).messages[0]).toMatchObject({ content: 'lights off', audio });
    expect(pushUser(EMPTY, 'typed').messages[0].audio).toBeUndefined();
    const v = seed(
      {
        type: 'chat.snapshot',
        id: 'c',
        messages: [],
        tools: [],
        inflightRunning: true,
        inflightInput: 'lights off',
        inflightAudio: audio,
      },
      0,
    );
    expect(v.messages[0]).toMatchObject({ content: 'lights off', audio });
  });
});

describe('a refused message', () => {
  const sent = {
    messages: [{ role: 'user' as const, content: 'hi', thinking: '', tools: [], pending: false }],
    running: true,
  };

  it('clears running and keeps the reason when the daemon answers `error` before any turn began', () => {
    const v = applyEvent(sent, { type: 'error', text: 'model "x" cannot see pictures' }, 0);
    expect(v.running).toBe(false);
    expect(v.failed).toBe('model "x" cannot see pictures');
  });

  it('ignores an error while a turn answers, or when nothing waits', () => {
    const answering = {
      ...sent,
      messages: [...sent.messages, { ...sent.messages[0], role: 'assistant' as const, pending: true }],
    };
    expect(applyEvent(answering, { type: 'error', text: 'x' }, 0)).toBe(answering);
    expect(applyEvent({ ...sent, running: false }, { type: 'error', text: 'x' }, 0).failed).toBeUndefined();
  });
});

describe('a retried turn', () => {
  const bubble = (role: 'user' | 'assistant', content: string, over = {}) => ({
    role,
    content,
    thinking: '',
    tools: [],
    pending: false,
    ...over,
  });
  const failed: ChatView = {
    messages: [
      bubble('user', 'one'),
      bubble('assistant', 'ok'),
      bubble('user', 'two'),
      bubble('assistant', 'half an ans', { error: 'HTTP 404' }),
    ],
    running: false,
  };

  it('keeps the owner’s message once, drops what the failed turn left and runs', () => {
    const v = retryTurn({ ...failed, failed: 'x' });
    expect(v.messages.map((m) => m.content)).toEqual(['one', 'ok', 'two']);
    expect(v.running).toBe(true);
    expect(v.failed).toBeUndefined();
  });

  it('is what chat.retried does on every device, once however often it is told', () => {
    const v = fold(
      [
        { type: 'chat.retried', chatId: 'c' },
        { type: 'chat.retried', chatId: 'c' },
        { type: 'chat.turnStart', chatId: 'c', frame: 0 },
        { type: 'chat.token', chatId: 'c', frame: 0, text: 'answer' },
        { type: 'chat.turnEnd', chatId: 'c', frame: 0, tokens: 3 },
      ],
      failed,
    );
    expect(v.messages.map((m) => [m.role, m.content])).toEqual([
      ['user', 'one'],
      ['assistant', 'ok'],
      ['user', 'two'],
      ['assistant', 'answer'],
    ]);
    expect(v.running).toBe(false);
    expect(v.messages.at(-1)!.error).toBeUndefined();
  });

  it('a refused retry ends the wait and keeps the reason', () => {
    const v = applyEvent({ ...retryTurn(failed), retried: true }, { type: 'error', text: 'chat.retry: nope' }, 0);
    expect(v.running).toBe(false);
    expect(v.failed).toBe('chat.retry: nope');
    expect(v.retried).toBe(true);
  });
});

describe('what a call showed', () => {
  const chart = { kind: 'chart' as const, title: 'Rain', body: '{"mark":"bar"}' };
  const tool = (phase: 'start' | 'end', extra: object = {}): ServerEvent =>
    ({
      type: 'chat.tool',
      chatId: 'c',
      phase,
      frame: 0,
      id: 4,
      tool: 'show_chart',
      args: '{}',
      ...extra,
    }) as ServerEvent;

  it('rides the call’s end live, and comes back with it from the forest', () => {
    const live = fold([
      { type: 'chat.turnStart', chatId: 'c', frame: 0 },
      tool('start'),
      tool('end', { result: 'shown', durationMs: 2, blocks: [chart] }),
      { type: 'chat.turnEnd', chatId: 'c', frame: 0, tokens: 0 },
    ]);
    expect(live.messages[0].tools[0].blocks).toEqual([chart]);
    const snap = buildForestTools([{ id: 4, parent: 0, tool: 'show_chart', result: 'shown', blocks: [chart] }]);
    expect(snap[0].blocks).toEqual([chart]);
  });

  it('is absent from a call that showed nothing', () => {
    expect(buildForestTools([{ id: 1, parent: 0, tool: 'time_now' }])[0]).not.toHaveProperty('blocks');
  });
});

describe('a message’s context', () => {
  it('stays beside the owner’s words in a snapshot, in flight and as a chip', () => {
    const context = { label: 'About · Shakshuka', text: '<work-item># Shakshuka</work-item>' };
    const snap = {
      type: 'chat.snapshot',
      id: 'c1',
      messages: [
        { role: 'user', content: 'what goes in?', context },
        { role: 'assistant', content: 'eggs' },
      ],
      tools: [],
      inflightRunning: true,
      inflightContext: { text: 'Run now.' },
    } as ChatSnapshot;
    const v = seed(snap, 0);
    expect(v.messages[0]).toMatchObject({ role: 'user', content: 'what goes in?', context });
    expect(v.messages[2]).toMatchObject({ role: 'user', content: '', context: { text: 'Run now.' } });
    expect(aboutOf(v.messages[0].context)).toBe('About · Shakshuka');
    expect(aboutOf(v.messages[2].context)).toBe('With context');
    expect(aboutOf(undefined)).toBe('');
  });
});
