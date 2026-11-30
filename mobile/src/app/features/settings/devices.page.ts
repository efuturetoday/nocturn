import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { groupCode } from '../../shared/pairing-code';
import { IonContent, IonModal } from '@ionic/angular/standalone';
import { AuthService } from '../../core/services/auth.service';
import { ConnectionService } from '../../core/services/connection.service';
import {
  NButton,
  NFact,
  NKey,
  NLedCell,
  NPageHeader,
  NPageBody,
  NPlus,
  NRow,
  NSectionHead,
  NSheet,
  NState,
  NStrip,
} from '../../shared/ui';
import { deviceKey, deviceSub, relativeTime } from './devices';
import { stalled } from '../../shared/stalled';
import { Navigator } from '../../core/navigation/navigator';

/**
 * Devices (mock 20): this device first, then the others with what they are and when they were last
 * seen. A pairing request is a strip under the header with its code. Forget lives on the device's
 * page. Plus tells how another device joins: the daemon never starts a pairing, the new device does.
 */
@Component({
  selector: 'app-devices',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonContent,
    IonModal,
    NPlus,
    NPageHeader,
    NPageBody,
    NKey,
    NStrip,
    NSectionHead,
    NRow,
    NLedCell,
    NState,
    NSheet,
    NFact,
    NButton,
  ],
  template: `
    <n-page-header heading="Devices" sub="Household" back="/app/settings">
      <button n-key tone="bare" end type="button" aria-label="Pair another device" (click)="pairing.set(true)">
        <n-plus />
      </button>
      @if (!conn.connected()) {
        <n-strip kind="offline" label="Offline"><b>No connection.</b> You can read; changes wait.</n-strip>
      }
      @for (j of auth.joins(); track j.joinId) {
        <n-strip kind="pairing" label="Pairing request">
          <b>{{ j.name }} wants to pair.</b> Show it this code: <b class="code">{{ code(j.code) }}</b>
        </n-strip>
      }
    </n-page-header>
    <ion-content>
      <n-page-body>
        @if (self(); as me) {
          <n-section-head label="This device" />
          <n-row [name]="me.name" [sub]="sub(me)" nav (click)="open(me.id)"><span>this</span></n-row>
          @if (others().length) {
            <n-section-head label="Others" />
          }
          @for (d of others(); track d.id) {
            <n-row
              [kind]="key(d)"
              [name]="d.name"
              [mono]="d.class === 'agent'"
              [sub]="sub(d)"
              nav
              (click)="open(d.id)"
            >
              @if (seen(d) === 'now') {
                <n-led-cell state="allow" word="Now" />
              } @else {
                <span>{{ seen(d) }}</span>
              }
            </n-row>
          }
          <p class="note">A lost phone: open it here and choose Forget. It loses access at once.</p>
        } @else if (failed()) {
          <n-state
            kind="error"
            title="Could not load the devices."
            text="The server did not answer."
            (retry)="retry()"
          />
        } @else if (conn.connected()) {
          <n-state kind="loading" />
        } @else {
          <n-state
            kind="empty"
            title="No devices to show"
            text="The list arrives when the server is reachable."
          />
        }
      </n-page-body>
    </ion-content>

    <ion-modal [isOpen]="pairing()" (didDismiss)="pairing.set(false)" [handle]="false" [breakpoints]="[0, 1]" [initialBreakpoint]="1" cssClass="n-sheet">
      <ng-template>
        <n-sheet heading="Pair another device" dismissLabel="Close" (dismiss)="pairing.set(false)">
          <n-fact label="1" prose>Open Nocturn on the new device and choose this server.</n-fact>
          <n-fact label="2" prose>Choose Pair. A code appears here, at the top of this page.</n-fact>
          <n-fact label="3" prose>Read the code out to the new device. It is single-use.</n-fact>
          <div class="answer">
            <button n-button kind="primary" block type="button" (click)="pairing.set(false)">Done</button>
          </div>
        </n-sheet>
      </ng-template>
    </ion-modal>
  `,
  styleUrl: './devices.page.scss',
  host: { class: 'ion-page' },
})
export class DevicesPage {
  /** The pairing code as the Inbox shows it: two groups of three. */
  protected readonly code = groupCode;
  protected readonly auth = inject(AuthService);
  protected readonly conn = inject(ConnectionService);
  private readonly navigator = inject(Navigator);

  protected readonly pairing = signal(false);
  private readonly now = Date.now();

  protected readonly self = computed(() => this.auth.devices().find((d) => d.id === this.auth.selfId()) ?? null);
  protected readonly others = computed(() => this.auth.devices().filter((d) => d.id !== this.auth.selfId()));

  private readonly wait = stalled(() => this.conn.connected() && !this.self());
  protected readonly failed = this.wait.stalled;

  protected readonly sub = deviceSub;
  protected readonly key = deviceKey;
  protected seen(d: { lastUsed?: string }): string {
    return relativeTime(d.lastUsed, this.now);
  }

  protected open(id: string): void {
    void this.navigator.open(['/app/settings/devices', id]);
  }

  protected retry(): void {
    this.conn.send({ cmd: 'device.list' });
    this.wait.restart();
  }
}
