/**
 * What runs without being asked: the agents and their past runs — and the commands that list them
 * and fire an agent. Reminders are work items (data/work.ts).
 *
 * A run is a chat in the AGENT store, so the past run is seeded into the daemon's shared chat store
 * and a fired one is streamed through the same turn runner a user chat uses. `chat.list` and
 * `chat.open` for the agent store are therefore served by `data/chat.ts`, from the same store.
 *
 * Everything time-shaped is derived from a `now` handed in, never from a literal, so the lists read
 * as "6 hours ago" and "in 2 hours" whenever the app is opened.
 */

import type { Agent, Message, ToolNode } from '../../protocol/nocturn-protocol';
import type { DemoChat, DemoContext, DemoDomain, Step } from '../demo-domain';

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

const iso = (t: number): string => new Date(t).toISOString();

/** An instant as the daemon writes one: in its own zone, with its offset (Go's RFC 3339), which the
    app reads to say a cron line in the phone's clock. The demo daemon runs where the phone does. */
export function localIso(t: number): string {
  const d = new Date(t);
  const off = -d.getTimezoneOffset();
  const p = (v: number): string => String(Math.floor(Math.abs(v))).padStart(2, '0');
  const wall = new Date(t + off * MINUTE).toISOString().slice(0, 19);
  return `${wall}${off < 0 ? '-' : '+'}${p(off / 60)}:${p(off % 60)}`;
}

/** The morning briefing's schedule, and when it last fired and fires next, on this device's clock
    (the demo daemon runs where the phone does). */
const BRIEFING_CRON = '0 7 * * *';
const BRIEFING_HOUR = 7;

/** The next 07:00 after `now`, local. */
export function nextBriefing(now: number): number {
  const d = new Date(now);
  const at = new Date(d.getFullYear(), d.getMonth(), d.getDate(), BRIEFING_HOUR, 0).getTime();
  return at > now ? at : new Date(d.getFullYear(), d.getMonth(), d.getDate() + 1, BRIEFING_HOUR, 0).getTime();
}

/** When the last scheduled run ended: two minutes after the 07:00 before the next one (now, if that
    is still to come). */
export function lastBriefing(now: number): number {
  const next = new Date(nextBriefing(now));
  return Math.min(now, new Date(next.getFullYear(), next.getMonth(), next.getDate() - 1, BRIEFING_HOUR, 2).getTime());
}

export function demoAgents(now = Date.now()): Agent[] {
  return [
    {
      name: 'morning-briefing',
      description: 'Reads the calendar and the headlines, then writes the day into a memory note.',
      when: BRIEFING_CRON,
      tools: ['http_read', 'memory_read', 'memory_write', 'notify'],
      asks: true,
      effort: 'low',
      budgetMs: 120_000,
      next: localIso(nextBriefing(now)),
      last: { id: 'a9b8c7d6e5f4', at: iso(lastBriefing(now)) },
    },
    {
      name: 'mail-morning',
      description: 'Goes through the night’s mail every morning and drafts the replies for you to review.',
      when: '30 6 * * *',
      tools: ['mail_list', 'mail_read', 'mail_send', 'work'],
      asks: true,
      effort: 'medium',
      budgetMs: 300_000,
      next: iso(now + 21 * HOUR),
      last: { id: 'm0a1b2c3d4e5', at: iso(now - 3 * HOUR) },
    },
    {
      name: 'inbox-triage',
      description: 'Sorts the unread mail and flags what actually needs an answer. Manual only.',
      tools: ['http_read', 'notify'],
      asks: false,
      pending: ['http_read'],
    },
    {
      name: 'backup',
      description: 'Copies the notes and the configs to the NAS every night and says when it could not.',
      when: '0 3 * * *',
      tools: ['file_read', 'http_read', 'http_write', 'mail_send'],
      asks: false,
      pending: ['http_write', 'mail_send'],
      next: iso(now + 17 * HOUR),
    },
    {
      name: 'photo-sorter',
      description: 'Sorts the week’s photos into folders by day and place. Manual only.',
      tools: ['file_read', 'file_write'],
      asks: true,
    },
    {
      name: 'weekly-review',
      description: 'Every Sunday evening, sums up the week from memory and the open work.',
      when: '0 18 * * 0',
      tools: ['memory_read', 'notify'],
      asks: true,
      next: iso(now + 3 * DAY),
    },
  ];
}

/** The agent runs the demo starts with: one past run of the scheduled agent. */
export function demoAgentRuns(now: number): DemoChat[] {
  return [briefingRun(now), failedRun(now)];
}

/** An older run that ended badly, so the runs list shows both outcomes. */
function failedRun(now: number): DemoChat {
  const updated = lastBriefing(now) - 2 * DAY;
  return {
    meta: {
      id: 'b1c2d3e4f5a6',
      name: 'morning-briefing',
      source: 'agent',
      agent: 'morning-briefing',
      created: iso(updated - MINUTE),
      updated: iso(updated),
      read: iso(updated),
      turns: 1,
      preview: 'Could not reach calendar',
      err: 'Could not reach calendar',
    },
    messages: [
      { role: 'user', content: 'Run your scheduled task now.' },
      { role: 'assistant', content: 'Could not reach calendar. Nothing was written.' },
    ],
    tools: [[]],
  };
}

export function automationsDomain(ctx: DemoContext): DemoDomain {
  ctx.chats.push(...demoAgentRuns(ctx.now()));
  const agents = demoAgents(ctx.now());

  /** Fire an agent: a run is a chat in the AGENT store, created by the daemon and streamed like any
      other. It ends with a `notification`, the in-app half of the wake a real run would push. */
  function fire(name: string, task?: string): void {
    const id = ctx.mint('ru');
    const now = new Date(ctx.now()).toISOString();
    const input = task ?? 'Run your scheduled task now.';
    const chat: DemoChat = {
      meta: {
        id,
        name,
        source: 'agent',
        agent: name,
        created: now,
        updated: now,
        read: now,
        turns: 0,
        preview: 'Running…',
      },
      messages: [],
      tools: [],
    };
    ctx.chats.unshift(chat);
    ctx.soon({ type: 'chat.activity', ws: ctx.ws, chat: chat.meta });
    setState(name, { running: true, runId: id });

    const turn = ctx.beginTurn(id, input);
    ctx.run(id, turn, agentRunSteps(id, name), () => {
      if (turn.seq === -1) return; // stopped meanwhile
      ctx.finish(id, turn);
      setState(name, { running: false, runId: undefined, last: { id, at: new Date(ctx.now()).toISOString() } });
      ctx.emit({
        type: 'notification',
        ws: ctx.ws,
        kind: 'notify',
        chatId: id,
        title: name,
        message: 'The run finished — three items, nothing needing you.',
      });
    });
  }

  /** Change one agent's state and push the roster, as the daemon does when a run starts or ends. */
  function setState(name: string, patch: Partial<Agent>): void {
    const i = agents.findIndex((a) => a.name === name);
    if (i < 0) return;
    agents[i] = { ...agents[i], ...patch };
    ctx.soon({ type: 'agent.list', ws: ctx.ws, agents: [...agents] });
  }

  /** Stop: the run ends with the cancellation as its outcome. */
  function stop(name: string): void {
    const id = agents.find((a) => a.name === name)?.runId;
    const turn = id ? ctx.turns.get(id) : undefined;
    if (!id || !turn) return;
    turn.seq = -1;
    ctx.turns.delete(id);
    ctx.soon({ type: 'chat.turnEnd', chatId: id, frame: 0, err: 'stopped', tokens: 0 });
    ctx.finish(id, turn);
    const chat = ctx.chats.find((c) => c.meta.id === id);
    if (chat) {
      chat.meta = { ...chat.meta, err: 'stopped' };
      ctx.soon({ type: 'chat.activity', ws: ctx.ws, chat: chat.meta });
    }
    setState(name, {
      running: false,
      runId: undefined,
      last: { id, at: new Date(ctx.now()).toISOString(), err: 'stopped' },
    });
  }

  return {
    handle(cmd) {
      switch (cmd.cmd) {
        case 'agent.list':
          ctx.soon({ type: 'agent.list', ws: ctx.ws, agents: [...agents] });
          return true;
        case 'agent.fire':
          fire(cmd.name, cmd.task);
          return true;
        case 'agent.stop':
          stop(cmd.name);
          return true;
      }
      return false;
    },
  };
}

/** A short agent run: no approval, because a scheduled run that needed one would park and the
    reviewer would have fired something that just sits there. */
export function agentRunSteps(chatId: string, name: string): Step[] {
  const args = JSON.stringify({ url: 'https://api.example-news.com/top?n=5' });
  const text = `Three things: the standup moved to 10:00, the invoice from last month is still unpaid, and it rains from midday.`;
  const steps: Step[] = [
    { after: 80, event: { type: 'chat.turnStart', chatId, frame: 0 } },
    { after: 60, event: { type: 'chat.thinking', chatId, frame: 0, text: `Running ${name}: read, summarise, file.` } },
    { after: 140, event: { type: 'chat.tool', chatId, phase: 'start', frame: 0, id: 1, tool: 'http_read', args } },
    {
      after: 420,
      event: {
        type: 'chat.tool',
        chatId,
        phase: 'end',
        frame: 0,
        id: 1,
        tool: 'http_read',
        args,
        result: '{"items":5}',
        durationMs: 417,
      },
    },
  ];
  for (const part of text.match(/\s*\S+/g) ?? [])
    steps.push({ after: 22, event: { type: 'chat.token', chatId, frame: 0, text: part } });
  steps.push({ after: 120, event: { type: 'chat.turnEnd', chatId, frame: 0, tokens: 642 } });
  return steps;
}

/** A past run of the scheduled agent, in the AGENT store — it badges the Agents tab, not Chat. */
function briefingRun(now: number): DemoChat {
  const updated = lastBriefing(now);
  const messages: Message[] = [
    { role: 'user', content: 'Run your scheduled task now.' },
    {
      role: 'assistant',
      content: '',
      toolCalls: [{ id: 't1', tool: 'http_read', args: '{"url":"https://api.example-news.com/top?n=5"}' }],
    },
    { role: 'tool', content: '{"items":5}', toolCallID: 't1', durationMs: 289 },
    {
      role: 'assistant',
      content:
        'Three things today: the standup moved to 10:00, the invoice from last month is still unpaid, ' +
        'and it rains from midday. Written to `briefings/today.md`.',
    },
  ];
  const tools: ToolNode[][] = [
    [
      {
        id: 1,
        parent: 0,
        tool: 'http_read',
        args: '{"url":"https://api.example-news.com/top?n=5"}',
        result: '{"items":5}',
        durationMs: 289,
      },
      {
        id: 2,
        parent: 0,
        tool: 'memory_write',
        args: '{"path":"briefings/today.md"}',
        result: 'written',
        durationMs: 21,
      },
      {
        id: 3,
        parent: 0,
        tool: 'notify',
        args: '{"message":"Your briefing is ready."}',
        result: 'sent',
        durationMs: 7,
      },
    ],
  ];
  return {
    meta: {
      id: 'a9b8c7d6e5f4',
      name: 'morning-briefing',
      source: 'agent',
      agent: 'morning-briefing',
      created: iso(updated - 2 * MINUTE),
      updated: iso(updated),
      read: iso(updated),
      turns: 1,
      preview: 'Three things today: the standup moved to 10:00,',
    },
    messages,
    tools,
  };
}
