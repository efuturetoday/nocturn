import { describe, expect, it } from 'vitest';
import type {
  ClientCommand,
  ServerEvent,
  WorkFileRef,
  WorkFiles,
  WorkItem,
  WorkList,
  WorkRevisions,
} from '../../protocol/nocturn-protocol';
import { DemoDaemon, type DemoHost } from '../demo-daemon';
import { DEMO_TYPES, DEMO_WORK, shorten } from './work';

const WS = 'main';

class Host implements DemoHost {
  readonly events: ServerEvent[] = [];
  private queue: { at: number; fn: () => void }[] = [];
  private clock = Date.UTC(2026, 10, 29, 9, 0);
  now() {
    return this.clock;
  }
  emit(e: ServerEvent) {
    this.events.push(e);
  }
  schedule(ms: number, fn: () => void) {
    this.queue.push({ at: this.clock + ms, fn });
  }
  drain() {
    for (let n = 0; n < 10_000 && this.queue.length; n++) {
      this.queue.sort((a, b) => a.at - b.at);
      const next = this.queue.shift()!;
      this.clock = next.at;
      next.fn();
    }
  }
}

function demo() {
  const host = new Host();
  const daemon = new DemoDaemon(host);
  const send = (cmd: ClientCommand) => {
    daemon.handle(cmd);
    host.drain();
  };
  const list = (): WorkList => {
    send({ cmd: 'work.list', ws: WS });
    return host.events.filter((e): e is WorkList => e.type === 'work.list').at(-1)!;
  };
  return { host, send, list };
}

describe('the demo’s work', () => {
  it('starts with drafts and a question waiting, a reminder due, recipes and a shopping list', () => {
    const { list } = demo();
    const l = list();
    const waiting = l.items.filter((i) => i.status === 'waiting');
    expect(waiting.map((i) => i.type).sort()).toEqual(['draft', 'draft', 'question']);
    expect(l.items.find((i) => i.id === DEMO_WORK.dentist)).toMatchObject({ popped: true, unread: true });
    expect(l.collections.map((c) => [c.name, c.view])).toEqual([
      ['Recipes', 'cards'],
      ['Shopping list', 'list'],
    ]);
    expect(l.types).toBe(DEMO_TYPES);
  });

  it('answers a sent-back draft with a new, shorter one that replaces it', () => {
    const { send, list, host } = demo();
    send({ cmd: 'work.say', ws: WS, id: DEMO_WORK.draftAlice, text: 'shorter, and say I am away on Friday' });
    const l = list();
    const old = l.items.find((i) => i.id === DEMO_WORK.draftAlice)!;
    expect(old.status).toBe('dropped');
    expect(old.call!.answer).toBe('sendBack');
    const fresh = l.items.find((i) => i.id === old.replacedBy)!;
    expect(fresh).toMatchObject({ type: 'draft', status: 'waiting', replaces: old.id });
    const body = (JSON.parse(fresh.call!.args) as { body: string }).body;
    expect(body.length).toBeLessThan((JSON.parse(old.call!.args) as { body: string }).body.length);
    expect(body).toMatch(/away/);
    // The run was told, in a message of its own, as the daemon resumes it.
    const snap = host.events.filter((e) => e.type === 'chat.activity' && e.chat.id === DEMO_WORK.run);
    expect(snap.length).toBeGreaterThan(0);
  });

  it('puts a recipe’s ticked ingredients on the shopping list, once', () => {
    const { send, list, host } = demo();
    const recipe = list().items.find((i) => i.id === DEMO_WORK.shakshuka)!;
    const ings = (recipe.data!['ingredients'] as { text: string }[]).map((e, i) => ({ ...e, done: i < 2 }));
    send({ cmd: 'work.update', ws: WS, id: recipe.id, data: { ...recipe.data, ingredients: ings } });
    const block = DEMO_TYPES.find((t) => t.name === 'recipe')!.layout.findIndex((b) => b.block === 'checklist');
    send({ cmd: 'work.action', ws: WS, id: recipe.id, block, action: 'addTo' });
    const acted = host.events.find((e) => e.type === 'work.acted')!;
    expect(acted.made.map((m: WorkItem) => m.title)).toEqual(['4 eggs', '1 can chopped tomatoes']);
    expect(acted.collection).toBe(DEMO_WORK.shopping);
    const after = list();
    const shopping = after.items
      .filter((i) => i.collection === DEMO_WORK.shopping && i.status === 'open')
      .map((i) => i.title);
    expect(shopping).toEqual(expect.arrayContaining(['4 eggs', '1 can chopped tomatoes', 'Olive oil']));
    const unticked = after.items.find((i) => i.id === recipe.id)!.data!['ingredients'] as { done: boolean }[];
    expect(unticked.every((e) => !e.done)).toBe(true);
  });

  it('keeps a revision of each change of what an item says, and restores one as the newest', () => {
    const { send, list, host } = demo();
    const revisions = () => {
      send({ cmd: 'work.revisions', ws: WS, id: DEMO_WORK.dentist });
      return host.events.filter((e): e is WorkRevisions => e.type === 'work.revisions').at(-1)!.revisions;
    };
    const was = list().items.find((i) => i.id === DEMO_WORK.dentist)!;
    send({ cmd: 'work.update', ws: WS, id: was.id, status: 'done' });
    expect(revisions().map((r) => r.rev)).toEqual([1]);
    send({ cmd: 'work.update', ws: WS, id: was.id, title: 'Dentist, moved' });
    const revs = revisions();
    expect(revs.map((r) => [r.rev, r.summary, !!r.current])).toEqual([
      [2, 'Title', true],
      [1, 'Made', false],
    ]);
    expect(revs[0].changes).toEqual([{ field: 'title', label: 'Title', old: was.title, new: 'Dentist, moved' }]);
    send({ cmd: 'work.restore', ws: WS, id: was.id, rev: 1 });
    const now = list().items.find((i) => i.id === was.id)!;
    expect(now).toMatchObject({ title: was.title, status: 'done' });
    expect(revisions()[0]).toMatchObject({ rev: 3, note: 'restored rev 1', current: true });
  });

  it('answers a question about a reminder in the item’s own conversation', () => {
    const { send, list, host } = demo();
    send({ cmd: 'work.say', ws: WS, id: DEMO_WORK.dentist, text: 'who was my dentist, what do I need to bring?' });
    const it = list().items.find((i) => i.id === DEMO_WORK.dentist)!;
    expect(it.chat?.id).toBeTruthy();
    const said = host.events
      .filter((e) => e.type === 'chat.token' && e.chatId === it.chat!.id)
      .map((e) => (e.type === 'chat.token' ? e.text : ''))
      .join('');
    expect(said).toMatch(/Dr\. Weber.*referral letter/);
  });

  it('lists what waits and what came due in the inbox', () => {
    const { send, host } = demo();
    send({ cmd: 'notification.list', ws: WS });
    const inbox = host.events.find((e) => e.type === 'notification.list')!;
    const kinds = inbox.items.map((i) => i.kind);
    expect(kinds.filter((k) => k === 'work')).toHaveLength(3);
    expect(inbox.items.find((i) => i.kind === 'remind')).toMatchObject({ detail: { itemId: DEMO_WORK.dentist } });
  });

  it('shortens a reply to its greeting, one line and its close', () => {
    expect(shorten('Hi A,\n\nlong\n\nmore\n\nBye', 'shorter')).toBe(
      'Hi A,\n\nthank you — Friday works, we will be there at seven and bring dessert.\n\nBye',
    );
  });

  it('names a PDF and a picture on Alice’s draft, and describes them as the daemon does', () => {
    const { send, list, host } = demo();
    const alice = list().items.find((i) => i.id === DEMO_WORK.draftAlice)!;
    const files = (JSON.parse(alice.call!.args) as { attachments: WorkFileRef[] }).attachments;
    expect(files).toHaveLength(2);
    send({ cmd: 'work.files', ws: WS, id: alice.id, files });
    const got = host.events.filter((e): e is WorkFiles => e.type === 'work.files').at(-1)!;
    expect(got.files.map((f) => [f.name, f.mime])).toEqual([
      ['lemon-tart.pdf', 'application/pdf'],
      ['lemon-tart.jpg', 'image/jpeg'],
    ]);
    expect(got.files[1].preview).toBeTruthy();
    // A file the workspace does not hold says so; an answered item has no files to describe.
    send({ cmd: 'work.files', ws: WS, id: alice.id, files: [{ path: 'nowhere.pdf' }] });
    expect(host.events.filter((e): e is WorkFiles => e.type === 'work.files').at(-1)!.files[0].problem).toBe(
      'not found',
    );
    send({ cmd: 'work.files', ws: WS, id: DEMO_WORK.dentist, files });
    expect(host.events.at(-1)).toMatchObject({ type: 'error' });
  });
});
