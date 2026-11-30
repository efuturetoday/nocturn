import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { IonContent, IonModal } from '@ionic/angular/standalone';
import { ConnectionService } from '../../../core/services/connection.service';
import { notPrivate, SecretSourceService } from '../../../core/services/secret-source.service';
import { WorkspaceService } from '../../../core/services/workspace.service';
import { Navigator } from '../../../core/navigation/navigator';
import type { SecretSource } from '../../../core/protocol/nocturn-protocol';
import {
  NLedCell,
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
import { SourceForm } from './source-form';
import { sourceCell, sourceSub } from './sources';

/**
 * A secret-source provider as a built-in extension (Vaultwarden): what it is, and its connections, the
 * sources of the active workspace that are of it, each a row with what it reads and its state, opening
 * its page (sync, edit, replace credentials, remove). The action row adds another in a sheet, its form
 * drawn from the provider's declaration. The page names no provider: its words are the provider's.
 */
@Component({
  selector: 'app-source-provider',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonContent,
    IonModal,
    NPageHeader,
    NPageBody,
    NStrip,
    NSectionHead,
    NRow,
    NLedCell,
    NNote,
    NState,
    NSheet,
    SourceForm,
  ],
  template: `
    <n-page-header [heading]="title()" [sub]="sub()" back="/app/extensions">
      @if (!conn.connected()) {
        <n-strip kind="offline" label="Offline"><b>No connection.</b> You can read; changes wait.</n-strip>
      }
    </n-page-header>
    <ion-content>
      <n-page-body>
        @if (provider(); as p) {
          @if (p.description) {
            <p class="lead">{{ p.description }}</p>
          }
          @if (sources.loaded()) {
            @if (mine().length) {
              <n-section-head label="Sources" [count]="mine().length + ''" />
              @for (s of mine(); track s.name) {
                <n-row [name]="s.name" mono [sub]="rowSub(s)" wrap nav (click)="open(s)">
                  <n-led-cell [state]="cell(s).state" [word]="cell(s).word" [hollow]="cell(s).hollow" />
                </n-row>
              }
            } @else {
              <n-state
                kind="empty"
                title="No sources yet"
                [text]="'Add one, and each item it reads becomes a secret the assistant can be allowed to use, never to read.'"
              />
            }
            <div class="add">
              <n-row
                action
                [name]="'Add ' + p.title"
                [sub]="mine().length ? 'Another one, beside these' : p.description ?? ''"
                interactive
                (click)="adding.set(true)"
              />
            </div>
            @if (!sources.private() && !sources.demo()) {
              <n-note tone="ask"><b>Adding needs a private connection.</b> {{ notPrivateWhy() }}</n-note>
            }
            <n-note tone="info">
              nocturn reads only what a source names. Give it an account of its own that can read just that, so
              taking an item out is how a secret is taken back.
            </n-note>
          } @else if (failed()) {
            <n-state kind="error" title="Could not load the sources." text="The server did not answer." (retry)="retry()" />
          } @else if (conn.connected()) {
            <n-state kind="loading" />
          } @else {
            <n-state kind="empty" title="No sources to show" text="The list arrives when the server is reachable." />
          }
        } @else if (conn.connected()) {
          <n-state kind="loading" />
        } @else {
          <n-state kind="empty" title="Nothing to show yet" text="The page arrives when the server is reachable." />
        }
      </n-page-body>
    </ion-content>

    <ion-modal
      [isOpen]="adding() && !!provider()"
      [handle]="false"
      [breakpoints]="sheet.breakpoints"
      [initialBreakpoint]="sheet.initialBreakpoint"
      [cssClass]="sheet.cssClass"
      (didDismiss)="adding.set(false)"
    >
      <ng-template>
        <n-sheet [heading]="'Add ' + title()" label="Secret source" dismissLabel="Close" (dismiss)="adding.set(false)">
          <app-source-form [provider]="provider()!" (added)="adding.set(false)" />
        </n-sheet>
      </ng-template>
    </ion-modal>
  `,
  styleUrl: './built-in.scss',
  host: { class: 'ion-page' },
})
export class SourceProviderPage {
  /** From the route: the provider's type. */
  readonly type = input<string>();

  protected readonly sources = inject(SecretSourceService);
  protected readonly conn = inject(ConnectionService);
  private readonly ws = inject(WorkspaceService);
  private readonly navigator = inject(Navigator);

  protected readonly sheet = sheetOptions();
  protected readonly adding = signal(false);

  protected readonly provider = computed(() => this.sources.provider(this.type() ?? ''));
  protected readonly title = computed(() => this.provider()?.title ?? 'Secret source');
  protected readonly sub = computed(() => ['Built in', this.ws.activeTitle()].filter(Boolean).join(' · '));
  protected readonly notPrivateWhy = computed(() => notPrivate(this.type() ?? ''));
  /** The workspace's sources of this provider. */
  protected readonly mine = computed(() => this.sources.sources().filter((s) => s.type === this.type()));
  private readonly now = computed(() => (this.sources.sources(), Date.now()));

  private readonly wait = stalled(() => this.conn.connected() && !this.sources.loaded());
  protected readonly failed = this.wait.stalled;

  protected cell(s: SecretSource) {
    return sourceCell(s, this.sources.busy().has(s.name));
  }
  protected rowSub(s: SecretSource): string {
    return sourceSub(s, this.provider(), this.now());
  }

  protected open(s: SecretSource): void {
    void this.navigator.open(['/app/extensions/built-in/source', s.type, s.name]);
  }

  protected retry(): void {
    this.sources.list();
    this.wait.restart();
  }
}
