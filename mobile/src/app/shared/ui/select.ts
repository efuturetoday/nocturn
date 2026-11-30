import { booleanAttribute, ChangeDetectionStrategy, Component, computed, input, model, output } from '@angular/core';
import { LucideLock } from '@lucide/angular';
import type { Choice } from './types';

/**
 * The square selector: equal cells in a 1px outline, labels in cap, the chosen cell LIT (fill, text
 * and a 2px text bar along its bottom, as a permission key lights; inversion is kept for the one
 * primary button of a screen). For choices without permission meaning (effort, appearance, filter,
 * remember, model); a permission uses the three-way switch instead.
 *
 * A locked option is hatched, shows a lock and cannot be chosen; its `reason` is the sub-line under
 * the selector ("Always, in every chat is locked: this tool always asks."). `size="sm"` is 30px
 * tall; `lower` sets host names in lower-case Mono 12.
 */
@Component({
  selector: 'n-select',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [LucideLock],
  template: `
    <div class="cells" role="radiogroup" [attr.aria-label]="label()">
      @for (o of options(); track o.value) {
        <button
          type="button"
          role="radio"
          [class.on]="value() === o.value"
          [class.locked]="o.locked"
          [attr.aria-checked]="value() === o.value"
          [disabled]="o.locked"
          (click)="pick(o)"
        >
          @if (o.locked) {
            <svg lucideLock [size]="12" aria-hidden="true" />
          }
          {{ o.label }}
        </button>
      }
    </div>
    @for (r of reasons(); track $index) {
      <p class="reason">{{ r }}</p>
    }
  `,
  styleUrl: './select.scss',
  host: { '[class.sm]': "size() === 'sm'", '[class.lower]': 'lower()' },
})
export class NSelect {
  readonly options = input.required<readonly Choice[]>();
  readonly value = model<string | null>(null);
  readonly size = input<'md' | 'sm'>('md');
  readonly lower = input(false, { transform: booleanAttribute });
  readonly label = input<string>();
  /** An `action` option was tapped; the value stays what it was. */
  readonly picked = output<string>();
  protected readonly reasons = computed(() =>
    this.options()
      .filter((o) => o.locked && o.reason)
      .map((o) => o.reason as string),
  );

  protected pick(o: Choice): void {
    if (o.action) this.picked.emit(o.value);
    else this.value.set(o.value);
  }
}
