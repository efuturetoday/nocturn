import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

/**
 * A level meter: `segments` flat cells (28 in voice), lit from the left up to `level` (0 to 1), with
 * an optional cap readout on the right (`−18 DB`). Under reduced motion it is the only thing in the
 * voice screen that moves, so it changes by whole segments and never animates.
 */
@Component({
  selector: 'n-meter',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @for (on of cells(); track $index) {
      <i [class.on]="on"></i>
    }
    @if (readout()) {
      <span class="readout">{{ readout() }}</span>
    }
  `,
  styleUrl: './meter.scss',
  host: {
    role: 'meter',
    'aria-valuemin': '0',
    'aria-valuemax': '1',
    '[attr.aria-valuenow]': 'level()',
  },
})
export class NMeter {
  readonly level = input(0);
  readonly segments = input(28);
  readonly readout = input<string>();

  protected readonly cells = computed(() => {
    const lit = Math.round(Math.min(1, Math.max(0, this.level())) * this.segments());
    return Array.from({ length: this.segments() }, (_, i) => i < lit);
  });
}
