import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { AlertController, IonContent, NavController } from '@ionic/angular/standalone';
import { ConnectionService } from '../../core/services/connection.service';
import { WorkspaceService } from '../../core/services/workspace.service';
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

/**
 * One workspace: its title (edited in place), its folder name with the reason it does not change,
 * Make active and Delete. Its own route, `settings/workspaces/:name`, pushed from the list.
 *
 * Nothing is optimistic: the daemon broadcasts the new set, and a refusal (a device without
 * `manage`) comes back as an error toast, because the device class is never on the wire.
 */
@Component({
  selector: 'app-workspace',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonContent, NPageHeader, NPageBody, NStrip, NState, NFact, NButton, NNote, NRow],
  template: `
    <n-page-header [heading]="w()?.title ?? 'Workspace'" sub="Household" back="/app/settings/workspaces">
      @if (!conn.connected()) {
        <n-strip kind="offline" label="Offline"><b>No connection.</b> Changes wait for the server.</n-strip>
      }
    </n-page-header>
    <ion-content>
      <n-page-body>
        @if (w(); as w) {
          <form class="form" (submit)="save($event)" novalidate>
            <label class="field">
              <span class="cap">Title</span>
              <input
                type="text"
                name="title"
                autocomplete="off"
                [value]="draft() ?? w.title"
                (input)="draft.set($any($event.target).value)"
              />
              <span class="help">The label on screen. Leave it empty to show the name again.</span>
            </label>
            @if (changed()) {
              <button n-button kind="primary" block type="submit" [disabled]="!conn.connected()">Save title</button>
            }
          </form>

          <div class="facts">
            <n-fact label="Name" [note]="'The folder on disk and the address on every command, and the input to this workspace’s vault key. It never changes.'">{{
              w.name
            }}</n-fact>
            <n-fact label="State">{{ isActive() ? 'Active' : 'Not active' }}{{ w.default ? ' · default' : '' }}</n-fact>
          </div>

          <div class="answer stack">
            @if (!isActive()) {
              <button n-button kind="secondary" block type="button" (click)="makeActive()">Make active</button>
            }
            @if (w.default) {
              <n-note tone="info">The default workspace is created again at start-up, so it cannot be deleted.</n-note>
            } @else {
              <n-row name="Delete workspace" sub="Moved to the trash folder; asks first">
                <button n-button small kind="destructive" type="button" [disabled]="!conn.connected()" (click)="remove()">
                  Delete
                </button>
              </n-row>
            }
          </div>
        } @else {
          <n-state kind="empty" title="No such workspace" text="It was deleted, or the list has not arrived." />
        }
      </n-page-body>
    </ion-content>
  `,
  styleUrl: './workspaces.page.scss',
  host: { class: 'ion-page' },
})
export class WorkspacePage {
  readonly name = input.required<string>();

  protected readonly store = inject(WorkspaceService);
  protected readonly conn = inject(ConnectionService);
  private readonly alerts = inject(AlertController);
  private readonly nav = inject(NavController);

  protected readonly draft = signal<string | null>(null);

  protected readonly w = computed(() => this.store.workspaces().find((x) => x.name === this.name()) ?? null);
  protected readonly isActive = computed(() => this.store.active() === this.name());
  protected readonly changed = computed(
    () => this.draft() !== null && this.draft()!.trim() !== (this.w()?.title ?? ''),
  );

  protected save(e: Event): void {
    e.preventDefault();
    const d = this.draft();
    if (d === null) return;
    this.store.rename(this.name(), d.trim());
    this.draft.set(null);
  }

  protected makeActive(): void {
    void this.store.setActive(this.name());
  }

  /**
   * Remove a workspace, behind a confirmation that says what actually happens: the daemon moves the
   * directory to a trash folder rather than deleting it, so "permanently deleted" would be a lie.
   */
  protected async remove(): Promise<void> {
    const w = this.w();
    if (!w) return;
    const yes = await confirmDestructive(this.alerts, {
      header: `Delete ${w.title}?`,
      message:
        `It is moved to the trash folder beside your workspaces — its chats, notes and vault stay ` +
        `on disk under ${w.name}. Nocturn stops serving it immediately.`,
      confirm: 'Delete',
    });
    if (!yes) return;
    this.store.remove(w.name);
    void this.nav.navigateBack('/app/settings/workspaces');
  }
}
