import { ChangeDetectionStrategy, Component, computed, inject, output, signal } from '@angular/core';
import { McpService } from '../../core/services/mcp.service';
import { freeName, SecretService } from '../../core/services/secret.service';
import { Credential, type SecretPick } from '../../shared/secrets';
import { NButton, NSelect, NSheetFoot, type Choice } from '../../shared/ui';

/** The daemon's own rule for a server name, checked here so a typo is answered by the field that
    holds it. The name becomes a folder, a secret shard key and a tool-name prefix. */
const VALID_NAME = /^[a-z0-9][a-z0-9_-]{0,31}$/;

const AUTH: Choice[] = [
  { value: 'none', label: 'None' },
  { value: 'token', label: 'Token' },
  { value: 'oauth', label: 'Sign-in' },
];

/** The host[:port] an address names, or null while it is not a https URL. */
function hostOf(url: string): string | null {
  try {
    const u = new URL(url.trim());
    return u.protocol === 'https:' && u.host ? u.host.toLowerCase() : null;
  } catch {
    return null;
  }
}

/**
 * Declare an MCP server by its address: name, address, how it authenticates. The body of the sheet
 * on the Extensions page and of the `extensions/add-mcp` page.
 *
 * A token is given through the credential's sheet (`app-credential`, which here only picks): pasted
 * once, only over a private connection, and kept as a new entry of nocturn's vault for the server's
 * host, or one of the owner's secrets that may go there. `mcp.add` carries the alias (a new secret is
 * made first, with `secret.create`), never a value.
 */
@Component({
  selector: 'app-add-mcp-form',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Credential, NButton, NSelect, NSheetFoot],
  template: `
    <label class="field">
      <span class="label">Name</span>
      <input
        type="text"
        placeholder="acme"
        autocapitalize="off"
        autocomplete="off"
        spellcheck="false"
        [value]="name()"
        (input)="name.set($any($event.target).value)"
      />
    </label>
    <label class="field">
      <span class="label">Address</span>
      <input
        type="url"
        placeholder="https://acme.example/mcp"
        autocapitalize="off"
        autocomplete="off"
        spellcheck="false"
        [value]="url()"
        (input)="url.set($any($event.target).value)"
      />
    </label>
    <div class="field">
      <span class="label">Sign-in</span>
      <n-select [options]="choices" [(value)]="auth" label="Sign-in" />
    </div>
    @if (auth() === 'token') {
      <div class="field">
        <span class="label">Token</span>
        <app-credential
          word="Token"
          [title]="name().trim() || 'this server'"
          [hosts]="host() ? [host()!] : []"
          [suggest]="name()"
          [why]="host() ? undefined : 'Your token can be set once the address is a https one.'"
          [(pick)]="pick"
        />
      </div>
    }
    <!-- In a sheet the key stands in its foot; on the page, here. -->
    <ng-template nSheetFoot>
      @if (problem() ?? refused(); as why) {
        <p class="why">{{ why }}</p>
      }
      <button n-button kind="primary" block type="button" [disabled]="problem() !== null" (click)="submit()">
        Add server
      </button>
    </ng-template>
  `,
  styleUrl: './add-mcp-form.scss',
})
export class AddMcpForm {
  private readonly mcp = inject(McpService);
  private readonly secrets = inject(SecretService);

  /** Fires once the server is declared. */
  readonly added = output<void>();

  protected readonly choices = AUTH;
  protected readonly name = signal('');
  protected readonly url = signal('');
  protected readonly auth = signal<string | null>('none');
  /** The token, when it is one: a secret by alias, or a new one to make first. */
  protected readonly pick = signal<SecretPick | null>(null);
  protected readonly host = computed(() => hostOf(this.url()));

  constructor() {
    // A refusal from before this form was opened is not this form's.
    this.secrets.reset();
  }
  /** Why the daemon (or this app, in demo mode or over a connection that is not private) did not make
      the token's secret, the form left open. */
  protected readonly refused = computed(() => {
    const a = this.secrets.action();
    return a.kind === 'refused' ? a.why : null;
  });

  /** What is wrong with the form, in one sentence, or null when it is ready. */
  protected readonly problem = computed<string | null>(() => {
    const name = this.name().trim();
    const url = this.url().trim();
    if (!name || !url) return 'A name and an address are needed.';
    if (!VALID_NAME.test(name)) {
      return 'The name is lowercase letters, digits, - or _, starting with a letter or digit (up to 32).';
    }
    if (!url.startsWith('https://')) return 'The address must be https; a token would otherwise travel in clear.';
    if (this.auth() === 'token' && !this.pick()) return 'Set the token first.';
    return null;
  });

  protected submit(): void {
    if (this.problem() !== null) return;
    const name = this.name().trim();
    const url = this.url().trim();
    const auth = this.auth();
    if (auth !== 'token') {
      this.mcp.add(name, url, auth && auth !== 'none' ? auth : undefined);
      this.added.emit();
      return;
    }
    const pick = this.pick();
    const host = this.host();
    if (!pick || !host) return;
    if ('alias' in pick) {
      this.mcp.add(name, url, undefined, pick.alias);
      this.added.emit();
      return;
    }
    // A new secret first, on the same connection, so the daemon has it when the server names it. Refused
    // here (demo, a connection that is not private) nothing is added, and the foot says why.
    // Named after the server as it is added, whatever it was called when the token was pasted.
    const vault = freeName(name, this.secrets.choices());
    if (!this.secrets.create(vault, pick.value, [host])) return;
    this.mcp.add(name, url, undefined, `vault/${vault}`);
    this.added.emit();
  }
}
