import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import type { HolderGroup } from '../../core/holders/holder-kinds';
import { NLedCell, NRow, NSectionHead } from '../../shared/ui';
import type { HolderView } from './permission-model';

/** One holder the chooser offers, with what its column holds in one line. */
export interface ChooserEntry {
  holder: HolderView;
  /** "agent · 3 allow · 1 ask". */
  sub: string;
  /** Tools it asked for and does not have yet. */
  waiting: number;
}

/**
 * The holders beyond Chat and Voice, grouped by kind (Agents, Widgets & watches, Devices,
 * Extensions), each group's head with its count and one line of what its holders are; choosing one
 * shows its column. The phone's "Others" pane before a choice, and the sheet that changes it.
 */
@Component({
  selector: 'app-holder-chooser',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NRow, NSectionHead, NLedCell],
  template: `
    @for (g of groups(); track g.group.id) {
      <n-section-head [label]="g.group.label" [count]="g.entries.length" />
      <p class="about">{{ g.group.about }}</p>
      @for (e of g.entries; track e.holder.id) {
        <n-row
          interactive
          nav
          [mono]="e.holder.ident"
          [name]="e.holder.label"
          [sub]="e.sub"
          [attr.aria-current]="e.holder.id === chosen() ? 'true' : null"
          (click)="choose.emit(e.holder.id)"
        >
          @if (e.waiting) {
            <n-led-cell state="ask" word="asks" [detail]="'' + e.waiting" />
          }
        </n-row>
      }
    }
  `,
  styleUrl: './holder-chooser.scss',
})
export class HolderChooser {
  readonly groups = input.required<readonly { group: HolderGroup; entries: readonly ChooserEntry[] }[]>();
  readonly chosen = input<string | null>(null);
  readonly choose = output<string>();
}
