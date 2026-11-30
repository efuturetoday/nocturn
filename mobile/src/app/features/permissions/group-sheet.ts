import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import type { HolderGroup } from '../../core/holders/holder-kinds';
import { ChatListService } from '../../core/services/chat-list.service';
import { NButton, NLedCell, NNote, NRow, NSheet } from '../../shared/ui';
import type { PermissionCell } from '../../core/protocol/nocturn-protocol';
import { type GroupSummary, MAX_PINS } from './matrix-model';
import { countOf, lower, whereWords } from './permission-model';

/** What the group sheet shows: one group's holders at one place. */
export interface GroupTarget {
  group: HolderGroup;
  /** The place, as its row names it. */
  place: string;
  summary: GroupSummary;
  /** How many holders the group has, reaching the place or not. */
  holders: number;
  /** The matrix line it was opened from (`TreeRow.key`). */
  row: string;
}

/**
 * The sheet a group's cell in the matrix opens: which of the group's holders allow or ask at the
 * place, strongest first, each a row that shows that holder's cell in its own column (the group
 * unfolds), with Compare to pin it beside Chat. When none does, it says so and offers to unfold.
 */
@Component({
  selector: 'app-group-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NSheet, NRow, NLedCell, NNote, NButton],
  template: `
    @let t = at();
    <n-sheet
      [heading]="t.group.label + ' at ' + t.place"
      [label]="context()"
      [led]="t.summary.state ?? undefined"
      dismissLabel="Close"
      (dismiss)="closed.emit()"
    >
      @if (t.summary.active.length) {
        @for (m of t.summary.active; track m.holder.id) {
          <n-row
            interactive
            [mono]="m.holder.ident"
            [name]="m.holder.label"
            [sub]="m.holder.kindLabel + ' · ' + where(m.cell)"
            [attr.aria-label]="m.holder.label + ': ' + m.look.word + '. Show in its column'"
            (click)="reveal.emit(m.holder.id)"
          >
            <button
              n-button
              small
              type="button"
              [disabled]="!pins().includes(m.holder.id) && pins().length >= max"
              [attr.aria-pressed]="pins().includes(m.holder.id)"
              [attr.aria-label]="
                (pins().includes(m.holder.id) ? 'Stop comparing ' : 'Compare ') + m.holder.label + ' beside Chat'
              "
              (click)="$event.stopPropagation(); compare.emit(m.holder.id)"
            >
              {{ pins().includes(m.holder.id) ? 'Compared' : 'Compare' }}
            </button>
            <n-led-cell [state]="m.look.state" [word]="m.look.word" [variant]="m.look.variant" [detail]="m.look.detail" />
          </n-row>
        }
      } @else {
        <n-note>{{ none() }}</n-note>
      }
      @if (pins().length >= max) {
        <p class="why">{{ max }} holders are compared already: stop comparing one to add another.</p>
      }
      <div foot>
        <button n-button block type="button" (click)="expand.emit()">Show every {{ one() }}</button>
      </div>
    </n-sheet>
  `,
  styleUrl: './cell-sheet.scss',
})
export class GroupSheet {
  readonly at = input.required<GroupTarget>();
  /** The holders compared beside Chat now. */
  readonly pins = input<readonly string[]>([]);
  /** Show this holder's cell in its own column. */
  readonly reveal = output<string>();
  /** Pin or unpin this holder beside Chat. */
  readonly compare = output<string>();
  /** Unfold the group. */
  readonly expand = output<void>();
  readonly closed = output<void>();

  private readonly chats = inject(ChatListService);
  protected readonly max = MAX_PINS;
  protected where(c: PermissionCell): string {
    return lower(whereWords(c, this.chats.chats()));
  }
  protected readonly one = computed(() => this.at().group.one);
  protected readonly context = computed(() => {
    const s = this.at().summary;
    const parts = [s.allow && `${s.allow} allow`, s.ask && `${s.ask} ask`, s.off && `${s.off} off`].filter(Boolean);
    return parts.length ? parts.join(' · ') : 'none reaches this place';
  });
  protected readonly none = computed(() => {
    const t = this.at();
    const reach = t.summary.off;
    if (!reach)
      return `None of the ${countOf(t.group, t.holders)} can reach ${t.place}: it is outside what each may call.`;
    return `None of the ${countOf(t.group, reach)} that can reach ${t.place} may do it: every one is off here.`;
  });
}
