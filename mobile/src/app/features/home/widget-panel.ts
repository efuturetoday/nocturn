import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  afterNextRender,
  Injector,
  computed,
  inject,
  signal,
} from '@angular/core';
import { CdkDrag, CdkDragHandle, CdkDropList, type CdkDragDrop } from '@angular/cdk/drag-drop';
import { ActionSheetController, AlertController, IonModal } from '@ionic/angular/standalone';
import { LucideGripVertical } from '@lucide/angular';
import type { FormSchema, Widget, WidgetRequest, WidgetSize } from '../../core/protocol/nocturn-protocol';
import { ConnectionService } from '../../core/services/connection.service';
import { WidgetService } from '../../core/services/widget.service';
import { FormComponent, filledValues, formProblems } from '../../shared/form';
import {
  confirmDestructive,
  NButton,
  NRow,
  NSectionHead,
  NSelect,
  NSheet,
  sheetOptions,
  type Choice,
} from '../../shared/ui';
import { BlockComponent } from '../../shared/blocks/block';
import type { UseLiveControl } from '../../shared/blocks/live';
import { BLOCK_KINDS } from '../../shared/blocks/registry';
import { WidgetRequestSheet } from '../../shared/widgets';
import { AddWidget } from './add-widget';
import { Arrangement, pinsOf, placed, stepped, type Placed } from './arrange';
import { widgetCell, type WidgetCell } from './widget-block';

/** What the edit sheet is editing: the widget, its template's form (if it came from one) and what
    is filled in. */
interface Editing {
  widget: Widget;
  schema: FormSchema | null;
}

/** A widget as the panel draws it: its cell, where it stands and how its controls are used. */
type PanelCell = WidgetCell & { widget: Widget; size: WidgetSize; use: UseLiveControl };

/** What a size is called in the size choice. */
const SIZE_WORDS: Readonly<Record<WidgetSize, string>> = { small: 'Small', wide: 'Wide', tall: 'Tall' };

/**
 * The front panel of the start page: the workspace's widgets, each a live block drawn by the one block
 * shell in compact mode (`app-block chrome="compact"`, its frame and state from `widgetCell`) on the
 * page itself, in the order and at the size Home's arrangement gives them (the daemon's, the same on
 * every device: `WidgetService.home`): two small ones to a line, a wide or tall one across it. It is
 * opaque: the page's field never shows behind a widget (the panel stands in the start page's opaque
 * block). Updates arrive as `widget.update` and replace the cell they name.
 *
 * Its menus are here: a long press, or `…`, offers Arrange, Move up and Move down, Refresh, Review
 * what it calls, Edit and Remove. "New widget" lists the plugins' templates. A widget whose request
 * waits shows REVIEW, which opens the request sheet; so does adding one.
 *
 * Arranging (ARRANGE in the head, or the menu) turns each widget into a slot with a drag handle, a
 * choice of the sizes its kind allows and REMOVE; the widget itself is inert meanwhile (no controls,
 * no menu). A slot is dragged by its handle, with a finger or a mouse, across the two columns
 * (`@angular/cdk/drag-drop`, mixed orientation: the slots wrap as the lines do); a keyboard moves it
 * with the arrow keys on the handle. Nothing is sent until DONE, which sends the arrangement once, if
 * it changed (`Arrangement`).
 */
@Component({
  selector: 'app-widget-panel',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonModal,
    CdkDropList,
    CdkDrag,
    CdkDragHandle,
    LucideGripVertical,
    NSectionHead,
    NRow,
    NSelect,
    NSheet,
    NButton,
    BlockComponent,
    WidgetRequestSheet,
    AddWidget,
    FormComponent,
  ],
  template: `
    @if (shown()) {
      <section class="front" aria-label="Front panel" [class.arranging]="!!arrangement()">
        <n-section-head label="Front panel" [link]="headLink()" (follow)="followHead()" />
        @if (arrangement(); as a) {
          <p class="arrange-note" id="arrange-keys">
            Drag a widget by its handle, or move it with the arrow keys there. Done keeps it.
          </p>
          <div
            class="slots"
            cdkDropList
            cdkDropListOrientation="mixed"
            (cdkDropListDropped)="dropped(a, $event)"
          >
            @for (s of slots(); track s.cell.widget.name) {
              <div class="slot" cdkDrag cdkDragPreviewContainer="parent" [class.span]="s.span" [cdkDragData]="s.cell.widget.name">
                <div class="slot-bar">
                  <button
                    type="button"
                    class="grip"
                    cdkDragHandle
                    [attr.data-grip]="s.cell.widget.name"
                    [attr.aria-label]="'Move ' + s.cell.widget.title"
                    aria-describedby="arrange-keys"
                    (keydown)="stepKey(a, s.cell.widget, $event)"
                  >
                    <svg lucideGripVertical [size]="18" aria-hidden="true" />
                  </button>
                  <span class="slot-place">{{ s.place }}</span>
                  <button type="button" class="slot-remove" [disabled]="!online()" (click)="removeArranging(a, s.cell.widget)">
                    Remove
                  </button>
                </div>
                <app-block inert chrome="compact" [block]="s.cell.block" [live]="s.cell.live" [size]="s.cell.size" />
                @if (sizeChoices(s.cell.widget); as choices) {
                  @if (choices.length > 1) {
                    <n-select
                      class="slot-size"
                      size="sm"
                      [label]="'Size of ' + s.cell.widget.title"
                      [options]="choices"
                      [value]="s.cell.size"
                      (valueChange)="resize(a, s.cell.widget.name, $event)"
                    />
                  }
                }
              </div>
            }
          </div>
          <p class="said" aria-live="polite">{{ said() }}</p>
        } @else if (widgets.widgets().length) {
          <div class="grid">
            @for (row of rows(); track row[0].name) {
              <div class="row" [class.halves]="row[0].size === 'small'">
                @for (c of row; track c.name) {
                  <app-block
                    chrome="compact"
                    [block]="c.block"
                    [live]="c.live"
                    [size]="c.size"
                    [use]="c.use"
                    [offline]="!online()"
                    (more)="menu(c.widget)"
                    (review)="review(c.name)"
                  />
                }
              </div>
            }
          </div>
          @if (widgets.templates().length) {
            <n-row action name="New widget" [sub]="templateWords()" interactive (click)="adding.set(true)" />
          }
        } @else {
          <n-row action name="New widget" [sub]="templateWords()" interactive (click)="adding.set(true)" />
        }
      </section>
    }

    <ion-modal
      [isOpen]="adding()"
      [handle]="false"
      [breakpoints]="sheet.breakpoints"
      [initialBreakpoint]="sheet.initialBreakpoint"
      [cssClass]="sheet.cssClass"
      (didDismiss)="adding.set(false)"
    >
      <ng-template>
        <app-add-widget
          [templates]="widgets.templates()"
          [taken]="names()"
          [offline]="!online()"
          (done)="added($event)"
        />
      </ng-template>
    </ion-modal>

    <ion-modal
      [isOpen]="!!reviewing()"
      [handle]="false"
      [breakpoints]="sheet.breakpoints"
      [initialBreakpoint]="sheet.initialBreakpoint"
      [cssClass]="sheet.cssClass"
      (didDismiss)="reviewing.set(null)"
    >
      <ng-template>
        @if (request(); as r) {
          <app-widget-request-sheet
            [request]="r"
            [title]="titleOf(r.name)"
            [offline]="!online()"
            (accept)="accept(r.name, $event)"
            (later)="reviewing.set(null)"
          />
        }
      </ng-template>
    </ion-modal>

    <ion-modal
      [isOpen]="!!editing()"
      [handle]="false"
      [breakpoints]="sheet.breakpoints"
      [initialBreakpoint]="sheet.initialBreakpoint"
      [cssClass]="sheet.cssClass"
      (didDismiss)="editing.set(null)"
    >
      <ng-template>
        @if (editing(); as e) {
          <n-sheet label="Edit" [ident]="e.widget.name" [heading]="e.widget.title" dismissLabel="Close" (dismiss)="editing.set(null)">
            <div class="field">
              <label class="label" for="edit-title">Title</label>
              <input
                id="edit-title"
                type="text"
                maxlength="80"
                autocomplete="off"
                [value]="editTitle()"
                (input)="editTitle.set($any($event.target).value)"
              />
            </div>
            @if (e.schema) {
              <app-form [schema]="e.schema" [(values)]="editValues" [showProblems]="editTried()" />
            }
            <div foot>
              <button n-button kind="primary" block type="button" [disabled]="!online()" (click)="save(e)">
                Save and review
              </button>
              <p class="hint">A changed widget waits for you to accept what it calls again.</p>
            </div>
          </n-sheet>
        }
      </ng-template>
    </ion-modal>
  `,
  styleUrl: './widget-panel.scss',
})
export class WidgetPanel {
  protected readonly widgets = inject(WidgetService);
  private readonly conn = inject(ConnectionService);
  private readonly sheets = inject(ActionSheetController);
  private readonly alerts = inject(AlertController);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);

  protected readonly sheet = sheetOptions();
  protected readonly online = this.conn.connected;

  protected readonly adding = signal(false);
  protected readonly reviewing = signal<string | null>(null);
  protected readonly editing = signal<Editing | null>(null);
  protected readonly editTitle = signal('');
  protected readonly editValues = signal<Record<string, string>>({});
  protected readonly editTried = signal(false);

  /** Home being arranged, until Done; null while it is not. */
  protected readonly arrangement = signal<Arrangement | null>(null);
  /** What a screen reader is told after a move. */
  protected readonly said = signal('');

  /** The panel shows once there is a widget, or a template to make one from. */
  protected readonly shown = computed(() => this.widgets.widgets().length > 0 || this.widgets.templates().length > 0);
  /** The widgets where Home has them, as cells. */
  private readonly cells = computed(() =>
    placed(this.widgets.widgets(), this.widgets.home()).map((p) => this.cellOf(p)),
  );
  /** The widgets in lines: small ones two to a line (one alone keeps its half), a wide or tall one
      across the line. A widget's width is its own size and nothing else, so arranging shows exactly
      what Home will. */
  protected readonly rows = computed(() => panelRows(this.cells(), (c) => c.size));
  /** While arranging: the slots in the arrangement's order, each as wide as its size (a small one
      half a line, wherever it is dragged, as it will stand), and its place in words. */
  protected readonly slots = computed(() => {
    const a = this.arrangement();
    if (!a) return [];
    const cells = placed(this.widgets.widgets(), a.pins()).map((p) => this.cellOf(p));
    const total = cells.length;
    let at = 0;
    return panelRows(cells, (c) => c.size).flatMap((row) =>
      row.map((cell) => ({ cell, span: cell.size !== 'small', place: `${++at} of ${total}` })),
    );
  });
  /** The head's link: DONE while arranging, ARRANGE once there is a widget, else NEW WIDGET. */
  protected readonly headLink = computed(() => {
    if (this.arrangement()) return 'Done';
    if (this.widgets.widgets().length) return 'Arrange';
    return this.widgets.templates().length ? 'New widget' : undefined;
  });
  protected readonly names = computed(() => this.widgets.all().map((w) => w.name));
  protected readonly templateWords = computed(() => {
    const t = this.widgets.templates();
    const titles = [...new Set(t.map((x) => x.title))].slice(0, 3).join(', ');
    return t.length > 3 ? `${titles} and ${t.length - 3} more` : titles;
  });
  protected readonly request = computed<WidgetRequest | null>(() => {
    const n = this.reviewing();
    return n ? (this.widgets.requests()[n] ?? null) : null;
  });

  constructor() {
    // Leaving Home while arranging keeps what was arranged, as Done would.
    inject(DestroyRef).onDestroy(() => this.arrangement()?.done());
  }

  /** A widget as a cell: its block and state, its size, and its controls used through
      `widget.control`. */
  private cellOf({ widget: w, size }: Placed): PanelCell {
    return { ...widgetCell(w), widget: w, size, use: (index, input) => this.widgets.use(w.name, index, input) };
  }

  protected followHead(): void {
    const link = this.headLink();
    if (link === 'Done') this.finishArranging();
    else if (link === 'Arrange') this.startArranging();
    else this.adding.set(true);
  }

  /** Start arranging Home as it stands now. */
  protected startArranging(): void {
    this.said.set('');
    this.arrangement.set(
      new Arrangement(pinsOf(placed(this.widgets.widgets(), this.widgets.home())), (home) =>
        this.widgets.arrange(home),
      ),
    );
  }

  /** Done: the arrangement is sent once, if it changed. */
  protected finishArranging(): void {
    this.arrangement()?.done();
    this.arrangement.set(null);
  }

  /** The sizes a widget's kind allows, as the size choice offers them. */
  protected sizeChoices(w: Widget): Choice<WidgetSize>[] {
    return (BLOCK_KINDS[w.view ?? '']?.sizes ?? []).map((value) => ({ value, label: SIZE_WORDS[value] }));
  }

  protected resize(a: Arrangement, name: string, size: string | null): void {
    if (size === 'small' || size === 'wide' || size === 'tall') a.resize(name, size);
  }

  /** A slot was dropped: it stands where it was let go. */
  protected dropped(a: Arrangement, e: CdkDragDrop<unknown>): void {
    // The drop counts slots; the arrangement may hold fewer (a widget made elsewhere meanwhile), so
    // the move goes by the names of the slot taken and the slot it was let go on.
    const slots = this.slots();
    const moved = slots[e.previousIndex]?.cell.widget;
    const onto = slots[e.currentIndex]?.cell.widget;
    if (!moved || !onto || moved === onto) return;
    const index = (w: Widget): number => a.pins().findIndex((p) => p.name === w.name);
    a.move(index(moved), index(onto));
    this.tellPlace(a, moved);
  }

  /** The arrow keys on a slot's handle move it one place earlier or later; focus stays on it. */
  protected stepKey(a: Arrangement, w: Widget, e: KeyboardEvent): void {
    const by =
      e.key === 'ArrowUp' || e.key === 'ArrowLeft' ? -1 : e.key === 'ArrowDown' || e.key === 'ArrowRight' ? 1 : 0;
    if (!by) return;
    e.preventDefault();
    if (a.step(w.name, by) < 0) return;
    this.tellPlace(a, w);
    afterNextRender(() => this.host.querySelector<HTMLElement>(`[data-grip="${CSS.escape(w.name)}"]`)?.focus(), {
      injector: this.injector,
    });
  }

  private tellPlace(a: Arrangement, w: Widget): void {
    const at = a.pins().findIndex((p) => p.name === w.name);
    this.said.set(`${w.title}: place ${at + 1} of ${a.pins().length}.`);
  }

  /** Move a widget one place from its menu (Move up, Move down): sent at once, as it is not
      arranging. */
  private moveNow(w: Widget, by: -1 | 1): void {
    const next = stepped(pinsOf(placed(this.widgets.widgets(), this.widgets.home())), w.name, by);
    if (next) this.widgets.arrange(next);
  }

  /** Remove a widget while arranging: asked as from the menu; it leaves the arrangement. */
  protected async removeArranging(a: Arrangement, w: Widget): Promise<void> {
    if (await this.remove(w)) a.forget(w.name);
  }

  protected titleOf(name: string): string {
    return this.widgets.all().find((w) => w.name === name)?.title ?? name;
  }

  /** Open a widget's request; the daemon sends it as it is now. */
  protected review(name: string): void {
    this.widgets.request(name);
    this.reviewing.set(name);
  }

  protected added(req: WidgetRequest | null): void {
    this.adding.set(false);
    if (req) setTimeout(() => this.reviewing.set(req.name), 250); // after the first sheet has gone
  }

  protected accept(name: string, hash: string): void {
    this.widgets.accept(name, hash);
    this.reviewing.set(null);
  }

  /** A widget's menu: arrange Home, move it a place, refresh it, review what it calls, edit it,
      remove it. */
  protected async menu(w: Widget): Promise<void> {
    const order = placed(this.widgets.widgets(), this.widgets.home());
    const at = order.findIndex((p) => p.widget.name === w.name);
    const sheet = await this.sheets.create({
      cssClass: 'n-overlay',
      header: w.title,
      buttons: [
        { text: 'Arrange', handler: () => this.startArranging() },
        ...(at > 0 ? [{ text: 'Move up', handler: () => this.moveNow(w, -1) }] : []),
        ...(at >= 0 && at < order.length - 1 ? [{ text: 'Move down', handler: () => this.moveNow(w, 1) }] : []),
        { text: 'Refresh now', handler: () => this.widgets.refresh(w.name) },
        { text: 'Review what it calls', handler: () => this.review(w.name) },
        { text: 'Edit', handler: () => this.edit(w) },
        { text: 'Remove', role: 'destructive', handler: () => void this.remove(w) },
        { text: 'Cancel', role: 'cancel' },
      ],
    });
    await sheet.present();
  }

  private edit(w: Widget): void {
    const [plugin, id] = (w.template ?? '').split('/');
    const schema = this.widgets.templates().find((t) => t.plugin === plugin && t.id === id)?.params ?? null;
    const params = (w.spec['params'] ?? {}) as Record<string, string>;
    const values: Record<string, string> = {};
    for (const name of Object.keys(schema?.properties ?? {}))
      if (params[name] !== undefined) values[name] = params[name];
    this.editTitle.set(w.title);
    this.editValues.set(values);
    this.editTried.set(false);
    this.editing.set({ widget: w, schema });
  }

  protected save(e: Editing): void {
    this.editTried.set(true);
    if (Object.keys(formProblems(e.schema, this.editValues())).length) return;
    const spec: Record<string, unknown> = { ...e.widget.spec };
    const params = { ...((spec['params'] ?? {}) as Record<string, string>), ...filledValues(this.editValues()) };
    spec['params'] = params;
    spec['title'] = this.editTitle().trim() || e.widget.title;
    delete spec['template'];
    this.widgets.replace(spec);
    this.editing.set(null);
    setTimeout(() => this.reviewing.set(e.widget.name), 250);
  }

  private async remove(w: Widget): Promise<boolean> {
    const yes = await confirmDestructive(this.alerts, {
      header: `Remove ${w.title}?`,
      message: 'It stops refreshing and what it was allowed to call is dropped with it.',
      confirm: 'Remove',
    });
    if (yes) this.widgets.remove(w.name);
    return yes;
  }
}

/** Cells laid out in lines: two small ones in order side by side, a wide or tall one alone, and a
    small one whose neighbour is not small (or missing) alone across the line. */
export function panelRows<T>(ws: readonly T[], size: (w: T) => WidgetSize): T[][] {
  const rows: T[][] = [];
  const small = (w: T | undefined): boolean => !!w && size(w) === 'small';
  for (let i = 0; i < ws.length; i++) {
    const w = ws[i];
    const next = ws[i + 1];
    if (small(w) && small(next)) {
      rows.push([w, next]);
      i++;
    } else {
      rows.push([w]);
    }
  }
  return rows;
}
