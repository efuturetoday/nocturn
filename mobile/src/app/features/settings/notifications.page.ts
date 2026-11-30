import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { IonContent } from '@ionic/angular/standalone';
import { ConnectionService } from '../../core/services/connection.service';
import { NButton, NLedCell, NNote, NPageHeader, NPageBody, NRow, NSectionHead, NStrip } from '../../shared/ui';
import { PushPermission } from './push-permission.service';

/**
 * What reaches this phone when the app is closed. The daemon has no setting for which kinds reach a
 * device, so there are no per-kind switches here to pretend otherwise: the page shows the system's
 * permission, the one thing that decides, and what a push is.
 */
@Component({
  selector: 'app-notifications',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonContent, NPageHeader, NPageBody, NStrip, NSectionHead, NRow, NLedCell, NButton, NNote],
  template: `
    <n-page-header heading="Notifications" sub="This app" back="/app/settings">
      @if (!conn.connected()) {
        <n-strip kind="offline" label="Offline"><b>No connection.</b> Nothing reaches this phone until it is back.</n-strip>
      }
    </n-page-header>
    <ion-content>
      <n-page-body>
        <n-section-head label="This phone" />
        <n-row name="Notifications" [sub]="sub()">
          @switch (push.status()) {
            @case ('granted') {
              <n-led-cell state="allow" word="On" />
            }
            @case ('unavailable') {
              <n-led-cell state="off" word="Off" hollow />
            }
            @case ('unknown') {
              <span>…</span>
            }
            @default {
              <n-led-cell state="off" word="Off" hollow />
            }
          }
        </n-row>
        @if (push.status() === 'prompt') {
          <div class="answer">
            <button n-button kind="primary" block type="button" (click)="push.request()">Turn on notifications</button>
          </div>
        }
        @if (push.status() === 'denied') {
          <n-note tone="ask">
            <b>Refused in the system.</b> Allow Nocturn under the phone’s Settings, Notifications; the app cannot ask
            again.
          </n-note>
        }

        <n-section-head label="What arrives" />
        <n-row name="Approvals" sub="Something waits for you to allow or deny" />
        <n-row name="Agent results" sub="A run finished, or needs permissions" />
        <n-row name="Work" sub="A work item came due, or a draft waits for review" />
        <p class="note">
          A push only wakes the phone. It carries no authority: an approval opens in the app, where you answer it.
          Which of these a device receives is the server’s rule, not a setting of the app.
        </p>
      </n-page-body>
    </ion-content>
  `,
  styleUrl: './list.page.scss',
  host: { class: 'ion-page' },
})
export class NotificationsPage {
  protected readonly push = inject(PushPermission);
  protected readonly conn = inject(ConnectionService);

  protected readonly sub = computed(() => {
    switch (this.push.status()) {
      case 'granted':
        return 'Allowed by the system';
      case 'denied':
        return 'Refused in the system settings';
      case 'prompt':
        return 'Not asked yet';
      case 'unavailable':
        return 'Not available in a browser';
      default:
        return 'Checking…';
    }
  });

  constructor() {
    void this.push.refresh();
  }
}
