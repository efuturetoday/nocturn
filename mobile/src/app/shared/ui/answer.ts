import { booleanAttribute, ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { NHoldButton } from './hold-button';

/**
 * The answer to a question that asks for permission: Deny and Hold to allow as one joined segment,
 * two equal halves inside one outline with a hairline between, as the composer's key segment and
 * the three-way switch are. Deny is a plain tap; Hold to allow is the inverted half and commits only
 * after the whole hold (`n-hold-button`, the allow colour filling it as it is held). The approval sheet and the
 * voice screen ask with it.
 */
@Component({
  selector: 'n-answer',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NHoldButton],
  template: `
    <button type="button" class="deny" [disabled]="disabled()" (click)="deny.emit()">{{ denyLabel() }}</button>
    <n-hold-button [label]="allowLabel()" [disabled]="disabled()" (held)="allow.emit()" />
  `,
  styleUrl: './answer.scss',
  host: { role: 'group' },
})
export class NAnswer {
  readonly denyLabel = input('Deny');
  readonly allowLabel = input('Hold to allow');
  /** Both halves wait (offline). */
  readonly disabled = input(false, { transform: booleanAttribute });
  readonly deny = output<void>();
  /** The whole hold time has passed with contact. */
  readonly allow = output<void>();
}
