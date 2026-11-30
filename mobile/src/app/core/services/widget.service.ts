import { Injectable, computed, effect, inject, signal } from '@angular/core';
import { ConnectionService } from './connection.service';
import { WorkspaceService } from './workspace.service';
import type { Widget, WidgetPin, WidgetRequest, WidgetTemplate } from '../protocol/nocturn-protocol';

/** What a template's widget is made from: the plugin, the template and the parameters filled in. */
export interface WidgetFromTemplate {
  plugin: string;
  id: string;
  params?: Record<string, string>;
}

/** What using a control answered: the result as the daemon sent it (a drill-in's detail, an action
    key's answer), or the refusal's text. */
export type ControlAnswer = { ok: true; result: unknown } | { ok: false; error: string };

/** How long a control's answer is waited for before it counts as lost. */
const ANSWER_MS = 20_000;

/**
 * WidgetService mirrors the active workspace's widgets and watches and the templates its plugins offer
 * (ADR-38), the same state sync the rest of the control plane uses: `widget.list` on (re)connect and
 * on a workspace switch, then every `widget.update` the daemon broadcasts replaces the one it names.
 * Nothing here is optimistic: a choice made on a control comes back as the widget's next update.
 *
 * A widget's request (`widget.request`) is kept by name as the daemon last sent it, so a review sheet
 * opened from anywhere shows the same calls and accepts by the same hash.
 *
 * Home's arrangement (`home`: every widget in order with its size) is the daemon's, the same on
 * every device: `widget.list` carries it, `widget.layout` replaces it. An arrangement sent is shown
 * until the daemon answers it (as `widget.layout`, or a refusal that puts back what was there), so
 * Done does not flash the old order for a round trip.
 */
@Injectable({ providedIn: 'root' })
export class WidgetService {
  private readonly conn = inject(ConnectionService);
  private readonly workspaces = inject(WorkspaceService);

  private readonly _widgets = signal<Widget[]>([]);
  private readonly _templates = signal<WidgetTemplate[]>([]);
  private readonly _requests = signal<Record<string, WidgetRequest>>({});
  private readonly _home = signal<WidgetPin[]>([]);
  /** An arrangement sent and not yet answered. */
  private readonly _arranging = signal<WidgetPin[] | null>(null);
  private readonly _loaded = signal(false);

  /** The widgets and watches, in the daemon's order. */
  readonly all = this._widgets.asReadonly();
  /** The widgets alone: what the front panel draws. */
  readonly widgets = computed(() => this._widgets().filter((w) => w.kind === 'widget'));
  /** The watches whose request waits for the owner: nothing else would ever accept them, so the
      Inbox and the work item they follow show them to review. */
  readonly pendingWatches = computed(() => pendingWatches(this._widgets()));
  readonly templates = this._templates.asReadonly();
  readonly requests = this._requests.asReadonly();
  /** Home's widgets in order with their sizes, as the daemon has them (or as just sent). */
  readonly home = computed(() => this._arranging() ?? this._home());
  /** widget.list has answered since the last switch: an empty panel is then truly empty. */
  readonly loaded = this._loaded.asReadonly();

  /** The control uses in flight, by `<name>/<index>`, resolved by the matching widget.control. */
  private readonly waiting = new Map<string, (a: ControlAnswer) => void>();
  /** The widget.create in flight: its name, resolved by the widget.request that answers it. */
  private creating: { name: string; done: (r: WidgetRequest | null) => void } | null = null;

  constructor() {
    this.conn.onEvent((e) => {
      switch (e.type) {
        case 'widget.list':
          if (e.ws !== this.workspaces.active()) return;
          this._widgets.set(e.widgets ?? []);
          this._templates.set(e.templates ?? []);
          this._home.set(e.home ?? []);
          this._loaded.set(true);
          return;
        case 'widget.layout':
          if (e.ws !== this.workspaces.active()) return;
          this._home.set(e.home ?? []);
          this._arranging.set(null);
          return;
        case 'widget.update':
          if (e.ws !== this.workspaces.active()) return;
          this._widgets.update((ws) => upsert(ws, e.name, e.removed ? undefined : e.widget));
          return;
        case 'widget.request':
          if (e.ws !== this.workspaces.active()) return;
          this._requests.update((r) => ({ ...r, [e.request.name]: e.request }));
          if (this.creating?.name === e.request.name) {
            this.creating.done(e.request);
            this.creating = null;
          }
          return;
        case 'widget.control': {
          const key = `${e.name}/${e.index}`;
          this.waiting.get(key)?.({ ok: true, result: e.result });
          this.waiting.delete(key);
          return;
        }
        case 'error':
          // A refusal names its command; the oldest use in flight is the one it answers.
          if (e.text.startsWith('widget.control')) {
            const first = this.waiting.keys().next();
            if (!first.done) {
              this.waiting.get(first.value)?.({ ok: false, error: e.text });
              this.waiting.delete(first.value);
            }
          } else if (e.text.startsWith('widget.layout')) {
            this._arranging.set(null);
          } else if (e.text.startsWith('widget.create') && this.creating) {
            this.creating.done(null);
            this.creating = null;
          }
          return;
      }
    });

    // Clear first, so a switch never shows the previous workspace's widgets while the list is out.
    effect(() => {
      const ws = this.workspaces.active();
      const connected = this.conn.state() === 'connected';
      this._widgets.set([]);
      this._templates.set([]);
      this._requests.set({});
      this._home.set([]);
      this._arranging.set(null);
      this._loaded.set(false);
      if (connected && ws) this.list(ws);
    });
  }

  /** Ask for the widgets: listing is also a look, so paused widgets run again. */
  list(ws?: string): void {
    const target = ws ?? this.workspaces.active();
    if (target) this.conn.send({ cmd: 'widget.list', ws: target });
  }

  refresh(name: string): void {
    const ws = this.workspaces.active();
    if (ws) this.conn.send({ cmd: 'widget.refresh', ws, name });
  }

  remove(name: string): void {
    const ws = this.workspaces.active();
    if (ws) this.conn.send({ cmd: 'widget.delete', ws, name });
  }

  /** Ask for a widget's request again: the reply lands in `requests`. */
  request(name: string): void {
    const ws = this.workspaces.active();
    if (ws) this.conn.send({ cmd: 'widget.request', ws, name });
  }

  /** Accept a request exactly as it was shown: by its hash, each tool at the cell it proposes. */
  accept(name: string, hash: string): void {
    const ws = this.workspaces.active();
    if (ws) this.conn.send({ cmd: 'widget.accept', ws, name, hash });
  }

  /** Accept a plugin template's request exactly as it was shown, by its hash: once for every widget
      made from it (ADR-40). The daemon answers with the templates as they are now. */
  acceptTemplate(plugin: string, id: string, hash: string): void {
    const ws = this.workspaces.active();
    if (ws) this.conn.send({ cmd: 'widget.acceptTemplate', ws, plugin, id, hash });
  }

  /** Take a template's acceptance back: its widgets wait for one of their own again. */
  revokeTemplate(plugin: string, id: string): void {
    const ws = this.workspaces.active();
    if (ws) this.conn.send({ cmd: 'widget.revokeTemplate', ws, plugin, id });
  }

  /** Arrange Home: its widgets in this order, each at this size. Every device gets the daemon's
      answer; this one shows the arrangement meanwhile. */
  arrange(home: readonly WidgetPin[]): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this._arranging.set([...home]);
    this.conn.send({ cmd: 'widget.layout', ws, home: [...home] });
  }

  /** Make a widget from a plugin's template; resolves with its request (to review), or null when the
      daemon refused it (the refusal is told as a toast). */
  create(name: string, from: WidgetFromTemplate, title?: string): Promise<WidgetRequest | null> {
    const ws = this.workspaces.active();
    if (!ws) return Promise.resolve(null);
    this.creating?.done(null);
    return new Promise((done) => {
      this.creating = { name, done };
      this.conn.send({ cmd: 'widget.create', ws, name, from, ...(title ? { title } : {}) });
    });
  }

  /** Replace a widget's description (its title, its parameters); its request waits for the owner. */
  replace(spec: Record<string, unknown>): void {
    const ws = this.workspaces.active();
    if (ws) this.conn.send({ cmd: 'widget.set', ws, widget: spec });
  }

  /** Use control `index` of a widget with the input its kind takes; resolves with what it answered. */
  use(name: string, index: number, input?: Record<string, unknown>): Promise<ControlAnswer> {
    const ws = this.workspaces.active();
    if (!ws) return Promise.resolve({ ok: false, error: 'No workspace.' });
    const key = `${name}/${index}`;
    this.waiting.get(key)?.({ ok: false, error: 'Superseded.' });
    return new Promise((done) => {
      this.waiting.set(key, done);
      setTimeout(() => {
        if (this.waiting.get(key) === done) {
          this.waiting.delete(key);
          done({ ok: false, error: 'No answer from the server.' });
        }
      }, ANSWER_MS);
      this.conn.send({ cmd: 'widget.control', ws, name, index, ...(input ? { input } : {}) });
    });
  }
}

/** The watches of a list whose request waits for the owner, in the list's order. */
export function pendingWatches(list: readonly Widget[]): Widget[] {
  return list.filter((w) => w.kind === 'watch' && w.status === 'pending');
}

/** The list with the named widget replaced, added at the end, or (no widget) removed. */
export function upsert(list: readonly Widget[], name: string, w: Widget | undefined): Widget[] {
  const i = list.findIndex((x) => x.name === name);
  if (!w) return i < 0 ? [...list] : list.filter((x) => x.name !== name);
  if (i < 0) return [...list, w];
  const out = [...list];
  out[i] = w;
  return out;
}
