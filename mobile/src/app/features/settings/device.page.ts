import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { AlertController, IonContent } from '@ionic/angular/standalone';
import { AuthService } from '../../core/services/auth.service';
import { ConnectionService } from '../../core/services/connection.service';
import type { Device } from '../../core/protocol/nocturn-protocol';
import {
  confirmDestructive,
  NButton,
  NFact,
  NNote,
  NPageHeader,
  NPageBody,
  NRow,
  NState,
  NStrip,
} from '../../shared/ui';
import { deviceApproves, deviceKind, relativeTime } from './devices';

const PLATFORMS: Record<string, string> = { ios: 'iOS', android: 'Android', web: 'Web' };

/** One paired device: its details and Forget (mock 20, the device's page). */
@Component({
  selector: 'app-device',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonContent, NPageHeader, NPageBody, NStrip, NState, NFact, NButton, NNote, NRow],
  template: `
    <n-page-header [heading]="device()?.name ?? 'Device'" [sub]="sub()" back="/app/settings/devices">
      @if (!conn.connected()) {
        <n-strip kind="offline" label="Offline"><b>No connection.</b> Forget waits for the server.</n-strip>
      }
    </n-page-header>
    <ion-content>
      <n-page-body>
        @if (device(); as d) {
          <div class="facts">
            <n-fact label="Kind">{{ kind(d) }}</n-fact>
            @if (d.platform) {
              <n-fact label="Platform">{{ platforms[d.platform] ?? d.platform }}</n-fact>
            }
            <n-fact label="May" [note]="approves(d) ? 'Can answer an approval.' : 'Asks for approvals; it cannot answer them.'">{{
              approves(d) ? 'Approve' : 'Cannot approve'
            }}</n-fact>
            <n-fact label="Added">{{ day(d.added) }}</n-fact>
            <n-fact label="Last seen">{{ seen(d) }}</n-fact>
          </div>
          <n-note tone="info">{{ consequence(d) }}</n-note>
          <div class="answer">
            <n-row
              [name]="isSelf(d) ? 'Sign out this device' : d.class === 'tool' ? 'Reissue its credential' : 'Forget ' + d.name"
              sub="Asks first"
            >
              <button n-button small kind="destructive" type="button" [disabled]="!conn.connected()" (click)="forget(d)">
                {{ isSelf(d) ? 'Sign out' : d.class === 'tool' ? 'Reissue' : 'Forget' }}
              </button>
            </n-row>
          </div>
        } @else {
          <n-state
            kind="empty"
            title="No such device"
            text="It was forgotten, or the list has not arrived. Back in Devices you can see who is paired."
          />
        }
      </n-page-body>
    </ion-content>
  `,
  styleUrl: './devices.page.scss',
  host: { class: 'ion-page' },
})
export class DevicePage {
  /** From the route. */
  readonly id = input<string>();

  protected readonly auth = inject(AuthService);
  protected readonly conn = inject(ConnectionService);
  private readonly alerts = inject(AlertController);

  protected readonly platforms = PLATFORMS;
  protected readonly kind = deviceKind;
  protected readonly approves = deviceApproves;
  private readonly now = Date.now();

  protected readonly device = computed(() => this.auth.devices().find((d) => d.id === this.id()) ?? null);
  protected readonly sub = computed(() => (this.id() === this.auth.selfId() ? 'This device' : 'Household'));

  protected isSelf(d: Device): boolean {
    return d.id === this.auth.selfId();
  }
  protected seen(d: Device): string {
    if (this.isSelf(d)) return 'Active now';
    const r = relativeTime(d.lastUsed, this.now);
    return r === 'never' ? 'Never' : r === 'now' ? 'Active now' : `${r} ago`;
  }
  protected day(iso: string): string {
    const t = Date.parse(iso);
    return Number.isNaN(t) ? '—' : new Date(t).toLocaleDateString();
  }
  protected consequence(d: Device): string {
    if (this.isSelf(d)) return 'Signing out removes this phone’s access. It has to pair again.';
    if (d.class === 'tool') return 'The command line is issued a new credential; a copy of the old one stops working.';
    return 'Forgetting removes its access at once. It has to pair again.';
  }

  /**
   * Revoke a device, behind a confirmation. The bearer cannot be handed back, so it is worth one
   * tap. Forgetting THIS device signs it out (the daemon closes the socket with 4401 and the app
   * returns to pairing); the wording changes because the consequence does.
   */
  protected async forget(d: Device): Promise<void> {
    const self = this.isSelf(d);
    const yes = await confirmDestructive(this.alerts, {
      header: self ? 'Sign out this device?' : `Forget ${d.name}?`,
      message: self
        ? 'This device will be signed out and will have to pair again.'
        : d.class === 'tool'
          ? // The command line is the one row that heals: the daemon writes it a fresh credential
            // straight away, so this rotates rather than revokes. The reason to do this is that the
            // file leaked, and the copy that leaked stops working.
            'The command line will be issued a new credential. Any copy of the old one stops working.'
          : `${d.name} will lose access immediately and will have to pair again.`,
      confirm: self ? 'Sign out' : 'Forget',
    });
    if (yes) this.auth.forget(d.id);
  }
}
