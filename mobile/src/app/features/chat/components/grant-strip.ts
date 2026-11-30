import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal } from '@angular/core';
import { ActionSheetController } from '@ionic/angular/standalone';
import { NStrip } from '../../../shared/ui';
import { GrantService } from '../../../core/services/grant.service';
import type { Grant } from '../../../core/protocol/nocturn-protocol';
import { clock } from '../../../shared/conversation/message';

/**
 * How long a timed grant lasts when it is given. A `Grant` carries when it ends but not when it
 * began, so the share of time left is measured against this; it is the length the approval sheet
 * offers ("For 2 hours, in this chat").
 */
export const TIMED_GRANT_MS = 2 * 60 * 60_000;

/** How often the time left is redrawn: the track moves by less than a pixel in between. */
const TICK_MS = 15_000;

/**
 * The timed grants this chat holds, one strip each under the header while they run: `ALLOWED IN
 * THIS CHAT`, `UNTIL 16:40`, the tool and target on the second line and the time left as a track.
 * A tap offers to end it now, which the daemon answers by broadcasting the shorter list.
 */
@Component({
  selector: 'app-grant-strip',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NStrip],
  template: `
    @for (g of running(); track g.node + '|' + (g.target ?? '')) {
      <div
        class="grant"
        role="button"
        tabindex="0"
        [attr.aria-label]="'Allowed in this chat until ' + until(g) + ': ' + ident(g) + '. Tap to end it.'"
        (click)="offerEnd(g)"
        (keydown.enter)="offerEnd(g)"
      >
        <n-strip
          kind="grant"
          label="Allowed in this chat"
          [end]="'until ' + until(g)"
          [ident]="ident(g)"
          [remaining]="remaining(g)"
        />
      </div>
    }
  `,
  styleUrl: './grant-strip.scss',
})
export class GrantStripComponent {
  readonly chatId = input<string>();

  private readonly grants = inject(GrantService);
  private readonly sheets = inject(ActionSheetController);
  private readonly now = signal(Date.now());

  protected readonly running = computed(() => runningGrants(this.grants.grants(), this.chatId(), this.now()));

  constructor() {
    effect((onCleanup) => {
      if (!this.running().length) return;
      const h = setInterval(() => this.now.set(Date.now()), TICK_MS);
      onCleanup(() => clearInterval(h));
    });
  }

  protected until(g: Grant): string {
    return clock(Date.parse(g.until!));
  }

  protected ident(g: Grant): string {
    return grantIdent(g);
  }

  protected remaining(g: Grant): number {
    return Math.min(1, Math.max(0, (Date.parse(g.until!) - this.now()) / TIMED_GRANT_MS));
  }

  protected async offerEnd(g: Grant): Promise<void> {
    const sheet = await this.sheets.create({
      cssClass: 'n-overlay',
      header: `${grantIdent(g)} is allowed in this chat until ${this.until(g)}.`,
      buttons: [
        { text: 'End now', role: 'destructive', handler: () => this.grants.forget(g) },
        { text: 'Keep', role: 'cancel' },
      ],
    });
    await sheet.present();
  }
}

/** The allows that hold for this one chat and have not run out. */
export function runningGrants(grants: Grant[], chatId: string | undefined, now: number): Grant[] {
  if (!chatId) return [];
  return grants.filter((g) => g.chat === chatId && g.cell === 'allow' && !!g.until && Date.parse(g.until) > now);
}

/** A grant's place as the owner reads it: `portainer / deploy_stack`, `memory_write · drafts/*`. */
export function grantIdent(g: Grant): string {
  const node = g.node
    .replace(/^builtin\//, '')
    .replace(/^mcp\//, '')
    .replace(/\//g, ' / ');
  return g.target ? `${node} · ${g.target}` : node;
}
