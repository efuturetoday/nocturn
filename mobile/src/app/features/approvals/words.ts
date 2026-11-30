import type { ApprovalDetail, ApprovalOption } from '../../core/protocol/nocturn-protocol';
import { KINDS, kindLabel, sshPhrase, type Phrase } from '../../core/kinds';
import type { Choice } from '../../shared/ui';

/**
 * How the app words an approval. Everything here is composed from the gate's own fields (kind, tool,
 * target, holder, secret alias) and from tables written here; nothing the model wrote reaches a
 * sentence. The model's words travel in `args` alone, which the sheet shows as data beside the
 * question and never inside it.
 */

/** What a question is worded from: the gate's action and whom it is for. */
export interface Asked {
  kind: string;
  tool?: string;
  target?: string;
}

/** The question per tool, for the tools the daemon ships and the ones the demo's extensions bring.
    A tool from an MCP server is `<server>_<tool>`. */
const TOOL_PHRASES: Record<string, Phrase> = {
  http_write: (t) => (t ? `Send data to ${t}?` : 'Send data over the network?'),
  http_read: (t) => (t ? `Read from ${t}?` : 'Read from the network?'),
  ping: (t) => (t ? `Ping ${t}?` : 'Ping a host?'),
  dns_resolve: (t) => (t ? `Look up ${t}?` : 'Look up a name?'),
  file_write: (t) => (t ? `Write to ${t}?` : 'Write a file?'),
  file_read: (t) => (t ? `Read ${t}?` : 'Read a file?'),
  file_remove: (t) => (t ? `Delete ${t}?` : 'Delete a file?'),
  file_move: (t) => (t ? `Move ${t}?` : 'Move a file?'),
  file_list: (t) => (t ? `List ${t}?` : 'List a folder?'),
  file_search: (t) => (t ? `Search in ${t}?` : 'Search files?'),
  file_stat: (t) => (t ? `Look at ${t}?` : 'Look at a file?'),
  mail_send: (t) => (t ? `Send a mail to ${t}?` : 'Send a mail?'),
  mail_read: (t) => (t ? `Read mail in ${t}?` : 'Read your mail?'),
  mail_list: (t) => (t ? `List mail in ${t}?` : 'List your mail?'),
  mail_search: (t) => (t ? `Search mail in ${t}?` : 'Search your mail?'),
  memory_write: () => 'Write a memory note?',
  remind: () => 'Set a reminder?',
  work_create: () => 'Add a work item?',
  work_update: () => 'Change a work item?',
  collection_create: (t) => (t ? `Make the collection ${t}?` : 'Make a new collection?'),
  notify: () => 'Send you a notification?',
  image_generate: (t) => (t ? `Make a picture with ${t}?` : 'Make a picture?'),
  image_edit: (t) => (t ? `Change a picture with ${t}?` : 'Change a picture?'),
  ssh_exec: sshPhrase,
  opnsense_unbound_add: (t) => (t ? `Add a DNS entry on ${t}?` : 'Add a DNS entry?'),
  opnsense_unbound_remove: (t) => (t ? `Remove a DNS entry on ${t}?` : 'Remove a DNS entry?'),
};

/** An estimate in dollars as a fact shows it: "about $0.078", a cent's fraction kept below a cent. */
export function costWords(usd: number | undefined): string {
  if (!usd || usd <= 0) return '';
  const digits = usd < 0.01 ? 4 : usd < 1 ? 3 : 2;
  return `about $${Number(usd.toFixed(digits))}`;
}

/**
 * The question in the owner's words: the tool's phrase, else the kind's, else "Use <tool> on
 * <target>?". A tool or kind the daemon adds later is still asked, by its name and its target.
 */
export function question(a: Asked): string {
  const kind = KINDS.get(a.kind);
  const phrase = (kind?.asksFirst && kind.ask) || (a.tool && TOOL_PHRASES[a.tool]) || (!a.tool && kind?.ask);
  if (phrase) return phrase(a.target);
  if (a.tool) return a.target ? `Use ${a.tool} on ${a.target}?` : `Use ${a.tool}?`;
  const label = kindLabel(a.kind);
  return a.target ? `${label}: ${a.target}?` : `${label}?`;
}

/** The question as a row's name: the same words without the question mark. */
export function questionLine(a: Asked): string {
  return question(a).replace(/\?$/, '');
}

/**
 * The tool as the fact table shows it. An MCP tool is `<server>_<tool>`; when the server is known
 * the two are set apart ("opnsense / unbound_add"), otherwise the name is shown as it is.
 */
export function toolLabel(tool: string | undefined, servers: readonly string[] = []): string {
  if (!tool) return '';
  const server = servers.find((s) => tool.startsWith(s + '_') && tool.length > s.length + 1);
  return server ? `${server} / ${tool.slice(server.length + 1)}` : tool;
}

/** Who asks, parsed from the holder the workspace names ("chat:<id>", "agent:<name>", …). */
export type Holder =
  | { kind: 'chat'; id?: string }
  | { kind: 'agent'; name: string }
  | { kind: 'remote'; device: string }
  | { kind: 'voice' }
  | { kind: 'extension'; name: string }
  | { kind: 'unknown' };

export function parseHolder(holder: string | undefined, chatId?: string): Holder {
  if (!holder) return chatId ? { kind: 'chat', id: chatId } : { kind: 'unknown' };
  if (holder === 'voice') return { kind: 'voice' };
  if (holder === 'chat') return { kind: 'chat', id: chatId };
  const [prefix, ...rest] = holder.split(':');
  const name = rest.join(':');
  switch (prefix) {
    case 'chat':
      return { kind: 'chat', id: name || chatId };
    case 'agent':
      return { kind: 'agent', name };
    case 'remote':
      return { kind: 'remote', device: name };
    case 'ext':
      return { kind: 'extension', name };
  }
  return { kind: 'unknown' };
}

/** What a chat is called on screen, by id; and whether it is an agent's run. */
export type ChatName = (id: string) => { name: string; agent?: string } | undefined;

/** Who asks, in two parts: the label, and the identifier after it (an agent, a device, a plugin)
    that a cap line sets as written (`n-id`). A chat's name is a name, part of the label. */
export interface Who {
  label: string;
  ident?: string;
}

/**
 * Who asks, as the sheet's cap line says it: "Chat · Install Immich", "Agent" `backup`, "Voice",
 * "Remote" `claude-desktop`, "Own code" `weather`. A chat the list does not know (yet) is just
 * "Chat"; a run whose holder was not sent says its agent.
 */
export function whoAsks(holder: string | undefined, chatId: string | undefined, chats: ChatName): Who {
  const h = parseHolder(holder, chatId);
  switch (h.kind) {
    case 'chat': {
      const c = h.id ? chats(h.id) : undefined;
      if (c?.agent) return { label: 'Agent', ident: c.agent };
      return { label: c?.name ? `Chat · ${c.name}` : 'Chat' };
    }
    case 'agent':
      return { label: 'Agent', ident: h.name };
    case 'remote':
      return { label: 'Remote', ident: h.device };
    case 'voice':
      return { label: 'Voice' };
    case 'extension':
      return { label: 'Own code', ident: h.name };
    case 'unknown':
      return { label: 'The assistant' };
  }
}

/** Who asks in one line, as an inbox row says it: "Agent · backup", "weather's own code". */
export function holderLabel(holder: string | undefined, chatId: string | undefined, chats: ChatName): string {
  const w = whoAsks(holder, chatId, chats);
  if (w.label === 'Own code' && w.ident) return `${w.ident}'s own code`;
  return w.ident ? `${w.label} · ${w.ident}` : w.label;
}

/** Where an ask's secret would go: the host of an ssh command or of a secret's own target, else the
    target as it stands. */
export function destination(a: Asked): string | undefined {
  const kind = KINDS.get(a.kind);
  return kind?.destination ? kind.destination(a.target) : a.target;
}

/** The note under a secret: where it goes, and that the model never has it. */
export function secretNote(target: string | undefined): string {
  return target
    ? `Sent only to ${target}. The assistant never sees it.`
    : 'Used by the tool alone. The assistant never sees it.';
}

/** A timed answer's length as the selector says it: "2 h", "30 min", "1 h 30". */
export function duration(ms: number | undefined): string {
  if (!ms || ms <= 0) return 'a while';
  const min = Math.round(ms / 60_000);
  if (min < 60) return `${min} min`;
  const h = Math.floor(min / 60);
  const rest = min % 60;
  return rest ? `${h} h ${rest}` : `${h} h`;
}

/** One answer of the remember selector, and the daemon's option it stands for. */
export interface Remember {
  choices: Choice[];
  /** The option each choice answers with, by choice value. A locked choice answers nothing. */
  option: Record<string, string>;
  /** The broader grant offered under "Always", if any: its option and its pattern. */
  wider?: { option: string; target: string };
}

/**
 * The remember selector of an ask, built from the options the daemon offered and nothing else:
 *
 * - Once is always there (the daemon never offers an ask without it).
 * - "For N h · this chat" is the timed answer, for a chat only.
 * - "Always" is in every chat for a chat, "for this agent" for an agent's ask.
 * - A wider grant is not a choice of its own: it is a line under Always.
 *
 * A locked ask offers only once: the answers that would remember are drawn hatched, with the reason
 * under the last of them, so the owner sees what is not on offer and why.
 */
export function rememberChoices(options: readonly ApprovalOption[], holder: Holder, locked: boolean): Remember {
  const once = options.find((o) => o.recall === 'never' && !o.widen);
  const timed = options.find((o) => o.recall === 'timed' && !o.widen);
  const always = options.find((o) => o.recall === 'always' && !o.widen);
  const wider = options.find((o) => !!o.widen);
  const isChat = holder.kind === 'chat';

  const choices: Choice[] = [];
  const option: Record<string, string> = {};
  if (once) {
    choices.push({ value: 'once', label: 'Once' });
    option['once'] = once.id;
  }
  if (timed) {
    choices.push({
      value: 'timed',
      label: isChat ? `${duration(timed.durationMs)} · this chat` : `For ${duration(timed.durationMs)}`,
    });
    option['timed'] = timed.id;
  } else if (locked && isChat) {
    choices.push({ value: 'timed', label: 'For a while', locked: true });
  }
  if (always) {
    choices.push({ value: 'always', label: 'Always' });
    option['always'] = always.id;
  } else if (wider && !locked) {
    // Only the wider grant remembers for good: Always is that grant, with nothing to choose under it.
    choices.push({ value: 'always', label: 'Always' });
    option['always'] = wider.id;
  } else if (locked) {
    choices.push({ value: 'always', label: 'Always', locked: true });
  }
  const lockedChoices = choices.filter((c) => c.locked);
  const last = lockedChoices.at(-1);
  if (last) last.reason = lockedReason(holder);

  return {
    choices,
    option,
    wider: always && wider?.widen ? { option: wider.id, target: wider.widen.target } : undefined,
  };
}

function lockedReason(h: Holder): string {
  return h.kind === 'agent'
    ? 'Remembering is locked: this tool always asks this agent.'
    : 'Remembering is locked: this tool always asks.';
}

/** The sub-line of "Always": where it holds. */
export function alwaysWhere(h: Holder): string {
  switch (h.kind) {
    case 'chat':
      return 'in every chat';
    case 'agent':
      return 'for this agent';
    case 'voice':
      return 'whenever you talk';
    default:
      return 'for this asker';
  }
}

/** How an ended approval ended, as the Recent line says it. */
export function outcomeWords(d: Pick<ApprovalDetail, 'outcome' | 'remembered' | 'target'>): string {
  switch (d.outcome) {
    case 'once':
      return 'Allowed once';
    case 'timed':
      return 'Allowed for a while';
    case 'always':
      return d.remembered && d.remembered !== d.target ? `Allowed always for ${d.remembered}` : 'Allowed always';
    case 'denied':
      return 'Denied';
    case 'expired':
      return 'No answer in time';
    case 'cancelled':
      return 'No longer needed';
    default:
      return 'Waiting';
  }
}

/** The kind column of an ended approval: what the answer was, in four letters or fewer. */
export function outcomeKind(outcome: ApprovalDetail['outcome']): string {
  switch (outcome) {
    case 'once':
      return 'once';
    case 'timed':
      return 'for';
    case 'always':
      return 'alw';
    case 'denied':
      return 'deny';
    case 'expired':
    case 'cancelled':
      return 'gone';
    default:
      return 'appr';
  }
}

/** Whether an outcome was an answer someone gave (rather than a lapse or a cancelled turn). */
export function answered(outcome: ApprovalDetail['outcome']): boolean {
  return outcome === 'once' || outcome === 'timed' || outcome === 'always' || outcome === 'denied';
}

/** The data line of an ask: tool and target, as the Recent row's name shows it. */
export function actionLine(a: Asked): string {
  return [a.tool, a.target].filter(Boolean).join(' ') || kindLabel(a.kind);
}
