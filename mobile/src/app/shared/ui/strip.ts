import { booleanAttribute, ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { NLed } from './led';
import { NTrack } from './track';

export type StripKind = 'info' | 'grant' | 'pairing' | 'offline' | 'error';

/**
 * A strip: full width under the header with a hairline below, `LED [cap label] sentence`.
 *
 * - info: hollow faint LED (demo data);
 * - grant: green, `ALLOWED IN THIS CHAT` with `UNTIL 16:40` at the end, the identifier on line 2
 *   (`ident`) and the time-left track (`remaining`, 0 to 1);
 * - pairing: amber;
 * - offline: grey, `OFFLINE · RETRYING IN 4 S`, then what still works;
 * - error: danger.
 *
 * A strip stays while its condition holds. Strips are never toasts.
 *
 * `compact` draws it as one 36px line (`□ DEMO  Sample data … CONNECT`): the label and a short
 * sentence that ends in an ellipsis rather than wrap, and one `[action]` at the end (a link or key
 * whose target reaches 44px). For a notice that shows on every page, so it costs one line.
 */
@Component({
  selector: 'n-strip',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NLed, NTrack],
  template: `
    <div class="line">
      <n-led [state]="led()" [hollow]="kind() === 'info'" />
      <div class="body">
        @if (label() || end()) {
          <div class="head">
            <span class="label">{{ label() }}</span>
            @if (end()) {
              <span class="end">{{ end() }}</span>
            }
          </div>
        }
        @if (ident()) {
          <div class="ident">{{ ident() }}</div>
        }
        <div class="text"><ng-content /></div>
      </div>
      <ng-content select="[action]" />
    </div>
    @if (remaining() !== undefined) {
      <n-track [value]="remaining()!" />
    }
  `,
  styleUrl: './strip.scss',
  host: { role: 'status', '[class]': 'kind()', '[class.compact]': 'compact()' },
})
export class NStrip {
  readonly kind = input<StripKind>('info');
  readonly label = input<string>();
  readonly end = input<string>();
  readonly ident = input<string>();
  readonly remaining = input<number>();
  readonly compact = input(false, { transform: booleanAttribute });

  protected readonly led = computed(() => {
    switch (this.kind()) {
      case 'grant':
        return 'allow' as const;
      case 'pairing':
        return 'ask' as const;
      case 'offline':
        return 'off' as const;
      case 'error':
        return 'danger' as const;
      default:
        return 'faint' as const;
    }
  });
}
