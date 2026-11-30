import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { AlertController } from '@ionic/angular/standalone';
import type { WorkItem, WorkRevision, WorkType } from '../../core/protocol/nocturn-protocol';
import { WorkService } from '../../core/services/work.service';
import { confirmDestructive, NButton, NKey, NLedCell, NRow, NSectionHead, NState } from '../../shared/ui';
import { clock, dayWord } from '../../shared/time/words';
import { nowTick } from '../../shared/time/now';
import { WorkBlocks } from './work-blocks';

/**
 * An item's history of versions, in its sheet: every revision the daemon keeps, newest first (what
 * it changed, by whom, when, its note). A revision opens to what it changed, each field old above
 * new, and the item as it read then, laid out by its type with the same blocks as the item page,
 * to look at only. An earlier one can be put back: "Restore this version" asks first and writes it
 * as the newest revision (`work.restore`), so nothing is lost and the step can be undone the same way.
 * Nothing here knows a type: the changes come labelled and as text from the daemon.
 */
@Component({
  selector: 'app-work-history',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NRow, NKey, NButton, NLedCell, NSectionHead, NState, WorkBlocks],
  template: `
    @if (open(); as r) {
      <div class="bar">
        <button n-key type="button" (click)="selected.set(null)">‹ All versions</button>
        <span class="rev">
          <span class="cap">Rev {{ r.rev }}</span>
          @if (r.current) {
            <n-led-cell state="allow" word="Now" />
          }
        </span>
      </div>
      <p class="who">{{ r.byLabel }} · {{ stamp(r.at) }}</p>
      @if (r.note) {
        <p class="note">{{ r.note }}</p>
      }

      @if (r.changes.length) {
        <n-section-head label="What it changed" />
        <dl class="changes">
          @for (c of r.changes; track c.field) {
            <div class="change">
              <dt class="cap">{{ c.label }}</dt>
              <dd class="old" aria-label="Before">{{ c.old || '—' }}</dd>
              <dd class="new" aria-label="After">{{ c.new || '—' }}</dd>
            </div>
          }
        </dl>
      }

      <n-section-head label="This version" />
      <h3 class="title">{{ r.item.title }}</h3>
      <div class="then" inert>
        <app-work-blocks [item]="r.item" [type]="typeOf(r)" [ws]="ws()" />
      </div>

      @if (!r.current) {
        <button n-button kind="primary" block type="button" class="restore" [disabled]="restoring()" (click)="restore(r)">
          Restore this version
        </button>
      }
    } @else if (revisions(); as list) {
      @for (r of list; track r.rev) {
        <n-row
          interactive
          [kind]="'r' + r.rev"
          [name]="r.summary"
          [sub]="line(r)"
          (click)="selected.set(r.rev)"
        >
          @if (r.current) {
            <n-led-cell state="allow" word="Now" />
          }
        </n-row>
      }
    } @else {
      <n-state kind="loading" [rows]="3" />
    }
  `,
  styleUrl: './history.scss',
})
export class WorkHistory {
  readonly item = input.required<WorkItem>();
  readonly type = input<WorkType>();
  readonly ws = input.required<string>();
  /** A version was put back: the sheet may close. */
  readonly restored = output<number>();

  private readonly work = inject(WorkService);
  private readonly alerts = inject(AlertController);
  private readonly now = nowTick();

  protected readonly revisions = computed(() => this.work.revisions(this.item().id));
  protected readonly selected = signal<number | null>(null);
  protected readonly restoring = signal(false);
  protected readonly open = computed(() => {
    const rev = this.selected();
    return rev === null ? null : (this.revisions()?.find((r) => r.rev === rev) ?? null);
  });

  /** Which item, as of when it last changed. */
  private readonly version = computed(() => ({ id: this.item().id, updated: this.item().updated }), {
    equal: (a, b) => a.id === b.id && a.updated === b.updated,
  });

  constructor() {
    // The item changed (a restore, an edit on another device): its revisions are asked for again.
    effect(() => {
      const { id } = this.version();
      untracked(() => {
        this.restoring.set(false);
        this.work.listRevisions(id);
      });
    });
    // A refused restore changes nothing: the daemon's refusal lets go of Restore, so it can be tried
    // again (the page shows the refusal in its strip).
    effect(() => {
      if (this.work.error()) untracked(() => this.restoring.set(false));
    });
  }

  /** A version's type: its own, which a restore may have changed. */
  protected typeOf(r: WorkRevision): WorkType | undefined {
    return this.work.type(r.item.type) ?? this.type();
  }

  protected line(r: WorkRevision): string {
    return [r.byLabel, this.stamp(r.at), r.note].filter(Boolean).join(' · ');
  }

  protected stamp(at: string): string {
    const d = dayWord(at, this.now());
    return `${d} ${clock(at)}`;
  }

  protected async restore(r: WorkRevision): Promise<void> {
    const ok = await confirmDestructive(this.alerts, {
      header: `Restore rev ${r.rev}?`,
      message: 'What the item says now is kept as a version of its own; you can go back to it the same way.',
      confirm: 'Restore',
    });
    if (!ok) return;
    this.restoring.set(true);
    this.work.restore(this.item().id, r.rev);
    this.selected.set(null);
    this.restored.emit(r.rev);
  }
}
