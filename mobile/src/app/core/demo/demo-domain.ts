/**
 * The contract between the demo daemon and the domains it is made of.
 *
 * `DemoDaemon` (demo-daemon.ts) owns the mechanics every domain shares — the clock, the way out, the
 * chat store and the turn runner — and routes each `ClientCommand` to its domains in a fixed order
 * until one says it handled it. A domain (one file under `data/`) owns everything else about its
 * part of the world: the data the demo starts with AND the commands that read or change it. So the
 * people building the Permissions page and the people building the transcript each edit one file,
 * and neither edits the daemon.
 *
 * A domain is made once per daemon by a factory that is handed a `DemoContext`, so its state is its
 * own and a fresh daemon (a reconnect, a test) starts from the same world.
 *
 * ## Serving a command the daemon does not know yet
 *
 * A slice that needs a protocol message the generated types do not have yet declares it in its own
 * `*.contract.ts`, then adds a case to ITS domain file — nothing else. `cmd` is typed as the union of
 * today's generated commands, so the new one is matched by a cast, and the answer is cast into a
 * `ServerEvent` on the way out:
 *
 *     import type { MediaUploadCmd, MediaUploaded } from '../../../features/media/media.contract';
 *
 *     handle(cmd) {
 *       const c = cmd as ClientCommand | MediaUploadCmd;
 *       switch (c.cmd) {
 *         case 'media.upload':
 *           ctx.soon({ type: 'media.uploaded', id: c.id } satisfies MediaUploaded as unknown as ServerEvent);
 *           return true;
 *       }
 *       return false;
 *     }
 *
 * When the generated types catch up, the casts and the contract file go and the case stays.
 */

import type {
  Audio,
  Chat,
  ClientCommand,
  Image,
  InboxEntry,
  Message,
  ServerEvent,
  Source,
  ToolNode,
} from '../protocol/nocturn-protocol';

/** One part of the demo's world. `handle` returns true when the command was this domain's, which
    stops the daemon offering it to the domains after this one. */
export interface DemoDomain {
  handle(cmd: ClientCommand): boolean;
}

/** Makes a domain for one daemon. Seeding the shared chat store, if the domain has chats, happens
    here. */
export type DemoDomainFactory = (ctx: DemoContext) => DemoDomain;

/** One canned chat: its list metadata plus the material a `chat.snapshot` is built from. */
export interface DemoChat {
  meta: Chat;
  messages: Message[];
  /** One nested tool forest per turn (turns are 1:1 with the transcript's user messages). */
  tools: ToolNode[][];
}

/** One scheduled event: `after` ms from the previous step. */
export interface Step {
  after: number;
  event: ServerEvent;
}

/** A turn in flight: enough to hand it over on a mid-turn `chat.open`, and to finish it later. */
export interface Turn {
  seq: number;
  input: string;
  /** The pictures the owner's message carried — kept with it when the turn is persisted. */
  images?: Image[];
  /** The recording the owner's message was spoken as, when it was a voice note. */
  audio?: Audio;
  events: ServerEvent[]; // exactly what has streamed, replayable by the client's own reducer
  text: string; // the frame-0 tokens so far — becomes the persisted assistant message
  nodes: ToolNode[]; // the finished tool calls — becomes the turn's forest
  /** The approval this turn is parked on, if any. */
  approvalId?: string;
  /** The rest of the turn once its approval is answered, `approved` already decided by the broker's
      rule. Set by whoever started the turn, read by whoever resolves the approval — so the domain
      that answers `approval.resolve` needs to know nothing about what the turn says next. */
  resume?: (approved: boolean) => Step[];
}

/** A part of the inbox another domain than the one answering `notification.list` keeps (work items,
    as the daemon's inbox is a box of registered sources): what it shows, and marking it read. */
export interface DemoInboxSource {
  items(): InboxEntry[];
  /** Mark the named ids read (every one when none are named); how many changed. */
  markRead(ids: readonly string[] | undefined): number;
}

/** What the daemon hands every domain: its clock, its way out, and the chat mechanics that chat,
    agent runs and approvals all share. */
export interface DemoContext {
  /** The workspace every answer is addressed to. A second workspace's contents are not modelled. */
  readonly ws: string;
  now(): number;
  /** Send an event now — for steps already running on the schedule. */
  emit(event: ServerEvent): void;
  /** Reply on the next tick — a command is never answered synchronously inside `send`. */
  soon(event: ServerEvent): void;
  schedule(delayMs: number, fn: () => void): void;
  /** An id shaped like the daemon's (lowercase hex), counted rather than random so a test can
      predict it and two runs of the demo look the same. One counter for every domain. */
  mint(prefix: string): string;

  /** Every chat of every store (user and agent), shared: a domain with chats pushes its own here
      when it is made. */
  readonly chats: DemoChat[];
  /** The live turn per chat id. */
  readonly turns: Map<string, Turn>;
  /** The inbox's sources besides the approvals domain's own; a domain registers one when it is made. */
  readonly inbox: DemoInboxSource[];
  /** Register a new turn in a chat, numbered so a later cancel or supersede can invalidate it. */
  beginTurn(chatId: string, input: string, approvalId?: string): Turn;
  /** Play a step list against a chat, dropping everything if the turn was superseded meanwhile;
      `done` runs one tick after the last step. */
  run(chatId: string, turn: Turn, steps: Step[], done?: () => void): void;
  /** Persist a finished turn into the chat's transcript and announce it. */
  finish(chatId: string, turn: Turn, err?: string): void;
  /** The chat for an id, creating it when the client minted a fresh one. */
  ensureChat(id: string, text: string): DemoChat;
  /** The list metadata of one store, newest first. */
  metasOf(kind: Source): Chat[];
}
