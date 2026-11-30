import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  type OnInit,
  output,
  signal,
  untracked,
} from '@angular/core';
import type { SecretSource, SourceProvider } from '../../../core/protocol/nocturn-protocol';
import { type SecretSourceEdit, SecretSourceService } from '../../../core/services/secret-source.service';
import { FormComponent, formProblems } from '../../../shared/form';
import { NButton, NFact, NNote, NSheetFoot } from '../../../shared/ui';
import { sourceSchema, syncDuration, validSourceName } from './sources';

/**
 * Edit a secret source without its credentials: its name, its settings and how often it syncs, drawn
 * from its provider's declaration through the shared form. The body of the Edit sheet on a source's
 * page; its key stands in the sheet's foot.
 *
 * The credentials stay in nocturn's vault and are not asked: nothing here carries one, so it may be
 * sent over any connection. The settings the provider pins to the credentials (a Vaultwarden's server)
 * are shown, not edited: a new one is Replace credentials. A new name keeps the source's secrets' names
 * and every rule on them.
 */
@Component({
  selector: 'app-source-edit-form',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [FormComponent, NButton, NFact, NNote, NSheetFoot],
  template: `
    @if (pinned().length) {
      <div class="facts">
        @for (p of pinned(); track p.key) {
          <n-fact
            wide
            [label]="p.title"
            [value]="p.value"
            note="Issued the credentials: a new one is Replace credentials."
          />
        }
      </div>
    }
    <app-form [schema]="schema()" [(values)]="values" [showProblems]="tried()" />

    @if (refused(); as why) {
      <n-note tone="danger"><b>Not saved.</b> {{ why }}</n-note>
    }
    <ng-template nSheetFoot>
      @if (problem(); as why) {
        <p class="why">{{ why }}</p>
      }
      <button n-button kind="primary" block type="button" [disabled]="sending() || !changed()" (click)="submit()">
        {{ sending() ? 'Saving…' : 'Save' }}
      </button>
    </ng-template>
  `,
  styleUrl: './built-in.scss',
})
export class SourceEditForm implements OnInit {
  protected readonly sources = inject(SecretSourceService);

  /** The source edited, and its provider. */
  readonly source = input.required<SecretSource>();
  readonly provider = input.required<SourceProvider>();

  /** Fires with the source's name once the daemon has the edit. */
  readonly saved = output<string>();

  protected readonly values = signal<Record<string, string>>({});
  protected readonly tried = signal(false);

  protected readonly schema = computed(() =>
    sourceSchema(this.provider(), {
      name: true,
      syncSeconds: this.source().syncSeconds,
      fixed: this.provider().pinned ?? [],
    }),
  );

  /** The settings shown and not edited, with their titles. */
  protected readonly pinned = computed(() =>
    (this.provider().pinned ?? []).map((key) => ({
      key,
      title: this.provider().settings.properties[key]?.title || key,
      value: this.source().settings[key] ?? '',
    })),
  );

  protected readonly sending = computed(() => this.sources.update().kind === 'sending');
  protected readonly refused = computed(() => {
    const u = this.sources.update();
    return u.kind === 'refused' ? u.why : null;
  });

  /** What the edit changes: only what differs from the source. */
  protected readonly edit = computed<SecretSourceEdit>(() => {
    const s = this.source();
    const v = this.values();
    const e: SecretSourceEdit = {};
    const name = (v['name'] ?? '').trim();
    if (name !== s.name) e.newName = name;
    const sync = v['sync'];
    if (sync && sync !== syncDuration(s.syncSeconds)) e.sync = sync;
    const settings: Record<string, string> = {};
    for (const key of Object.keys(this.provider().settings.properties)) {
      if ((this.provider().pinned ?? []).includes(key)) continue;
      const now = (v[key] ?? '').trim();
      if (now !== (s.settings[key] ?? '')) settings[key] = now;
    }
    if (Object.keys(settings).length) e.settings = settings;
    return e;
  });
  protected readonly changed = computed(() => Object.keys(this.edit()).length > 0);

  /** What keeps the edit from being sent, in one sentence, or null. */
  protected readonly problem = computed<string | null>(() => {
    if (!this.tried()) return null;
    if (Object.keys(formProblems(this.schema(), this.values())).length) return 'Some fields above need a look.';
    const name = (this.values()['name'] ?? '').trim();
    if (!validSourceName(name)) {
      return 'The name takes lower-case letters, digits and hyphens, at most 32, and is not “vault” or “ext”.';
    }
    if (name !== this.source().name && this.sources.sources().some((s) => s.name === name)) {
      return `A source named ${name} exists.`;
    }
    return null;
  });

  constructor() {
    this.sources.resetUpdate();
    effect(() => {
      if (this.sources.update().kind !== 'added') return;
      untracked(() => {
        this.sources.resetUpdate();
        this.saved.emit((this.values()['name'] ?? '').trim());
      });
    });
  }

  ngOnInit(): void {
    const s = this.source();
    this.values.set({ ...s.settings, name: s.name, sync: syncDuration(s.syncSeconds) });
  }

  protected submit(): void {
    this.tried.set(true);
    if (this.problem() !== null || !this.changed()) return;
    this.sources.updateSource(this.source().name, this.edit());
  }
}
