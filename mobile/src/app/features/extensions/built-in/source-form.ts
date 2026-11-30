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
import { notPrivate, SecretSourceService } from '../../../core/services/secret-source.service';
import { FormComponent, type FormSecret, filledValues, formProblems } from '../../../shared/form';
import { NButton, NNote, NSectionHead, NSheetFoot } from '../../../shared/ui';
import { defaultSourceName, sourceSchema, syncDuration, validSourceName } from './sources';

/**
 * Add a source of a provider, drawn from the provider's declaration (`secretsource.providers`): its
 * settings and the source's name and sync through the shared form, then its credentials as write-only
 * fields of the same form. The name is offered from the settings the provider names, the first one
 * free, until the owner types one. Given a `source`, it replaces that source's settings and
 * credentials under the same name instead (Replace credentials on its page), its settings filled in
 * and the credentials blank.
 *
 * The credentials live in this form's signals only while the sheet is open and leave it in the one
 * command that adds the source. The form cannot be sent where the daemon would refuse it (a connection
 * that is not private, demo mode) and says why above the key, which stands in the sheet's foot.
 */
@Component({
  selector: 'app-source-form',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [FormComponent, NButton, NNote, NSectionHead, NSheetFoot],
  template: `
    @if (sources.demo()) {
      <n-note tone="info"><b>Sample data.</b> Nothing typed here is sent anywhere.</n-note>
    } @else if (!sources.private()) {
      <n-note tone="ask"><b>Adding needs a private connection.</b> {{ notPrivateWhy() }}</n-note>
    }
    <app-form [schema]="schema()" [(values)]="values" [showProblems]="tried()" />

    <n-section-head label="Account" />
    @if (replacing()) {
      <p class="lead">
        All of them again, for {{ name() }}. Its secrets keep their names and every rule on them; items it no
        longer reads leave at the next sync.
      </p>
    }
    <app-form [secrets]="secretFields()" [(secretValues)]="creds" />
    <p class="hint">Sent once and kept in nocturn's vault; never shown again.</p>

    @if (refused(); as why) {
      <n-note tone="danger"><b>Not added.</b> {{ why }}</n-note>
    }
    <ng-template nSheetFoot>
      @if (problem(); as why) {
        <p class="why">{{ why }}</p>
      }
      <button n-button kind="primary" block type="button" [disabled]="blocked() || sending()" (click)="submit()">
        @if (replacing()) {
          {{ sending() ? 'Replacing…' : 'Replace credentials' }}
        } @else {
          {{ sending() ? 'Adding…' : 'Add ' + provider().title }}
        }
      </button>
    </ng-template>
  `,
  styleUrl: './built-in.scss',
})
export class SourceForm implements OnInit {
  protected readonly sources = inject(SecretSourceService);

  /** The provider a source is added of. */
  readonly provider = input.required<SourceProvider>();
  /** The source whose settings and credentials this replaces; absent, the form adds a new one. */
  readonly source = input<SecretSource | null>(null);

  /** Fires once the daemon has the source. */
  readonly added = output<void>();

  protected readonly replacing = computed(() => this.source() !== null);
  protected readonly notPrivateWhy = computed(() => notPrivate(this.provider().type));

  /** The settings, the name and the sync, as text. */
  protected readonly values = signal<Record<string, string>>({});
  /** The credentials, by the provider's names. */
  protected readonly creds = signal<Record<string, string>>({});
  /** The owner has typed a name: the offered one stops following the settings. */
  private named = false;
  /** The name last offered, to tell it from one the owner typed. */
  private lastOffered: string | undefined;
  protected readonly tried = signal(false);

  protected readonly schema = computed(() =>
    sourceSchema(this.provider(), { name: !this.replacing(), syncSeconds: this.source()?.syncSeconds }),
  );

  /** The credentials as the form's write-only fields, in the provider's order. */
  protected readonly secretFields = computed<FormSecret[]>(() => {
    const c = this.provider().credentials;
    const names = c.order?.length ? c.order : Object.keys(c.properties);
    return names.map((name) => ({
      name,
      label: c.properties[name]?.title || name,
      hint: c.properties[name]?.description,
      stored: false,
    }));
  });

  /** The source's name: the one replaced, or the one in the form. */
  protected readonly name = computed(() => this.source()?.name ?? (this.values()['name'] ?? '').trim());

  protected readonly sending = computed(() => this.sources.add().kind === 'sending');
  protected readonly refused = computed(() => {
    const a = this.sources.add();
    return a.kind === 'refused' ? a.why : null;
  });

  /** Where the daemon would refuse it whatever is typed. */
  protected readonly blocked = computed(() => this.sources.demo() || !this.sources.private());

  /** What keeps the form from being sent, in one sentence, or null when it is ready. */
  protected readonly problem = computed<string | null>(() => {
    if (this.sources.demo()) return 'Adding a source is unavailable in demo mode.';
    if (!this.sources.private()) return 'This connection cannot carry the credentials.';
    if (!this.tried()) return null;
    if (Object.keys(formProblems(this.schema(), this.values())).length) return 'Some fields above need a look.';
    const name = this.name();
    if (!validSourceName(name)) {
      return 'The name takes lower-case letters, digits and hyphens, at most 32, and is not “vault” or “ext”.';
    }
    if (!this.replacing() && this.sources.sources().some((s) => s.name === name)) {
      return `A source named ${name} exists. Name this one otherwise, or replace that one’s credentials from its page.`;
    }
    const missing = this.secretFields().find((f) => !(this.creds()[f.name] ?? ''));
    if (missing) return `${missing.label} is needed.`;
    return null;
  });

  constructor() {
    this.sources.resetAdd();
    // The offered name follows the settings, the first free one, until the owner types their own.
    effect(() => {
      const v = this.values();
      if (this.replacing()) return;
      untracked(() => {
        if (this.named) return;
        if (v['name'] !== undefined && v['name'] !== this.lastOffered) {
          this.named = true;
          return;
        }
        const offered = this.offeredName(v);
        if (v['name'] === offered) return;
        this.lastOffered = offered;
        this.values.set({ ...v, name: offered });
      });
    });
    effect(() => {
      if (this.sources.add().kind !== 'added') return;
      untracked(() => {
        this.creds.set({});
        this.sources.resetAdd();
        this.added.emit();
      });
    });
  }

  ngOnInit(): void {
    const s = this.source();
    if (!s) return;
    this.values.set({ ...s.settings, sync: syncDuration(s.syncSeconds) });
  }

  /** The default name from the settings, with the first free suffix; none before they say anything. */
  private offeredName(v: Record<string, string>): string {
    if (!(this.provider().nameFrom ?? []).some((k) => (v[k] ?? '').trim())) return '';
    const base = defaultSourceName(this.provider(), v);
    const taken = new Set(this.sources.sources().map((s) => s.name));
    let name = base;
    for (let i = 2; taken.has(name); i++) name = `${base}-${i}`;
    return name;
  }

  protected submit(): void {
    this.tried.set(true);
    if (this.blocked() || this.problem() !== null) return;
    const settings = filledValues(this.values());
    const sync = settings['sync'];
    delete settings['sync'];
    delete settings['name'];
    this.sources.addSource({
      type: this.provider().type,
      name: this.name(),
      replace: this.replacing() || undefined,
      settings,
      sync,
      credentials: { ...this.creds() },
    });
  }
}
