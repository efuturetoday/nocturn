import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { NLed } from './led';

/**
 * A note: an LED line between two hairlines, no box. `info` (a hollow faint LED), `ask` (an amber
 * LED) or `danger` (a danger LED, what failed). The content is the sentence, in ink; a `<b>` in it is
 * the lead in text colour. Never a fill or an outline round text. A note with nothing to say is not
 * shown (no "Nothing left to do").
 */
@Component({
  selector: 'n-note',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NLed],
  template: `
    <n-led [state]="led()" [hollow]="tone() === 'info'" />
    <div class="text"><ng-content /></div>
  `,
  styleUrl: './note.scss',
  host: { '[class]': 'tone()', '[attr.role]': "tone() === 'danger' ? 'alert' : null" },
})
export class NNote {
  readonly tone = input<'info' | 'ask' | 'danger'>('info');
  protected led(): 'faint' | 'ask' | 'danger' {
    const t = this.tone();
    return t === 'info' ? 'faint' : t;
  }
}
