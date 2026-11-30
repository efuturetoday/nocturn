import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { AlertController, IonContent, IonModal } from '@ionic/angular/standalone';
import { ConnectionService } from '../../../core/services/connection.service';
import { MailService } from '../../../core/services/mail.service';
import { WorkspaceService } from '../../../core/services/workspace.service';
import {
  confirmDestructive,
  NButton,
  NFact,
  NLed,
  NNote,
  NPageHeader,
  NPageBody,
  NRow,
  NSectionHead,
  NSheet,
  NState,
  NStrip,
  sheetOptions,
} from '../../../shared/ui';
import { stalled } from '../../../shared/stalled';
import { MailForm } from './mail-form';

/**
 * Mail, a built-in extension (ADR-17): the assistant reads and sends mail of one mailbox per
 * workspace. Its connection is that mailbox: its address, the address it sends as, its servers and
 * whether its passwords are stored, then Check now (logs in and lists the newest message), Edit (the
 * account, the password kept unless a new one is typed) and Remove (the account and both passwords,
 * asked first). Without one, Set up the mailbox; the daemon logs in before it keeps anything.
 */
@Component({
  selector: 'app-mail-extension',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonContent,
    IonModal,
    NPageHeader,
    NPageBody,
    NStrip,
    NSectionHead,
    NFact,
    NLed,
    NRow,
    NButton,
    NNote,
    NState,
    NSheet,
    MailForm,
  ],
  template: `
    <n-page-header heading="Mail" [sub]="sub()" back="/app/extensions">
      @if (!conn.connected()) {
        <n-strip kind="offline" label="Offline"><b>No connection.</b> You can read; changes wait.</n-strip>
      } @else if (mail.error(); as why) {
        <n-strip kind="error" label="Not done">{{ why }}</n-strip>
      }
    </n-page-header>
    <ion-content>
      <n-page-body>
        <p class="lead">
          Reads and sends mail from one mailbox of this workspace. Each send asks first, as the permission tree says.
        </p>
        @if (mail.loaded()) {
          @if (mail.mailbox(); as m) {
            <n-section-head label="Mailbox" />
            <div class="facts">
              <n-fact label="Address" [value]="m.user" />
              @if (m.from && m.from !== m.user) {
                <n-fact label="Sends as" [value]="m.from" />
              }
              <n-fact label="IMAP" [value]="m.imap" />
              <n-fact label="SMTP" [value]="m.smtp" />
              <n-fact label="Password" [note]="passwordNote()">
                <span class="state"
                  ><n-led [state]="m.imapPassword && m.smtpPassword ? 'allow' : 'ask'" />{{
                    m.imapPassword && m.smtpPassword ? 'stored' : 'missing'
                  }}</span
                >
              </n-fact>
            </div>
            @if (check(); as c) {
              <n-note [tone]="c.ok ? 'info' : 'danger'"><b>{{ c.ok ? 'It works.' : 'It does not.' }}</b> {{ c.text }}</n-note>
            }

            <div class="answer">
              <button
                n-button
                kind="secondary"
                block
                type="button"
                [disabled]="!conn.connected() || checking()"
                (click)="mail.check()"
              >
                {{ checking() ? 'Logging in…' : 'Check now' }}
              </button>
            </div>
            <div class="answer">
              <button n-button kind="secondary" block type="button" [disabled]="!conn.connected()" (click)="editing.set(true)">
                Edit
              </button>
            </div>
            <div class="answer">
              <n-row [name]="'Remove ' + m.user" sub="Asks first; its passwords go too" wrap>
                <button n-button small kind="destructive" type="button" [disabled]="!conn.connected()" (click)="remove()">
                  Remove
                </button>
              </n-row>
            </div>
          } @else {
            <n-state
              kind="empty"
              title="No mailbox yet"
              text="Set one up, and the assistant can read it and draft mail, each send asked first."
            />
            <div class="add">
              <n-row
                action
                name="Set up the mailbox"
                sub="Address and password; the servers are found from the address"
                interactive
                (click)="editing.set(true)"
              />
            </div>
          }
        } @else if (failed()) {
          <n-state kind="error" title="Could not load the mailbox." text="The server did not answer." (retry)="retry()" />
        } @else if (conn.connected()) {
          <n-state kind="loading" />
        } @else {
          <n-state kind="empty" title="No mailbox to show" text="It arrives when the server is reachable." />
        }
      </n-page-body>
    </ion-content>

    <ion-modal
      [isOpen]="editing()"
      [handle]="false"
      [breakpoints]="sheet.breakpoints"
      [initialBreakpoint]="sheet.initialBreakpoint"
      [cssClass]="sheet.cssClass"
      (didDismiss)="editing.set(false)"
    >
      <ng-template>
        <n-sheet
          [heading]="mail.mailbox() ? 'Edit the mailbox' : 'Set up the mailbox'"
          label="Mail"
          dismissLabel="Close"
          (dismiss)="editing.set(false)"
        >
          <app-mail-form [mailbox]="mail.mailbox()" (saved)="editing.set(false)" />
        </n-sheet>
      </ng-template>
    </ion-modal>
  `,
  styleUrl: './built-in.scss',
  host: { class: 'ion-page' },
})
export class MailPage {
  protected readonly mail = inject(MailService);
  protected readonly conn = inject(ConnectionService);
  private readonly ws = inject(WorkspaceService);
  private readonly alerts = inject(AlertController);

  protected readonly sheet = sheetOptions();
  protected readonly editing = signal(false);

  protected readonly sub = computed(() => ['Built in', this.ws.activeTitle()].filter(Boolean).join(' · '));
  protected readonly checking = computed(() => this.mail.checkState().kind === 'checking');
  protected readonly check = computed(() => {
    const c = this.mail.checkState();
    return c.kind === 'done' ? c : null;
  });
  protected readonly passwordNote = computed(() => {
    const m = this.mail.mailbox();
    if (!m) return '';
    if (m.imapPassword && m.smtpPassword) return 'Kept in the mailbox’s own part of nocturn’s vault; never shown.';
    return 'Edit the mailbox with its password to store it.';
  });

  private readonly wait = stalled(() => this.conn.connected() && !this.mail.loaded());
  protected readonly failed = this.wait.stalled;

  protected async remove(): Promise<void> {
    const m = this.mail.mailbox();
    if (!m) return;
    const yes = await confirmDestructive(this.alerts, {
      header: `Remove ${m.user}?`,
      message:
        'nocturn forgets the mailbox and both its passwords, and its mail tools leave. The mail stays on the server; ' +
        'the rules on the tools stay for a mailbox set up again.',
      confirm: 'Remove',
    });
    if (yes) this.mail.remove();
  }

  protected retry(): void {
    this.mail.show();
    this.wait.restart();
  }
}
