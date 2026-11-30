import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { IonContent, IonModal } from '@ionic/angular/standalone';
import { ConnectionService } from '../../../core/services/connection.service';
import { SshHostService } from '../../../core/services/ssh-host.service';
import { WorkspaceService } from '../../../core/services/workspace.service';
import { Navigator } from '../../../core/navigation/navigator';
import type { SSHKey } from '../../../core/protocol/nocturn-protocol';
import {
  NButton,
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
import { relativeTime } from '../../../shared/time/words';
import { nodeLink } from '../../permissions/permission-model';
import { stalled } from '../../../shared/stalled';
import { hostSub, keptIn, keyName, sshHostRows } from './ssh';
import { SshKeyForm } from './ssh-key-form';

/**
 * SSH, a built-in extension (ADR-35): the assistant runs commands on the household's servers with
 * ssh_exec. Its connections are the hosts, each reached with one of the SSH keys and trusted by the key
 * it presented the first time a command went there (approved by a person). A host whose key is trusted
 * can be removed from trust: the next command asks about its key again, which is how a changed key is
 * approved. Below, the keys and where they log in, each opening its secret in the permission tree, and
 * Add an SSH key (a sheet; the key goes into nocturn's vault over a private connection only).
 */
@Component({
  selector: 'app-ssh-extension',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonContent,
    IonModal,
    NPageHeader,
    NPageBody,
    NStrip,
    NSectionHead,
    NRow,
    NButton,
    NNote,
    NState,
    NSheet,
    SshKeyForm,
  ],
  template: `
    <n-page-header heading="SSH" [sub]="sub()" back="/app/extensions">
      @if (!conn.connected()) {
        <n-strip kind="offline" label="Offline"><b>No connection.</b> You can read; changes wait.</n-strip>
      } @else if (ssh.error(); as why) {
        <n-strip kind="error" label="Not removed">{{ why }}</n-strip>
      }
    </n-page-header>
    <ion-content>
      <n-page-body>
        <p class="lead">
          Runs commands on your servers. Each logs in with an SSH key you keep, and only to a host whose key you
          trusted the first time.
        </p>
        @if (ssh.loaded()) {
          @if (hosts().length) {
            <n-section-head label="Hosts" [count]="hosts().length + ''" />
            @for (h of hosts(); track h.host) {
              <n-row [name]="h.host" mono [sub]="rowSub(h)" monoSub wrap>
                @if (h.trusted) {
                  <button
                    n-button
                    small
                    kind="destructive"
                    type="button"
                    [disabled]="!conn.connected() || removing() === h.trusted.host"
                    (click)="forget(h.trusted.host)"
                  >
                    Remove
                  </button>
                }
              </n-row>
            }
          } @else {
            <n-state
              kind="empty"
              title="No hosts yet"
              text="Add an SSH key for a server; the first command to it asks you about its host key."
            />
          }

          @if (ssh.keys().length) {
            <n-section-head label="Keys" [count]="ssh.keys().length + ''" />
            @for (k of ssh.keys(); track k.alias) {
              <n-row [name]="name(k)" mono [sub]="keySub(k)" wrap nav (click)="openKey(k)" />
            }
          }
          <div class="add">
            <n-row action name="Add an SSH key" sub="For a user on one or more hosts" interactive (click)="adding.set(true)" />
          </div>
          <n-note tone="info">
            A command runs on a host only while it presents the key trusted here. A changed key is refused; remove the
            old one and the next command asks about the new one.
          </n-note>
        } @else if (failed()) {
          <n-state kind="error" title="Could not load the hosts." text="The server did not answer." (retry)="retry()" />
        } @else if (conn.connected()) {
          <n-state kind="loading" />
        } @else {
          <n-state kind="empty" title="No hosts to show" text="The list arrives when the server is reachable." />
        }
      </n-page-body>
    </ion-content>

    <ion-modal
      [isOpen]="adding()"
      [handle]="false"
      [breakpoints]="sheet.breakpoints"
      [initialBreakpoint]="sheet.initialBreakpoint"
      [cssClass]="sheet.cssClass"
      (didDismiss)="adding.set(false)"
    >
      <ng-template>
        <n-sheet heading="Add an SSH key" label="SSH" dismissLabel="Close" (dismiss)="adding.set(false)">
          <app-ssh-key-form (added)="adding.set(false)" />
        </n-sheet>
      </ng-template>
    </ion-modal>
  `,
  styleUrl: './built-in.scss',
  host: { class: 'ion-page' },
})
export class SshPage {
  protected readonly ssh = inject(SshHostService);
  protected readonly conn = inject(ConnectionService);
  private readonly ws = inject(WorkspaceService);
  private readonly navigator = inject(Navigator);

  protected readonly sheet = sheetOptions();
  protected readonly adding = signal(false);
  /** The host whose trust was taken back; the daemon's list ends it, and so does its refusal. */
  protected readonly removing = signal<string | null>(null);

  protected readonly sub = computed(() => ['Built in', this.ws.activeTitle()].filter(Boolean).join(' · '));
  protected readonly hosts = computed(() => sshHostRows(this.ssh.keys(), this.ssh.hosts()));
  protected readonly name = keyName;

  private readonly wait = stalled(() => this.conn.connected() && !this.ssh.loaded());
  protected readonly failed = this.wait.stalled;

  constructor() {
    effect(() => {
      if (this.ssh.error()) untracked(() => this.removing.set(null));
    });
  }

  protected rowSub(h: ReturnType<typeof sshHostRows>[number]): string {
    return hostSub(h, (iso) => {
      const age = relativeTime(iso, Date.now());
      return age === 'now' ? 'just now' : `${age} ago`;
    });
  }

  protected keySub(k: SSHKey): string {
    return [k.warning ?? k.logins.join(', '), keptIn(k)].filter(Boolean).join(' · ');
  }

  protected openKey(k: SSHKey): void {
    void this.navigator.open(nodeLink(`secret/${k.alias}`).commands);
  }

  protected forget(host: string): void {
    this.removing.set(host);
    this.ssh.forget(host);
  }

  protected retry(): void {
    this.ssh.list();
    this.wait.restart();
  }
}
