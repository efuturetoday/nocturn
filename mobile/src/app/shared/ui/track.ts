import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

/** A 2px track showing a remaining share (0 to 1): a timed grant's time left, an upload's progress. */
@Component({
  selector: 'n-track',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: '<i [style.width.%]="percent()"></i>',
  styleUrl: './track.scss',
  host: {
    role: 'progressbar',
    'aria-valuemin': '0',
    'aria-valuemax': '100',
    '[attr.aria-valuenow]': 'percent()',
    '[class.ink]': "tone() === 'text'",
  },
})
export class NTrack {
  readonly value = input(0);
  readonly tone = input<'allow' | 'text'>('allow');
  protected readonly percent = computed(() => Math.round(Math.min(1, Math.max(0, this.value())) * 100));
}
