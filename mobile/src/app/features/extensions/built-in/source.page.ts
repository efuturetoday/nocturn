import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { AlertController, IonContent, IonModal, NavController } from '@ionic/angular/standalone';
import { ConnectionService } from '../../../core/services/connection.service';
import { SecretSourceService } from '../../../core/services/secret-source.service';
import { WorkspaceService } from '../../../core/services/workspace.service';
import type { SecretSource } from '../../../core/protocol/nocturn-protocol';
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
import { lastSynced, removalNote, sourceCell, syncEvery } from './sources';
import { SourceEditForm } from './source-edit-form';
import { SourceForm } from './source-form';

/**
 * One secret source, a connection of its provider's built-in extension, by its name: how it fares and
 * why, its settings as its provider names them, the items it could not read, and what can be done to
 * it: Sync now, Edit (name, settings and sync, without the credentials; a rename moves the page to the
 * new name), Replace credentials (the add form under the same name) and Remove. Removing takes the
 * source's credentials and every rule on its items, so it asks first; the other sources keep theirs.
 */
@Component({
  selector: 'app-secret-source',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonContent,
    IonModal,
    NPageHeader,
    NPageBody,
    NStrip,
    NState,
    NFact,
    NLed,
    NNote,
    NRow,
    NSectionHead,
    NButton,
    NSheet,
    SourceEditForm,
    SourceForm,
  ],
  template: `
    <n-page-header [heading]="source()?.name ?? 'Secret source'" mono [sub]="sub()" [back]="back()">
      @if (!conn.connected()) {
        <n-strip kind="offline" label="Offline"><b>No connection.</b> Sync, Edit and Remove wait for the server.</n-strip>
      } @else if (sources.error(); as why) {
        <n-strip kind="error" label="Not done">{{ why }}</n-strip>
      }
    </n-page-header>
    <ion-content>
      <n-page-body>
        @if (source(); as s) {
          <div class="facts">
            <n-fact wide label="State" [note]="s.reason">
              <span class="state"><n-led [state]="cell().state" [hollow]="cell().hollow" />{{ cell().word }}</span>
            </n-fact>
            @for (f of settings(); track f.key) {
              <n-fact wide [label]="f.title" [value]="f.value" />
            }
            <n-fact wide label="Sync" [note]="'Last ' + synced(s)">{{ every(s.syncSeconds) }}</n-fact>
            <n-fact wide label="Items" [note]="s.secrets + ' named in the permission tree'">{{ s.items }}</n-fact>
            <n-fact
              wide
              label="Account"
              [note]="s.credentials ? 'Kept in nocturn’s vault; never shown.' : 'Replace the credentials to give it all of them.'"
              >{{ s.credentials ? 'Stored' : 'Incomplete' }}</n-fact
            >
          </div>

          @if (s.skipped?.length) {
            <n-section-head label="Not readable" [count]="s.skipped!.length + ''" />
            @for (k of s.skipped; track k.id) {
              <n-row [name]="k.id" mono [sub]="k.reason" wrap />
            }
            <n-note tone="info">
              These items keep their names and rules until they can be read again. Re-saving one in the store usually
              fixes it.
            </n-note>
          }

          <div class="answer">
            <button
              n-button
              kind="secondary"
              block
              type="button"
              [disabled]="!conn.connected() || busy()"
              (click)="sources.sync(s.name)"
            >
              {{ busy() ? 'Syncing…' : 'Sync now' }}
            </button>
          </div>
          <div class="answer">
            <button
              n-button
              kind="secondary"
              block
              type="button"
              [disabled]="!conn.connected() || !provider()"
              (click)="editing.set(true)"
            >
              Edit
            </button>
          </div>
          <div class="answer">
            <button n-button kind="secondary" block type="button" [disabled]="!provider()" (click)="replacing.set(true)">
              Replace credentials
            </button>
          </div>
          <div class="answer">
            <n-row [name]="'Remove ' + s.name" sub="Asks first; the rules on its items go too">
              <button n-button small kind="destructive" type="button" [disabled]="!conn.connected()" (click)="remove(s)">
                Remove
              </button>
            </n-row>
          </div>
        } @else {
          <n-state
            kind="empty"
            title="No such source"
            text="It was removed, or the list has not arrived. Its extension’s page lists what is configured."
          />
        }
      </n-page-body>
    </ion-content>

    <ion-modal
      [isOpen]="editing() && !!source() && !!provider()"
      [handle]="false"
      [breakpoints]="sheet.breakpoints"
      [initialBreakpoint]="sheet.initialBreakpoint"
      [cssClass]="sheet.cssClass"
      (didDismiss)="editing.set(false)"
    >
      <ng-template>
        <n-sheet heading="Edit source" [label]="source()?.name ?? ''" dismissLabel="Close" (dismiss)="editing.set(false)">
          <app-source-edit-form [source]="source()!" [provider]="provider()!" (saved)="edited($event)" />
        </n-sheet>
      </ng-template>
    </ion-modal>

    <ion-modal
      [isOpen]="replacing() && !!source() && !!provider()"
      [handle]="false"
      [breakpoints]="sheet.breakpoints"
      [initialBreakpoint]="sheet.initialBreakpoint"
      [cssClass]="sheet.cssClass"
      (didDismiss)="replacing.set(false)"
    >
      <ng-template>
        <n-sheet
          heading="Replace credentials"
          [label]="source()?.name ?? ''"
          dismissLabel="Close"
          (dismiss)="replacing.set(false)"
        >
          <app-source-form [provider]="provider()!" [source]="source()" (added)="replacing.set(false)" />
        </n-sheet>
      </ng-template>
    </ion-modal>
  `,
  styleUrl: './built-in.scss',
  host: { class: 'ion-page' },
})
export class SecretSourcePage {
  /** From the route. */
  readonly type = input<string>();
  readonly name = input<string>();

  protected readonly sources = inject(SecretSourceService);
  protected readonly conn = inject(ConnectionService);
  private readonly ws = inject(WorkspaceService);
  private readonly alerts = inject(AlertController);
  private readonly nav = inject(NavController);

  protected readonly source = computed(() => this.sources.sources().find((s) => s.name === this.name()) ?? null);
  protected readonly provider = computed(() => this.sources.provider(this.source()?.type ?? this.type() ?? ''));
  protected readonly busy = computed(() => this.sources.busy().has(this.name() ?? ''));
  protected readonly cell = computed(() => sourceCell(this.source() ?? { state: 'locked' }, this.busy()));
  /** The page it was opened from: its provider's. */
  protected readonly back = computed(() => `/app/extensions/built-in/source/${this.type() ?? ''}`);
  /** The workspace, then what the page is: `MAIN · VAULTWARDEN`. */
  protected readonly sub = computed(() =>
    [this.ws.activeTitle(), this.provider()?.title ?? 'Secret source'].filter(Boolean).join(' · '),
  );
  /** The source's settings in its provider's order, each with the title the provider gives it. */
  protected readonly settings = computed(() => {
    const s = this.source();
    const p = this.provider();
    if (!s) return [];
    const order = p?.settings.order?.length ? p.settings.order : Object.keys(s.settings);
    const keys = [...order, ...Object.keys(s.settings).filter((k) => !order.includes(k))];
    return keys
      .filter((k) => s.settings[k])
      .map((k) => ({ key: k, title: p?.settings.properties[k]?.title || k, value: s.settings[k] }));
  });

  protected readonly every = syncEvery;
  protected readonly sheet = sheetOptions();
  protected readonly replacing = signal(false);
  protected readonly editing = signal(false);
  private removing = false;

  constructor() {
    // Once the removal is answered, the page has nothing left to show: back to its extension.
    effect(() => {
      if (this.removing && this.sources.loaded() && !this.source()) {
        untracked(() => void this.nav.navigateBack(this.back()));
      }
    });
  }

  /** The edit is in: a renamed source's page is under its new name. */
  protected edited(name: string): void {
    this.editing.set(false);
    if (name !== this.name()) {
      void this.nav.navigateForward(['/app/extensions/built-in/source', this.type() ?? '', name], {
        animated: false,
        replaceUrl: true,
      });
    }
  }

  protected synced(s: SecretSource): string {
    return `synced ${lastSynced(s, Date.now())}`;
  }

  protected async remove(s: SecretSource): Promise<void> {
    const yes = await confirmDestructive(this.alerts, {
      header: `Remove ${s.name}?`,
      message: removalNote(s, this.provider()?.title ?? 'the store'),
      confirm: 'Remove',
    });
    if (!yes) return;
    this.removing = true;
    this.sources.remove(s.name);
  }
}
