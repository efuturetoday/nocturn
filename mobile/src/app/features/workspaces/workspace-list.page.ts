import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { IonContent, IonModal } from '@ionic/angular/standalone';
import { ConnectionService } from '../../core/services/connection.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { NButton, NLedCell, NPageHeader, NPageBody, NRow, NSectionHead, NSheet, NState, NStrip } from '../../shared/ui';
import { stalled } from '../../shared/stalled';
import { NAME_RULE, nameProblem } from './workspace-name';
import { Navigator } from '../../core/navigation/navigator';

/**
 * Workspaces, pushed from Settings. A row opens the workspace's page (its own route,
 * `settings/workspaces/:name`, so the push transition carries a page of its own); New workspace is a sheet with two labelled fields
 * and the rule shown in the field that breaks it.
 *
 * The page exists to make one distinction visible: the row's TITLE is a label, the small name under
 * it is the identity (the folder, the input to the vault key, the address on every command).
 */
@Component({
  selector: 'app-workspace-list',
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
    NState,
    NSheet,
    NButton,
  ],
  template: `
      <n-page-header heading="Workspaces" sub="Household" back="/app/settings">
        @if (!conn.connected()) {
          <n-strip kind="offline" label="Offline"><b>No connection.</b> You can read; changes wait.</n-strip>
        }
      </n-page-header>
      <ion-content>
        <n-page-body>
          @if (store.workspaces().length) {
            <n-section-head label="Workspaces" [count]="store.workspaces().length" />
            @for (w of store.workspaces(); track w.name) {
              <n-row
                [name]="w.title || w.name"
                [mono]="!w.title || w.title === w.name"
                [sub]="w.title && w.title !== w.name ? w.name : undefined"
                monoSub
                nav
                (click)="open(w.name)"
              >
                @if (w.name === store.active()) {
                  <n-led-cell state="allow" word="Active" />
                } @else if (w.default) {
                  <span>default</span>
                }
              </n-row>
            }
            <n-row action name="New workspace" interactive (click)="create()" />
          } @else if (failed()) {
            <n-state
              kind="error"
              title="Could not load the workspaces."
              text="The server did not answer."
              (retry)="retry()"
            />
          } @else if (conn.connected()) {
            <n-state kind="loading" />
          } @else {
            <n-state kind="empty" title="No workspaces to show" text="The list arrives when the server is reachable." />
          }
        </n-page-body>
      </ion-content>

      <ion-modal
        [isOpen]="creating()"
        (didDismiss)="close()"
        [handle]="false"
        [breakpoints]="[0, 1]"
        [initialBreakpoint]="1"
        cssClass="n-sheet"
      >
        <ng-template>
          <n-sheet heading="New workspace" dismissLabel="Close" (dismiss)="close()">
            <form class="form" (submit)="submit($event)" novalidate>
              <label class="field" [class.bad]="shownProblem()">
                <span class="cap">Name</span>
                <input
                  type="text"
                  name="name"
                  autocomplete="off"
                  autocapitalize="none"
                  spellcheck="false"
                  placeholder="work"
                  [value]="name()"
                  (input)="name.set($any($event.target).value)"
                  [attr.aria-invalid]="shownProblem() ? 'true' : null"
                  aria-describedby="name-help"
                />
                <span class="help" id="name-help">{{ shownProblem() ?? rule }}</span>
              </label>
              <label class="field">
                <span class="cap">Display name</span>
                <input
                  type="text"
                  name="title"
                  autocomplete="off"
                  placeholder="Work (optional)"
                  [value]="title()"
                  (input)="title.set($any($event.target).value)"
                />
                <span class="help">A label. It can change any time; the name cannot.</span>
              </label>
              <div class="answer">
                <button n-button kind="primary" block type="submit" [disabled]="!conn.connected()">Create</button>
              </div>
            </form>
          </n-sheet>
        </ng-template>
      </ion-modal>
  `,
  styleUrl: './workspaces.page.scss',
  host: { class: 'ion-page' },
})
export class WorkspaceListPage {
  protected readonly store = inject(WorkspaceService);
  protected readonly conn = inject(ConnectionService);
  private readonly navigator = inject(Navigator);

  protected readonly rule = NAME_RULE;
  protected readonly creating = signal(false);
  protected readonly name = signal('');
  protected readonly title = signal('');
  private readonly refused = signal(false);

  private readonly taken = computed(() => this.store.workspaces().map((w) => w.name));
  private readonly problem = computed(() => nameProblem(this.name(), this.taken()));
  /** Shown once a Create was refused, and then live while the field is corrected. */
  protected readonly shownProblem = computed(() => (this.refused() ? this.problem() : null));

  private readonly wait = stalled(() => this.conn.connected() && !this.store.workspaces().length);
  protected readonly failed = this.wait.stalled;

  protected open(name: string): void {
    void this.navigator.open(['/app/settings/workspaces', name]);
  }

  protected create(): void {
    this.name.set('');
    this.title.set('');
    this.refused.set(false);
    this.creating.set(true);
  }

  protected close(): void {
    this.creating.set(false);
  }

  protected submit(e: Event): void {
    e.preventDefault();
    if (this.problem()) {
      this.refused.set(true);
      return;
    }
    this.store.create(this.name().trim(), this.title().trim() || undefined);
    this.close();
  }

  protected retry(): void {
    this.store.list();
    this.wait.restart();
  }
}
