/**
 * The demo's user chats: the transcripts it starts with, the scripted turn a new message plays, and
 * the commands that list, open, send to, cancel and read them.
 *
 * Everything time-shaped is derived from a `now` handed in, never from a literal, so the lists read
 * as "12 minutes ago" whenever the app is opened rather than as a frozen date from whenever this
 * file was written.
 *
 * The transcripts are `Message[]` + `ToolNode[][]` — the persisted shapes — so they go through the
 * app's own `buildSnapshotMessages`/`buildForestTools` and render with the same nesting a real
 * reloaded chat would have. Each message carries the time it was stored (`at`, which the daemon does
 * not send yet: `features/chat/chat.contract.ts`).
 *
 * The chats live in the daemon's shared store (`DemoContext.chats`), not here: an agent run is a chat
 * too (`data/automations.ts`), and `chat.list`, `chat.open` and `chat.cancel` serve both stores.
 */

import type { Audio, Image, ServerEvent, ToolNode } from '../../protocol/nocturn-protocol';
import type { TimedMessage } from '../../../shared/conversation/chat.contract';
import type { DemoChat, DemoContext, DemoDomain, Step } from '../demo-domain';
import { chatApprovalRequest } from './approvals';
import {
  DEMO_DEFAULT_PRESET,
  DEMO_PRESETS,
  DEMO_TRANSCRIPT,
  demoAudio,
  demoImages,
  demoPendingModel,
  demoTranscript,
} from './chat-media';
import { lighthouseChat } from './pictures';

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;

const iso = (t: number): string => new Date(t).toISOString();

/** The user chats the demo starts with: two read (one with the pictures an image tool made), one
    unread. */
export function demoUserChats(now: number): DemoChat[] {
  return [lighthouseChat(now), releaseNotes(now), flights(now)];
}

/** What the daemon's turn error reads when the model endpoint answers `status`. */
export function failedTurnError(status: string): string {
  return `openai: POST https://models.example/v1/chat/completions: HTTP ${status}: ${status === '404' ? 'model not found' : 'upstream error'}`;
}

export function chatDomain(ctx: DemoContext): DemoDomain {
  ctx.chats.push(...demoUserChats(ctx.now()));

  /** Reply with the chat's snapshot. An id the demo has never seen is a freshly minted chat, which
      the client is allowed to open before its first message — it gets an empty transcript. */
  function open(id: string): void {
    const chat = ctx.chats.find((c) => c.meta.id === id);
    const turn = ctx.turns.get(id);
    ctx.soon({
      type: 'chat.snapshot',
      id,
      messages: chat?.messages ?? [],
      tools: chat?.tools ?? [],
      ...(turn
        ? {
            inflightRunning: true,
            inflightInput: turn.input,
            inflightEvents: turn.events,
            ...(turn.images?.length ? { inflightImages: turn.images } : {}),
            ...(turn.audio ? { inflightAudio: turn.audio } : {}),
          }
        : {}),
    });
  }

  function submit(
    id: string,
    typed: string,
    refs?: string[],
    note?: { ref: string; durationMs: number },
    model?: string,
  ): void {
    if (ctx.turns.has(id)) return; // a turn is already running in this chat
    // A voice note's text is what the demo "heard" in it, as the daemon's is its transcript — or, for
    // a model that hears audio, what was written down at its upload, usually nothing.
    const audio = note ? demoAudio(note) : null;
    if (note && (!audio || typed.trim())) {
      ctx.soon({
        type: 'error',
        text: audio ? 'a voice note carries no text: its transcript is its text' : 'attachment: not a recording',
      });
      return;
    }
    const preset =
      model || ctx.chats.find((c) => c.meta.id === id)?.meta.model || demoPendingModel(id) || DEMO_DEFAULT_PRESET;
    const hears = DEMO_PRESETS.some((p) => p.name === preset && p.audio);
    const text = audio ? (hears ? demoTranscript(audio.ref) : DEMO_TRANSCRIPT) : typed;
    ctx.ensureChat(id, text || (audio ? 'Voice note' : 'Pictures'));

    // "fail 404" (or any status): the model endpoint answers with that status and the turn fails.
    const failing = /^fail(?:\s+(\d{3}))?\b/i.exec(text);
    if (failing) {
      const turn = ctx.beginTurn(id, text);
      const err = failedTurnError(failing[1] ?? '404');
      ctx.run(
        id,
        turn,
        [
          { after: 150, event: { type: 'chat.turnStart', chatId: id, frame: 0 } },
          { after: 400, event: { type: 'chat.turnEnd', chatId: id, frame: 0, err, tokens: 0 } },
        ],
        () => ctx.finish(id, turn, err),
      );
      return;
    }

    play(id, text, demoImages(refs), audio ?? undefined);
  }

  /** The scripted turn on the owner's message: streamed up to its approval, which resumes it. */
  function play(id: string, text: string, images: Image[], audio?: Audio): void {
    const approvalId = ctx.mint('ap');
    const turn = ctx.beginTurn(id, text, approvalId);
    if (images.length) turn.images = images;
    if (audio) turn.audio = audio;
    turn.resume = (approved) => resumeSteps(id, approved);
    ctx.run(id, turn, openingSteps(id, text, approvalId));
  }

  /**
   * RETRY of the last turn, failed or not (a good one is regenerated), as the daemon does it: refused
   * while a turn runs or when the chat has no owner's message; otherwise the owner's message and what the turn left after it come out of the
   * transcript (its forest group and its count with them), the error is cleared, every device is told
   * with `chat.retried`, and the scripted turn runs on the same message, which the transcript then
   * keeps once. The demo's endpoint has recovered by then: a retried "fail 404" goes through.
   */
  function retry(id: string): void {
    const chat = ctx.chats.find((c) => c.meta.id === id);
    if (ctx.turns.has(id)) {
      ctx.soon({ type: 'error', text: 'chat.retry: chat: a turn is running' });
      return;
    }
    const at = chat ? chat.messages.map((m) => m.role).lastIndexOf('user') : -1;
    if (!chat || at < 0) {
      ctx.soon({ type: 'error', text: 'chat.retry: chat: no turn to run again' });
      return;
    }
    const own = chat.messages[at];
    chat.messages = chat.messages.slice(0, at);
    chat.tools = chat.tools.slice(0, chat.messages.filter((m) => m.role === 'user').length);
    chat.meta = { ...chat.meta, turns: Math.max(chat.meta.turns - 1, 0), err: undefined };
    ctx.soon({ type: 'chat.activity', ws: ctx.ws, chat: chat.meta });
    ctx.soon({ type: 'chat.retried', chatId: id });
    play(id, own.content ?? '', own.images ?? [], own.audio);
  }

  function cancel(id: string): void {
    const turn = ctx.turns.get(id);
    if (!turn) return;
    turn.seq = -1; // invalidates every step still scheduled for it
    ctx.turns.delete(id);
    if (turn.approvalId) ctx.soon({ type: 'approval.resolved', id: turn.approvalId });
    ctx.soon({ type: 'chat.turnEnd', chatId: id, frame: 0, err: 'cancelled', tokens: 0 });
    ctx.finish(id, turn);
  }

  function markRead(id: string): void {
    const chat = ctx.chats.find((c) => c.meta.id === id);
    if (!chat || chat.meta.read === chat.meta.updated) return;
    chat.meta = { ...chat.meta, read: chat.meta.updated };
    ctx.soon({ type: 'chat.activity', ws: ctx.ws, chat: chat.meta });
  }

  return {
    handle(cmd) {
      switch (cmd.cmd) {
        case 'chat.list':
          ctx.soon({ type: 'chat.list', ws: ctx.ws, kind: cmd.kind, chats: ctx.metasOf(cmd.kind) });
          return true;
        case 'chat.open':
          open(cmd.id);
          return true;
        case 'chat.submit':
          submit(cmd.id, cmd.text, cmd.images, cmd.audio, cmd.model);
          return true;
        case 'chat.retry':
          retry(cmd.id);
          return true;
        case 'chat.cancel':
          cancel(cmd.id);
          return true;
        case 'chat.markRead':
          markRead(cmd.id);
          return true;
      }
      return false;
    },
  };
}

// ── the scripted turn ────────────────────────────────────────────────────────
//
// The one thing in the demo that has to be convincing, because it is the app's whole argument: a
// turn runs, it reaches for an effect it does not yet have permission for, and it parks until a
// human on this device answers.
//
// A turn is expressed as timed steps rather than as a single blob, so it STREAMS: tokens arrive a
// few tens of milliseconds apart, a tool frame opens before it closes and ticks its own timer while
// open. The daemon schedules them; nothing here touches a timer or the DOM.
//
// The tool ids matter. `frame` on a `chat.tool` is the ENCLOSING call (0 = top level) and `id` is
// the call itself, so `http_read` at frame 1 nests under `code_run` — the host-bridge nesting a real
// run produces. `approval.request.frame` then names the http_write call by ITS id, which is what
// freezes that frame's timer and paints the parked branch.

/** Gap between streamed tokens — slow enough to read as typing, fast enough not to test patience. */
const TOKEN_MS = 22;
const THINKING_MS = 32;

const CODE_RUN = 1;
const HTTP_READ = 2;
const HTTP_WRITE = 3;

/**
 * Everything up to and including the approval request. The turn then hangs — deliberately — until
 * `resumeSteps` runs, which is the only honest way to show that the effect really is parked.
 */
export function openingSteps(chatId: string, input: string, approvalId: string): Step[] {
  const steps: Step[] = [{ after: 60, event: { type: 'chat.turnStart', chatId, frame: 0 } }];

  push(steps, THINKING_MS, chunks(thinkingFor(input)), (text) => ({ type: 'chat.thinking', chatId, frame: 0, text }));

  steps.push({
    after: 140,
    event: {
      type: 'chat.tool',
      chatId,
      phase: 'start',
      frame: 0,
      id: CODE_RUN,
      tool: 'code_run',
      args: JSON.stringify({ language: 'js' }),
    },
  });
  steps.push({
    after: 90,
    event: {
      type: 'chat.tool',
      chatId,
      phase: 'start',
      frame: CODE_RUN, // nested: the script reached back through the host bridge
      id: HTTP_READ,
      tool: 'http_read',
      args: JSON.stringify({ url: 'https://api.github.com/repos/nocturn/nocturn/issues?state=open' }),
    },
  });
  steps.push({
    after: 480,
    event: {
      type: 'chat.tool',
      chatId,
      phase: 'end',
      frame: CODE_RUN,
      id: HTTP_READ,
      tool: 'http_read',
      args: JSON.stringify({ url: 'https://api.github.com/repos/nocturn/nocturn/issues?state=open' }),
      result: JSON.stringify({ open: 9, matching: 0 }),
      durationMs: 476,
    },
  });
  steps.push({
    after: 120,
    event: {
      type: 'chat.tool',
      chatId,
      phase: 'end',
      frame: 0,
      id: CODE_RUN,
      tool: 'code_run',
      args: JSON.stringify({ language: 'js' }),
      result: JSON.stringify({ matching: 0 }),
      durationMs: 604,
    },
  });

  push(steps, TOKEN_MS, chunks(OPENING_TEXT), (text) => ({ type: 'chat.token', chatId, frame: 0, text }));

  steps.push({
    after: 220,
    event: {
      type: 'chat.tool',
      chatId,
      phase: 'start',
      frame: 0,
      id: HTTP_WRITE,
      tool: 'http_write',
      args: JSON.stringify({ url: 'https://api.github.com/repos/nocturn/nocturn/issues', method: 'POST' }),
    },
  });
  steps.push({ after: 260, event: chatApprovalRequest(chatId, approvalId, HTTP_WRITE) });

  return steps;
}

/**
 * The rest of the turn, once the human has answered. Both branches exist because both will be
 * taken: a reviewer is at least as likely to press Deny as to hold an Allow, and a demo that only
 * survives approval would misrepresent what the gate does with a refusal.
 */
export function resumeSteps(chatId: string, approved: boolean): Step[] {
  const args = JSON.stringify({ url: 'https://api.github.com/repos/nocturn/nocturn/issues', method: 'POST' });
  const steps: Step[] = [
    {
      after: 320,
      event: approved
        ? {
            type: 'chat.tool',
            chatId,
            phase: 'end',
            frame: 0,
            id: HTTP_WRITE,
            tool: 'http_write',
            args,
            result: JSON.stringify({ number: 118, state: 'open' }),
            durationMs: 508,
          }
        : {
            type: 'chat.tool',
            chatId,
            phase: 'end',
            frame: 0,
            id: HTTP_WRITE,
            tool: 'http_write',
            args,
            err: 'denied by the human',
            durationMs: 11,
          },
    },
  ];

  push(steps, TOKEN_MS, chunks(approved ? ALLOWED_TEXT : DENIED_TEXT), (text) => ({
    type: 'chat.token',
    chatId,
    frame: 0,
    text,
  }));
  steps.push({ after: 120, event: { type: 'chat.turnEnd', chatId, frame: 0, tokens: approved ? 1284 : 1131 } });
  return steps;
}

// ── the prose ────────────────────────────────────────────────────────────────

// Each paragraph is ONE line: a newline inside a paragraph is a space in Markdown, and a demo that
// wrapped its prose at a column would only look right because the renderer forgives it.
const OPENING_TEXT = [
  'I read the open issues first — nine of them, none covering this.',
  '',
  'So the next step is to file one. That is a write to a host you have not granted yet, so it is not mine to make:',
].join('\n');

const ALLOWED_TEXT = [
  '',
  '',
  'Filed as **#118**, with the context from this chat in the body. Nothing else needed writing.',
].join('\n');

const DENIED_TEXT = [
  '',
  '',
  'Understood — nothing was written, and the grant was not remembered. The draft is still here if you want to take it somewhere else.',
].join('\n');

/** A little reasoning that acknowledges what was actually typed, so the turn is not visibly canned. */
function thinkingFor(input: string): string {
  const asked = input.trim().replace(/\s+/g, ' ').slice(0, 60) || 'the request';
  return `The ask: "${asked}". Check what is already on record before writing anything back.`;
}

// ── plumbing ─────────────────────────────────────────────────────────────────

/** Split text into token-sized pieces, keeping the whitespace attached like a real tokenizer does. */
function chunks(text: string): string[] {
  return text.match(/\s*\S+|\s+/g) ?? [];
}

/** Append one step per chunk, each `after` ms behind the last. */
function push(steps: Step[], after: number, parts: string[], build: (text: string) => ServerEvent): void {
  for (const text of parts) steps.push({ after, event: build(text) });
}

// ── the transcripts ──────────────────────────────────────────────────────────

/** A finished chat whose turn read a URL and wrote a memory note — two tools, one nested. */
function releaseNotes(now: number): DemoChat {
  const updated = now - 12 * MINUTE;
  const created = now - 40 * MINUTE;
  const messages: TimedMessage[] = [
    { role: 'user', content: 'Draft the release notes for 0.4 from the commits since 0.3.', at: iso(created) },
    {
      role: 'assistant',
      content: '',
      toolCalls: [
        {
          id: 't1',
          tool: 'http_read',
          args: '{"url":"https://api.github.com/repos/nocturn/nocturn/compare/v0.3...v0.4"}',
        },
      ],
      at: iso(created + 20_000),
    },
    { role: 'tool', content: '{"total_commits":37,"files_changed":112}', toolCallID: 't1', durationMs: 412 },
    {
      role: 'assistant',
      at: iso(updated),
      content: [
        '37 commits since 0.3. The shape of it:',
        '',
        '## Approvals',
        '',
        'Approvals now carry the gate action as structure rather than prose, so the phone words the question itself and a widened grant can never hide beside an exact one.',
        '',
        '- An answer names how long it holds: once, for two hours in this chat, or always.',
        '- A wider pattern is its own line under "Always", never a second button beside the exact one.',
        '- A refusal is never remembered; only an allow can be.',
        '',
        '## Sandbox',
        '',
        'The sandbox got a wall-clock deadline and a memory cap, both enforced by the host rather than by the script, so a loop that never yields is stopped all the same.',
        '',
        '- Deadline: 30 s per call by default, set per tool in the manifest.',
        '- Memory: 64 MB per instance; growing past it ends the call with an error the model can read.',
        '',
        '## Knowledge',
        '',
        'Knowledge search landed behind an embedder port, with the index refusing to mix models: re-embedding is a deliberate step, not something a configuration change does quietly.',
        '',
        '| Area | Commits | Files |',
        '| --- | ---: | ---: |',
        '| Approvals | 14 | 41 |',
        '| Sandbox | 9 | 27 |',
        '| Knowledge | 8 | 30 |',
        '| Other | 6 | 14 |',
        '',
        'Two changes need a note for anyone upgrading: the permissions file moved from `grants.json` into the tree, and a timed grant now ends with the chat it was given in.',
        '',
        '```sh',
        'nocturn serve --host 127.0.0.1',
        '```',
        '',
        'I saved the full draft as a memory note — say the word and I will push it to the repo.',
      ].join('\n'),
    },
  ];
  const tools: ToolNode[][] = [
    [
      {
        id: 1,
        parent: 0,
        tool: 'http_read',
        args: '{"url":"https://api.github.com/repos/nocturn/nocturn/compare/v0.3...v0.4"}',
        result: '{"total_commits":37,"files_changed":112}',
        durationMs: 412,
      },
      {
        id: 2,
        parent: 0,
        tool: 'memory_write',
        args: '{"path":"drafts/release-0.4.md"}',
        result: 'written',
        durationMs: 18,
      },
    ],
  ];
  return {
    meta: {
      id: 'c1a2b3c4d5e6',
      name: 'Release notes for 0.4',
      source: 'user',
      created: iso(created),
      updated: iso(updated),
      read: iso(updated), // read
      turns: 1,
      preview: '37 commits since 0.3. The shape of it:',
    },
    messages,
    tools,
  };
}

/** The UNREAD chat — `updated` past `read`, so the list dot and the tab badge are visible. */
function flights(now: number): DemoChat {
  const updated = now - 3 * HOUR;
  const created = now - 3 * HOUR - 4 * MINUTE;
  const messages: TimedMessage[] = [
    { role: 'user', content: 'What is the cheapest week to fly to Lisbon in October?', at: iso(created) },
    {
      role: 'assistant',
      content: '',
      toolCalls: [
        { id: 't1', tool: 'http_read', args: '{"url":"https://api.example-flights.com/fares?to=LIS&month=10"}' },
      ],
    },
    { role: 'tool', content: '{"cheapest_week":"2026-10-13","median_eur":146}', toolCallID: 't1', durationMs: 733 },
    {
      role: 'assistant',
      at: iso(updated),
      content:
        'The week of **13 October** — fares sit around €146 return, about a third under the month median. ' +
        'The two weeks either side are school holidays somewhere in the catchment and cost roughly double.',
    },
  ];
  const tools: ToolNode[][] = [
    [
      {
        id: 1,
        parent: 0,
        tool: 'http_read',
        args: '{"url":"https://api.example-flights.com/fares?to=LIS&month=10"}',
        result: '{"cheapest_week":"2026-10-13","median_eur":146}',
        durationMs: 733,
      },
    ],
  ];
  return {
    meta: {
      id: 'f7e8d9c0b1a2',
      name: 'Cheapest week to fly to Lisbon',
      source: 'user',
      created: iso(created),
      updated: iso(updated),
      // no `read` — never read, so it shows unread
      turns: 1,
      preview: 'The week of 13 October — fares sit around €146 return,',
    },
    messages,
    tools,
  };
}
