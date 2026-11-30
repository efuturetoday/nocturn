import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  booleanAttribute,
  computed,
  effect,
  inject,
  input,
  linkedSignal,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { NgComponentOutlet, NgTemplateOutlet } from '@angular/common';
import { ActionSheetController, IonContent, IonModal } from '@ionic/angular/standalone';
import type { Ambient, Block, WidgetSize } from '../../core/protocol/nocturn-protocol';
import { ThemeService } from '../../core/theme/theme.service';
import { NLed, NSheet, sheetOptions } from '../ui';
import { AmbientView, BlockAmbience } from './ambient';
import { ambienceOf } from './ambiences';
import { BLOCK_ASK, askToChange } from './ask';
import { BlockControls, type LiveDetail } from './controls';
import type { LiveBlock, UseLiveControl } from './live';
import { BlockProblem } from './problem';
import { readModel } from './model';
import { BLOCK_KINDS, sizeOf } from './registry';
import type { BlockRenderer, SaveOption } from './renderer';
import { copyText, sourceText } from './save';

/** How long a finger is held on a bare block before it opens full screen, or on a panel's cell before
    its menu is asked for. */
const HOLD_MS = 520;
/** How far a held finger may move and still be held. */
const HOLD_SLOP = 8;

/**
 * A block a call showed (ADR-33), in a bordered box in the answer's column: its title on a line of
 * its own, then a cap line naming its kind, with SOURCE (what the model wrote, as text), MORE (asking
 * for a change, what its renderer can save it as, copying its source) and FULL (the whole screen). What draws it is its kind's
 * renderer from `BLOCK_KINDS`, handed the body, a name and whether it is full screen, and nothing
 * else; this shell knows no kind. Every block is untrusted model output, and nothing in one opens on
 * its own.
 *
 * A block with versions (`versions`, from `blockVersions`) is one box where the newest stands, with a
 * quiet `V2 OF 2 ‹ ›` under it to look at the earlier ones; an earlier version, where the transcript
 * has it, is one line that takes the reader to that box.
 *
 * The same shell draws a block in every place (ADR-40), by `chrome`: `full` is the box above; `none`
 * the drawing alone; `compact` a cell of a panel (Home's front panel), on the page itself with no box:
 * a cap line with its title and a `…` key, the drawing small at the cell's `size`, and for a live block (`live`) its state
 * as an LED and a word (the time of its last frame, REVIEW, FAILED, PAUSED), a line when the state
 * needs saying, and its controls in a row under the drawing (`app-block-controls`). A tap on a live
 * cell's drawing uses its drill-in, whose detail opens in a sheet as a block of its own, unless the
 * drawing reads the pointer itself (a chart, `BlockKind.pointer`), which keeps the drill-in as its key;
 * a long press, or `…`, asks for the cell's menu, which whoever shows it owns (`more`). A press that
 * moves (a finger scrubbing a chart) is no long press. A failure is an LED and one
 * line, and the last frame stays drawn under it, quieter: a panel is read at a glance.
 */
@Component({
  selector: 'app-block',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NgTemplateOutlet,
    NgComponentOutlet,
    IonModal,
    IonContent,
    NLed,
    NSheet,
    BlockProblem,
    BlockControls,
    AmbientView,
  ],
  providers: [BlockAmbience],
  host: {
    '[attr.data-kind]': 'shown().kind',
    '[attr.data-block-id]': 'block().id',
    '[class.replaced]': '!!replacedBy()',
    '[class.bare]': "chrome() === 'none'",
    '[class.compact]': "chrome() === 'compact'",
    '[attr.data-size]': "chrome() === 'compact' ? cellSize() : null",
    '[class.stale]': '!!live()?.stale',
    '(pointerdown)': 'cellPressStart($event)',
    '(pointermove)': 'pressMove($event)',
    '(pointerup)': 'cellPressEnd()',
    '(pointerleave)': 'cellPressEnd()',
    '(pointercancel)': 'cellPressEnd()',
    '(contextmenu)': 'cellMenu($event)',
  },
  template: `
    @if (chrome() === 'none') {
      <div
        class="bare"
        (pointerdown)="holdStart($event)"
        (pointerup)="holdEnd()"
        (pointerleave)="holdEnd()"
        (pointercancel)="holdEnd()"
        (contextmenu)="holdNow($event)"
      >
        <ng-container [ngTemplateOutlet]="backdrop" />
        <div class="drawn">
          <ng-container [ngTemplateOutlet]="content" [ngTemplateOutletContext]="{ full: false }" />
        </div>
      </div>
      <ng-container [ngTemplateOutlet]="fullScreen" />
    } @else if (chrome() === 'compact') {
      <ng-container [ngTemplateOutlet]="cell" />
    } @else if (replacedBy(); as latest) {
      <button type="button" class="replaced-line" (click)="goTo(latest)">
        <span class="kind">{{ kindLabel() }}</span>
        @if (block().title) {
          <span class="title">{{ block().title }}</span>
        }
        <span class="go">Replaced by v{{ versions().length }} below</span>
      </button>
    } @else {
      <ng-container [ngTemplateOutlet]="box" />
    }

    <ng-template #head let-full="full">
      <div class="head">
        @if (shown().title) {
          <span class="title">{{ shown().title }}</span>
        }
        <div class="bar">
          <span class="kind">{{ kindLabel() }}</span>
          <span class="keys">
            <button
              type="button"
              class="key"
              [class.on]="source()"
              [attr.aria-pressed]="source()"
              (click)="source.set(!source())"
            >
              Source
            </button>
            <button type="button" class="key" (click)="menu()">More</button>
            @if (full) {
              <button type="button" class="key" (click)="fullOpen.set(false)">Close</button>
            } @else if (kind()?.full ?? true) {
              <button type="button" class="key" (click)="fullOpen.set(true)">Full</button>
            }
          </span>
        </div>
      </div>
    </ng-template>

    <ng-template #content let-full="full" let-compact="compact">
      @if (source()) {
        <pre class="source" [class.full]="full" tabindex="0" aria-label="Source">{{ sourceText() }}</pre>
      } @else if (kind(); as k) {
        <!-- Drawn anew when the page's colours change: a renderer draws in the colours it read. -->
        @for (look of [palette()]; track look) {
          <ng-container
            [ngComponentOutlet]="k.renderer"
            [ngComponentOutletInputs]="{ body: shown().body, label: name(), full: full, compact: compact ? cellSize() : null }"
          />
        }
      } @else {
        <app-block-problem text="This app cannot draw a block of this kind yet." />
      }
    </ng-template>

    <ng-template #switcher>
      @if (versions().length > 1) {
        <div class="versions">
          <span class="count">v{{ selected() + 1 }} of {{ versions().length }}</span>
          <button
            type="button"
            class="key step"
            aria-label="Earlier version"
            [disabled]="selected() === 0"
            (click)="step(-1)"
          >
            ‹
          </button>
          <button
            type="button"
            class="key step"
            aria-label="Later version"
            [disabled]="selected() === versions().length - 1"
            (click)="step(1)"
          >
            ›
          </button>
        </div>
      }
    </ng-template>

    <ng-template #box>
      <ng-container [ngTemplateOutlet]="head" [ngTemplateOutletContext]="{ full: false }" />
      <div class="body">
        <ng-container [ngTemplateOutlet]="backdrop" />
        <div class="drawn">
          <ng-container [ngTemplateOutlet]="content" [ngTemplateOutletContext]="{ full: false }" />
        </div>
      </div>
      <ng-container [ngTemplateOutlet]="switcher" />
      <ng-container [ngTemplateOutlet]="fullScreen" />
    </ng-template>

    <ng-template #backdrop>
      @if (ambient(); as a) {
        <app-ambient [name]="a" [cue]="shown().body" [replays]="ambience.replays()" />
      }
    </ng-template>

    <ng-template #cell>
      <ng-container [ngTemplateOutlet]="backdrop" />
      <div class="cell-head">
        @if (live(); as l) {
          <n-led [state]="l.state.state" [hollow]="l.state.hollow" />
        }
        <span class="cell-title">{{ cellTitle() }}</span>
        @if (live(); as l) {
          @if (l.waiting) {
            <button type="button" class="cell-review" (click)="review.emit()">Review</button>
          } @else if (l.stale || cellSize() !== 'small') {
            <span class="cell-word">{{ l.state.word }}</span>
          }
        }
        @if (!preview()) {
          <button type="button" class="cell-more" [attr.aria-label]="'More for ' + cellTitle()" (click)="more.emit()">
            …
          </button>
        }
      </div>
      @if (live()?.state?.line; as line) {
        <p class="cell-line">{{ line }}</p>
      }
      <div
        class="cell-view"
        [class.tappable]="tappable()"
        [attr.role]="tappable() ? 'button' : null"
        [attr.tabindex]="tappable() ? 0 : null"
        (click)="openOnTap()"
        (keydown.enter)="openOnTap()"
      >
        @if (live() && !shown().body) {
          <p class="quiet">Nothing to show yet.</p>
        } @else {
          <div
            (pointerdown)="holdStart($event)"
            (pointerup)="holdEnd()"
            (pointerleave)="holdEnd()"
            (pointercancel)="holdEnd()"
            (contextmenu)="holdNow($event)"
          >
            <ng-container
              [ngTemplateOutlet]="content"
              [ngTemplateOutletContext]="{ full: false, compact: true }"
            />
          </div>
        }
      </div>
      @if (live(); as l) {
        @if (use(); as u) {
          <app-block-controls
            [controls]="l.controls"
            [use]="u"
            [offline]="offline()"
            [title]="cellTitle()"
            (detail)="detail.set($event)"
          />
        }
      }
      <ng-container [ngTemplateOutlet]="fullScreen" />
      <ion-modal
        [isOpen]="!!detail()"
        [handle]="false"
        [breakpoints]="sheet.breakpoints"
        [initialBreakpoint]="sheet.initialBreakpoint"
        [cssClass]="sheet.cssClass"
        (didDismiss)="detail.set(null)"
      >
        <ng-template>
          @if (detail(); as d) {
            <n-sheet [label]="cellTitle()" [heading]="d.label" dismissLabel="Close" (dismiss)="detail.set(null)">
              <div class="cell-detail">
                <app-block [block]="d.block" chrome="none" />
              </div>
            </n-sheet>
          }
        </ng-template>
      </ion-modal>
    </ng-template>

    <ng-template #fullScreen>
      <ion-modal class="n-block-full" [isOpen]="fullOpen()" (didDismiss)="fullOpen.set(false)">
        <ng-template>
          <div class="full-head">
            <ng-container [ngTemplateOutlet]="head" [ngTemplateOutletContext]="{ full: true }" />
          </div>
          <ion-content class="full-body">
            <div class="full-pad">
              <ng-container [ngTemplateOutlet]="content" [ngTemplateOutletContext]="{ full: true }" />
              <ng-container [ngTemplateOutlet]="switcher" />
            </div>
          </ion-content>
        </ng-template>
      </ion-modal>
    </ng-template>
  `,
  styleUrls: ['./block.scss', './cell.scss'],
})
export class BlockComponent {
  readonly block = input.required<Block>();
  /** The versions this block is one of, oldest first (`versionsOf`); none for a block that has none. */
  readonly versions = input<readonly Block[]>([]);
  /**
   * `full`: the box with its cap line. `none`: the drawing alone (and what a tap on it reads out),
   * for a block inside something that has its own chrome, a detail sheet; holding a finger on a kind
   * worth the whole screen opens it there, with the cap line. `compact`: a cell of a panel, drawn
   * small, with a live block's state and controls.
   */
  readonly chrome = input<'full' | 'none' | 'compact'>('full');
  /** What a live block adds: its state and controls (`live.ts`). None for a fixed block. */
  readonly live = input<LiveBlock | null>(null);
  /** How a live block's control is used where it is shown; without it, no controls are drawn. */
  readonly use = input<UseLiveControl | null>(null);
  /** The daemon cannot be reached: a live block's controls are disabled. */
  readonly offline = input(false, { transform: booleanAttribute });
  /** A cell's size in its panel (`compact`): one of its kind's `sizes`; left out, or one the kind does
      not allow, the kind's default. Its renderer is told it (`BlockRenderer.compact`). */
  readonly size = input<WidgetSize | null>(null);
  /** A cell drawn as a picture of what it would show (the Library's previews): no menu (`…`, a long
      press), since nothing can be done to it. Its drawing is made inert by whoever shows it. */
  readonly preview = input(false, { transform: booleanAttribute });

  /** A cell's menu is asked for (a long press, or the `…` key); whoever shows the cell owns it. */
  readonly more = output<void>();
  /** A live block's request waits, and the owner wants to review it. */
  readonly review = output<void>();

  protected readonly source = signal(false);
  protected readonly fullOpen = signal(false);
  /** The detail a live block's drill-in answered, shown in a sheet. */
  protected readonly detail = signal<LiveDetail | null>(null);
  protected readonly sheet = sheetOptions();

  /** Which version the box shows: the newest, until the reader steps back; a new version shows. */
  protected readonly selected = linkedSignal(() => Math.max(0, this.versions().length - 1));
  /** The newest version, when this block is an earlier one: then it is a line pointing there. */
  protected readonly replacedBy = computed(() => {
    const latest = this.versions().at(-1);
    return latest && latest !== this.block() && latest.id !== this.block().id ? latest : null;
  });
  /** What the box draws: the version chosen, else the block itself. */
  protected readonly shown = computed(() => this.versions()[this.selected()] ?? this.block());

  protected readonly kind = computed(() => BLOCK_KINDS[this.shown().kind] ?? null);
  /** The ambience its model names (`Decor.ambient`, a glance's), drawn behind it in every place. */
  protected readonly ambient = computed(() => {
    if (!this.kind()?.json || this.source()) return null;
    const a = readModel<{ ambient?: unknown }>(this.shown().body).model?.ambient;
    return ambienceOf(a) ? (a as Ambient) : null;
  });
  /** Shared with the renderer's glyph, which shows the ambience again when tapped. */
  protected readonly ambience = inject(BlockAmbience);
  private readonly tellAmbience = effect(() => this.ambience.present.set(this.ambient()));
  /** The size the cell is drawn at. */
  protected readonly cellSize = computed(() => sizeOf(this.shown().kind, this.size()));
  protected readonly kindLabel = computed(() => this.kind()?.label ?? this.shown().kind);
  /** What the renderer is told the block is called: its title, else its kind. */
  protected readonly name = computed(() => this.shown().title || this.kindLabel());
  protected readonly sourceText = computed(() => sourceText(this.shown().body, !!this.kind()?.json));
  /** What a cell's cap line calls it: the place's name for a live block, else its title or kind. */
  protected readonly cellTitle = computed(() => this.live()?.title || this.name());
  private readonly controls = viewChild(BlockControls);
  /** A tap on a cell's drawing uses a control (a drill-in), unless the drawing reads the pointer
      itself (a chart). */
  protected readonly tappable = computed(() => !this.kind()?.pointer && (this.controls()?.onTap() ?? -1) >= 0);

  private readonly outlet = viewChild(NgComponentOutlet);
  private readonly sheets = inject(ActionSheetController);
  private readonly asker = inject(BLOCK_ASK, { optional: true });
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  /** Changes whenever the page's colours may have: the renderer is drawn anew. */
  protected readonly palette = inject(ThemeService).palette;
  private holdTimer: ReturnType<typeof setTimeout> | null = null;
  /** Where the press that may become a hold came down: a finger that moves from it is no hold. */
  private pressedAt: { x: number; y: number } | null = null;
  private cellTimer: ReturnType<typeof setTimeout> | null = null;
  /** The last press on a cell was long: the click that ends it is not a tap. */
  private longPressed = false;

  /** A finger held on a bare drawing opens it full screen, for a kind worth it; the press is then the
      drawing's, not its cell's. A glance's press is left to the cell. */
  protected holdStart(e: PointerEvent): void {
    if (!this.kind()?.full) return;
    e.stopPropagation();
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    this.holdEnd();
    this.pressedAt = { x: e.clientX, y: e.clientY };
    this.holdTimer = setTimeout(() => {
      this.holdTimer = null;
      this.fullOpen.set(true);
    }, HOLD_MS);
  }

  protected holdEnd(): void {
    if (this.holdTimer) clearTimeout(this.holdTimer);
    this.holdTimer = null;
    this.pressedAt = null;
  }

  /** A press that moves (a finger scrubbing a chart, a drag) is no hold: neither the whole screen nor
      a cell's menu comes of it. */
  protected pressMove(e: PointerEvent): void {
    const from = this.pressedAt;
    if (!from || Math.hypot(e.clientX - from.x, e.clientY - from.y) <= HOLD_SLOP) return;
    this.holdEnd();
    this.cellPressEnd();
  }

  /** The platform's own long press (or a right click). */
  protected holdNow(e: Event): void {
    if (!this.kind()?.full) return;
    e.preventDefault();
    e.stopPropagation();
    this.holdEnd();
    this.fullOpen.set(true);
  }

  /** A long press on a cell asks for its menu. */
  protected cellPressStart(e: PointerEvent): void {
    if (this.chrome() !== 'compact' || this.preview() || (e.pointerType === 'mouse' && e.button !== 0)) return;
    this.longPressed = false;
    this.cellPressEnd();
    this.pressedAt = { x: e.clientX, y: e.clientY };
    this.cellTimer = setTimeout(() => {
      this.cellTimer = null;
      this.longPressed = true;
      this.more.emit();
    }, HOLD_MS);
  }

  protected cellPressEnd(): void {
    if (this.cellTimer) clearTimeout(this.cellTimer);
    this.cellTimer = null;
    this.pressedAt = null;
  }

  /** The platform's own long press (or a right click) on a cell. */
  protected cellMenu(e: Event): void {
    if (this.chrome() !== 'compact' || this.preview()) return;
    e.preventDefault();
    this.cellPressEnd();
    this.more.emit();
  }

  /** A tap on a live cell's drawing uses its drill-in, where the drawing does not read the tap itself;
      the click that ends a long press does not. */
  protected openOnTap(): void {
    if (!this.tappable()) return;
    if (this.longPressed) {
      this.longPressed = false;
      return;
    }
    this.controls()?.tap();
  }

  protected step(by: number): void {
    this.selected.set(Math.min(this.versions().length - 1, Math.max(0, this.selected() + by)));
  }

  /** Take the reader to the box of the newest version. */
  protected goTo(latest: Block): void {
    const root = this.host.closest('ion-content') ?? document;
    const box = [...root.querySelectorAll<HTMLElement>('app-block[data-block-id]')].find(
      (el) => el.dataset['blockId'] === latest.id,
    );
    box?.scrollIntoView({ behavior: 'smooth', block: 'center' });
  }

  /** The box's menu: asking for a change, then what it can be saved or copied as, in one sheet. */
  protected async menu(): Promise<void> {
    const buttons = [...this.menuOptions(), { text: 'Cancel', role: 'cancel' }];
    const sheet = await this.sheets.create({ cssClass: 'n-overlay', buttons });
    await sheet.present();
  }

  /** The menu's options: "Ask to change…" where a composer takes it, then the save options. */
  menuOptions(): SaveOption[] {
    const asker = this.asker;
    const ask: SaveOption[] =
      asker && asker.canAsk()
        ? [
            {
              text: 'Ask to change…',
              handler: () => {
                this.fullOpen.set(false);
                asker.ask(askToChange(this.name()));
              },
            },
          ]
        : [];
    return [...ask, ...this.saveOptions()];
  }

  /** What the drawn renderer saves the shown version as, then copying its source. */
  saveOptions(): SaveOption[] {
    const renderer = this.outlet()?.componentInstance as BlockRenderer | undefined;
    const body = this.shown().body;
    return [...(renderer?.saveOptions() ?? []), { text: 'Copy source', handler: () => void copyText(body) }];
  }
}
