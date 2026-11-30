import { ChangeDetectionStrategy, Component, computed, effect, inject, output, signal, untracked } from '@angular/core';
import type { FormSchema } from '../../../core/protocol/nocturn-protocol';
import { NOT_PRIVATE_VALUE, SecretService, VAULT_NAME } from '../../../core/services/secret.service';
import { FormComponent, formProblems } from '../../../shared/form';
import { NButton, NNote, NSheetFoot } from '../../../shared/ui';
import { looksLikeKey, parseHosts, validHost } from './ssh';

/** What an SSH key is made with besides its private key, as the shared form draws it. */
const SCHEMA: FormSchema = {
  type: 'object',
  properties: {
    hosts: {
      type: 'string',
      title: 'Hosts',
      description: 'Where it logs in: names or addresses, a port after a colon, separated by commas.',
    },
    user: { type: 'string', title: 'User', description: 'The account it logs in as on each host.', maxLength: 64 },
    name: {
      type: 'string',
      title: 'Name',
      description: 'Its secret is vault/<name>. Lower-case letters, digits, dots, hyphens.',
      maxLength: 64,
    },
  },
  required: ['hosts', 'user', 'name'],
  order: ['hosts', 'user', 'name'],
};

/**
 * Add an SSH key to the SSH extension: the hosts it logs in to, the user, its name in nocturn's vault,
 * and its private key, pasted (unencrypted, OpenSSH or PEM). It becomes the secret vault/<name>, used by
 * ssh_exec and never in a request; the host key of each host is asked about at the first command, as
 * always. The key is masked until shown, lives in this form only while the sheet is open, and leaves
 * it once, over a private connection only (`secret.create` with its user).
 */
@Component({
  selector: 'app-ssh-key-form',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [FormComponent, NButton, NNote, NSheetFoot],
  template: `
    @if (secrets.demo()) {
      <n-note tone="info"><b>Sample data.</b> Nothing typed here is sent anywhere.</n-note>
    } @else if (!secrets.private()) {
      <n-note tone="ask"><b>Adding a key needs a private connection.</b> {{ notPrivate }}</n-note>
    }
    <app-form [schema]="schema" [(values)]="values" [showProblems]="tried()" />
    <div class="field">
      <span class="label"
        >Private key
        <button type="button" class="reveal" [attr.aria-pressed]="shown()" (click)="shown.set(!shown())">
          {{ shown() ? 'Hide' : 'Show' }}
        </button></span
      >
      <textarea
        [class.masked]="!shown()"
        rows="6"
        placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
        autocapitalize="off"
        autocomplete="off"
        spellcheck="false"
        data-1p-ignore
        data-lpignore="true"
        data-bwignore
        [value]="key()"
        aria-label="Private key"
        (input)="key.set($any($event.target).value)"
      ></textarea>
    </div>
    <p class="hint">Kept in nocturn's vault and used only to log in to these hosts; never shown again.</p>

    @if (refused(); as why) {
      <n-note tone="danger"><b>Not added.</b> {{ why }}</n-note>
    }
    <ng-template nSheetFoot>
      @if (problem(); as why) {
        <p class="why">{{ why }}</p>
      }
      <button n-button kind="primary" block type="button" [disabled]="blocked() || sending()" (click)="submit()">
        {{ sending() ? 'Adding…' : 'Add SSH key' }}
      </button>
    </ng-template>
  `,
  styleUrl: './built-in.scss',
})
export class SshKeyForm {
  protected readonly secrets = inject(SecretService);

  /** Fires once the daemon has the key. */
  readonly added = output<void>();

  protected readonly schema = SCHEMA;
  protected readonly notPrivate = NOT_PRIVATE_VALUE;
  protected readonly values = signal<Record<string, string>>({});
  protected readonly key = signal('');
  protected readonly shown = signal(false);
  protected readonly tried = signal(false);

  protected readonly sending = computed(() => this.secrets.action().kind === 'sending');
  protected readonly refused = computed(() => {
    const a = this.secrets.action();
    return a.kind === 'refused' ? a.why : null;
  });
  protected readonly blocked = computed(() => this.secrets.demo() || !this.secrets.private());

  /** What keeps the key from being added, in one sentence, or null. */
  protected readonly problem = computed<string | null>(() => {
    if (this.secrets.demo()) return 'Adding a key is unavailable in demo mode.';
    if (!this.secrets.private()) return 'This connection cannot carry the key.';
    if (!this.tried()) return null;
    if (Object.keys(formProblems(this.schema, this.values())).length) return 'Some fields above need a look.';
    const bad = parseHosts(this.values()['hosts'] ?? '').find((h) => !validHost(h));
    if (bad) return `${bad} is not a host name or address.`;
    if (!VAULT_NAME.test((this.values()['name'] ?? '').trim())) {
      return 'The name takes lower-case letters, digits, dots, underscores and hyphens.';
    }
    if (!looksLikeKey(this.key())) return 'Paste the private key, from its BEGIN line to its END line.';
    return null;
  });

  constructor() {
    this.secrets.reset();
    effect(() => {
      const a = this.secrets.action();
      if (a.kind !== 'done' || a.consumer) return;
      untracked(() => {
        this.key.set('');
        this.secrets.reset();
        this.added.emit();
      });
    });
  }

  protected submit(): void {
    this.tried.set(true);
    if (this.blocked() || this.problem() !== null) return;
    const v = this.values();
    this.secrets.createSshKey(
      (v['name'] ?? '').trim(),
      this.key().trim(),
      (v['user'] ?? '').trim(),
      parseHosts(v['hosts'] ?? ''),
    );
  }
}
