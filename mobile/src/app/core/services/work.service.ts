import { Injectable, computed, effect, inject, signal, untracked } from '@angular/core';
import { ConnectionService } from './connection.service';
import { WorkspaceService } from './workspace.service';
import type {
  Audio,
  CallFile,
  Image,
  ServerEvent,
  WorkAttach,
  WorkCollection,
  WorkCreateCmd,
  WorkFileRef,
  WorkItem,
  WorkRevision,
  WorkType,
  WorkUpdateCmd,
} from '../protocol/nocturn-protocol';

/** What the app holds of a workspace's work: the items (newest first), the collections, the types. */
export interface WorkState {
  ws: string | null;
  items: WorkItem[];
  collections: WorkCollection[];
  types: WorkType[];
  /** The type an item made without one gets, as the daemon says. */
  defaultType: string;
  loaded: boolean;
}

export const NO_WORK: WorkState = { ws: null, items: [], collections: [], types: [], defaultType: '', loaded: false };

/**
 * The fold of the work events onto what the app holds. `work.list` replaces it whole; `work.item`
 * (the answer to every command that changed one) and `work.acted` put the items they carry in place,
 * new ones on top, so a page shows the change before the broadcast's re-list arrives. Anything for
 * another workspace leaves it as it is. Pure: the service and its spec share it.
 */
export function reduceWork(state: WorkState, e: ServerEvent, ws: string | null): WorkState {
  if (!('ws' in e) || e.ws !== ws) return state;
  switch (e.type) {
    case 'work.list':
      return {
        ws: e.ws,
        items: e.items,
        collections: e.collections,
        types: e.types,
        defaultType: e.defaultType,
        loaded: true,
      };
    case 'work.item':
      return { ...state, items: upsert(state.items, [e.item]) };
    case 'work.acted':
      return { ...state, items: upsert(state.items, e.made) };
  }
  return state;
}

function upsert(items: readonly WorkItem[], changed: readonly WorkItem[]): WorkItem[] {
  const out = [...items];
  for (const it of changed) {
    const i = out.findIndex((x) => x.id === it.id);
    if (i >= 0) out[i] = it;
    else out.unshift(it);
  }
  return out;
}

/** One item's revisions as the daemon last listed them, newest first. */
export interface Revisions {
  ws: string;
  id: string;
  list: WorkRevision[];
}

/**
 * The fold of `work.revisions` onto the revisions the app holds: the answer for the active
 * workspace replaces them, anything else leaves them as they are. Pure, as `reduceWork`.
 */
export function reduceRevisions(state: Revisions | null, e: ServerEvent, ws: string | null): Revisions | null {
  if (e.type !== 'work.revisions' || e.ws !== ws) return state;
  return { ws: e.ws, id: e.id, list: e.revisions };
}

/** What the files a draft's call names would be when sent, as the daemon last described them. */
export interface DraftFiles {
  ws: string;
  id: string;
  files: CallFile[];
}

/**
 * The fold of `work.files` onto what the app holds: the answer for the active workspace replaces it.
 * Answers come in the order they were asked, so the last one is about the list asked for last.
 */
export function reduceFiles(state: DraftFiles | null, e: ServerEvent, ws: string | null): DraftFiles | null {
  if (e.type !== 'work.files' || e.ws !== ws) return state;
  return { ws: e.ws, id: e.id, files: e.files };
}

/** The item waits for the owner's answer: a draft to review, a question. */
export function waitsOnOwner(it: WorkItem): boolean {
  return it.status === 'waiting' && it.assignee === 'owner';
}

/** A draft answer's extras: the edited arguments, the instruction, the reason. */
export interface AnswerExtra {
  args?: string;
  instruction?: string;
  reason?: string;
}

/** What a mini-chat message carries besides its words. */
export interface SayExtra {
  images?: Image[];
  audio?: Audio;
}

/**
 * WorkService is the active workspace's work items, collections and types (ADR-32). State sync, as
 * the rest of the control plane: it lists on connecting and on switching workspace, and again when
 * the daemon says something changed (`work.changed`); the commands that change one item are
 * answered with it (`work.item`), which is folded in at once.
 *
 * Nothing is optimistic but a ticked checklist entry, which the page shows ticked while the update
 * is under way; every other change waits for the daemon's word, so two devices converge on its.
 */
@Injectable({ providedIn: 'root' })
export class WorkService {
  private readonly conn = inject(ConnectionService);
  private readonly workspaces = inject(WorkspaceService);

  private readonly state = signal<WorkState>(NO_WORK);
  readonly items = computed(() => this.state().items);
  readonly collections = computed(() => this.state().collections);
  readonly types = computed(() => this.state().types);
  readonly defaultType = computed(() => this.state().defaultType);
  readonly loaded = computed(() => this.state().loaded);

  /** What waits on the owner: the drawer's count and the Waiting tab's. */
  readonly waiting = computed(() => this.state().items.filter(waitsOnOwner));

  private readonly _revisions = signal<Revisions | null>(null);
  private readonly _files = signal<DraftFiles | null>(null);

  private readonly _error = signal<string | null>(null);
  /** The daemon's refusal of the last work command, in its words ("work.create: …"). */
  readonly error = this._error.asReadonly();

  constructor() {
    this.conn.onEvent((e) => {
      if (e.type === 'error' && e.text.startsWith('work.')) {
        this._error.set(e.text.replace(/^work\.[a-zA-Z]+: /, ''));
        return;
      }
      if (e.type === 'work.changed' && e.ws === this.workspaces.active()) {
        this.list();
        return;
      }
      const next = reduceWork(this.state(), e, this.workspaces.active());
      if (next !== this.state()) this.state.set(next);
      const revs = reduceRevisions(this._revisions(), e, this.workspaces.active());
      if (revs !== this._revisions()) this._revisions.set(revs);
      const files = reduceFiles(this._files(), e, this.workspaces.active());
      if (files !== this._files()) this._files.set(files);
    });
    effect(() => {
      const ws = this.workspaces.active();
      const up = this.conn.state() === 'connected';
      untracked(() => {
        if (this.state().ws !== ws) this.state.set({ ...NO_WORK, ws });
        if (up && ws) this.list();
      });
    });
  }

  /** The item with id, once listed. */
  item(id: string | null | undefined): WorkItem | undefined {
    return id ? this.state().items.find((i) => i.id === id) : undefined;
  }

  /** The type named, once listed: the registry every item is laid out and handled by. */
  type(name: string | undefined): WorkType | undefined {
    return this.state().types.find((t) => t.name === name);
  }

  /** The type an item is. */
  typeOf(item: WorkItem): WorkType | undefined {
    return this.type(item.type);
  }

  /** The collection with id. */
  collection(id: string | null | undefined): WorkCollection | undefined {
    return id ? this.state().collections.find((c) => c.id === id) : undefined;
  }

  clearError(): void {
    this._error.set(null);
  }

  list(): void {
    const ws = this.workspaces.active();
    if (ws && this.conn.connected()) this.conn.send({ cmd: 'work.list', ws });
  }

  get(id: string): void {
    const ws = this.workspaces.active();
    if (ws) this.conn.send({ cmd: 'work.get', ws, id });
  }

  create(item: Omit<WorkCreateCmd, 'cmd' | 'ws'>): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._error.set(null);
    this.conn.send({ cmd: 'work.create', ws, ...item });
  }

  /** Change an item. `ws` is the workspace it lives in, when the caller began in one and the active
      workspace may have changed since (an upload that outlasts a switch); the active one otherwise. */
  update(id: string, patch: Omit<WorkUpdateCmd, 'cmd' | 'ws' | 'id'>, ws = this.workspaces.active()): void {
    if (!ws) return;
    this._error.set(null);
    this.conn.send({ cmd: 'work.update', ws, id, ...patch });
  }

  /** Tick or untick a checklist entry: the item's data with that entry flipped, shown at once. */
  setData(id: string, data: { [key: string]: unknown }): void {
    this.state.update((s) => ({
      ...s,
      items: s.items.map((it) => (it.id === id ? { ...it, data } : it)),
    }));
    this.update(id, { data });
  }

  /** The files on an item, whole: what it holds after an attach or a removal. */
  setAttachments(id: string, attachments: WorkAttach[], ws?: string): void {
    this.update(id, { attachments }, ws ?? this.workspaces.active());
  }

  answer(id: string, action: 'approve' | 'approveEdited' | 'sendBack' | 'reject', extra: AnswerExtra = {}): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._error.set(null);
    this.conn.send({ cmd: 'work.answer', ws, id, action, ...extra });
  }

  /** A message in an item's mini-chat (to a waiting draft: a send-back with it as the instruction). */
  say(id: string, text: string, extra: SayExtra = {}): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._error.set(null);
    this.conn.send({
      cmd: 'work.say',
      ws,
      id,
      text: extra.audio ? '' : text,
      ...(extra.images?.length ? { images: extra.images.map((i) => i.ref) } : {}),
      ...(extra.audio ? { audio: { ref: extra.audio.ref, durationMs: extra.audio.durationMs } } : {}),
    });
  }

  /** The revisions of item id, newest first, once listed; null until they are. */
  revisions(id: string | null | undefined): WorkRevision[] | null {
    const r = this._revisions();
    return id && r && r.id === id && r.ws === this.workspaces.active() ? r.list : null;
  }

  /** Ask for an item's revisions; they arrive as `work.revisions`. */
  listRevisions(id: string): void {
    const ws = this.workspaces.active();
    if (ws && this.conn.connected()) this.conn.send({ cmd: 'work.revisions', ws, id });
  }

  /** What the files of draft id would be when sent, as last described; null until they are. */
  files(id: string | null | undefined): CallFile[] | null {
    const f = this._files();
    return id && f && f.id === id && f.ws === this.workspaces.active() ? f.files : null;
  }

  /** Ask what the files a waiting draft's call names (as its editor holds them now) would be when
      sent; the answer arrives as `work.files`. */
  describeFiles(id: string, files: WorkFileRef[]): void {
    const ws = this.workspaces.active();
    if (ws && this.conn.connected()) this.conn.send({ cmd: 'work.files', ws, id, files });
  }

  /** Put revision rev of an item back: its content becomes the newest revision. */
  restore(id: string, rev: number): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._error.set(null);
    this.conn.send({ cmd: 'work.restore', ws, id, rev });
  }

  /** A block's action: a checklist's ticked entries into the collection it names. */
  action(id: string, block: number): void {
    const ws = this.workspaces.active();
    if (ws) this.conn.send({ cmd: 'work.action', ws, id, block, action: 'addTo' });
  }

  createCollection(name: string, type?: string): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._error.set(null);
    this.conn.send({ cmd: 'work.collectionCreate', ws, name, ...(type ? { type } : {}) });
  }

  renameCollection(id: string, name: string): void {
    const ws = this.workspaces.active();
    if (ws) this.conn.send({ cmd: 'work.collectionUpdate', ws, id, name });
  }

  /** Show a collection as a list or as cards. */
  setView(id: string, view: 'list' | 'cards'): void {
    const ws = this.workspaces.active();
    if (ws) this.conn.send({ cmd: 'work.collectionUpdate', ws, id, view });
  }

  deleteCollection(id: string): void {
    const ws = this.workspaces.active();
    if (ws) this.conn.send({ cmd: 'work.collectionDelete', ws, id });
  }
}
