import { booleanAttribute, ChangeDetectionStrategy, Component, input } from '@angular/core';
import type { Signal } from './types';

/**
 * The 8px square that carries a state: filled in its signal colour when set, hollow when inherited,
 * idle or off. `text` and `faint` are the two neutral inks (unread, info). It blinks at 1 Hz for
 * "listening"; reduced motion keeps it lit.
 */
@Component({
  selector: 'n-led',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: '',
  styleUrl: './led.scss',
  host: {
    'aria-hidden': 'true',
    '[class]': 'state()',
    '[class.hollow]': 'hollow()',
    '[class.blink]': 'blink()',
  },
})
export class NLed {
  readonly state = input<Signal | 'text' | 'faint'>('text');
  readonly hollow = input(false, { transform: booleanAttribute });
  readonly blink = input(false, { transform: booleanAttribute });
}
