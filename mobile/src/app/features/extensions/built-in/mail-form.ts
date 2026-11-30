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
import type { FormSchema, Mailbox } from '../../../core/protocol/nocturn-protocol';
import { MailService, NOT_PRIVATE_MAIL } from '../../../core/services/mail.service';
import { FormComponent, type FormSecret, filledValues, formProblems } from '../../../shared/form';
import { NButton, NNote, NSheetFoot } from '../../../shared/ui';

/** The mailbox's account, as the shared form draws it. */
function schema(editing: boolean): FormSchema {
  const servers = editing ? 'host:port.' : 'host:port; found from the address when left empty.';
  return {
    type: 'object',
    properties: {
      user: { type: 'string', title: 'Address', description: 'The login, usually the address itself.', maxLength: 254 },
      from: { type: 'string', title: 'Sends as', description: 'Left empty, the address.', maxLength: 254 },
      imap: { type: 'string', title: 'IMAP server', description: servers, maxLength: 260 },
      smtp: { type: 'string', title: 'SMTP server', description: servers, maxLength: 260 },
    },
    required: editing ? ['user', 'imap', 'smtp'] : ['user'],
    order: ['user', 'from', 'imap', 'smtp'],
  };
}

/**
 * Set up the workspace's mailbox, or edit it: its address, the address it sends as, its servers, and
 * its password through the shared form (the password a write-only field). The daemon logs in to both
 * servers before it writes anything, so a mailbox that does not work is never kept. Editing leaves the
 * password empty to keep the stored one, and may then go over any connection; a password goes only
 * over a private one, once.
 */
@Component({
  selector: 'app-mail-form',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [FormComponent, NButton, NNote, NSheetFoot],
  template: `
    @if (needsPrivate()) {
      <n-note tone="ask"><b>A password needs a private connection.</b> {{ notPrivate }}</n-note>
    }
    <app-form [schema]="schema()" [(values)]="values" [showProblems]="tried()" />
    <app-form [secrets]="secretFields()" [(secretValues)]="password" />
    <p class="hint">
      @if (mailbox()) {
        Left empty, the stored password stays.
      } @else {
        Kept in nocturn's vault for both servers; never shown again.
      }
    </p>

    @if (refused(); as why) {
      <n-note tone="danger"><b>Not saved.</b> {{ why }}</n-note>
    }
    <ng-template nSheetFoot>
      @if (problem(); as why) {
        <p class="why">{{ why }}</p>
      }
      <button n-button kind="primary" block type="button" [disabled]="sending()" (click)="submit()">
        @if (mailbox()) {
          {{ sending() ? 'Logging in…' : 'Save' }}
        } @else {
          {{ sending() ? 'Logging in…' : 'Set up the mailbox' }}
        }
      </button>
    </ng-template>
  `,
  styleUrl: './built-in.scss',
})
export class MailForm implements OnInit {
  protected readonly mail = inject(MailService);

  /** The mailbox edited; absent, the form sets one up. */
  readonly mailbox = input<Mailbox | null>(null);

  /** Fires once the daemon has it. */
  readonly saved = output<void>();

  protected readonly notPrivate = NOT_PRIVATE_MAIL;
  protected readonly values = signal<Record<string, string>>({});
  protected readonly password = signal<Record<string, string>>({});
  protected readonly tried = signal(false);

  protected readonly schema = computed(() => schema(this.mailbox() !== null));
  protected readonly secretFields = computed<FormSecret[]>(() => [
    { name: 'password', label: 'Password', stored: !!this.mailbox()?.imapPassword },
  ]);

  private readonly typed = computed(() => (this.password()['password'] ?? '') !== '');
  /** A password is (or must be) typed where it cannot be sent. */
  protected readonly needsPrivate = computed(
    () => !this.mail.demo() && !this.mail.private() && (this.typed() || this.mailbox() === null),
  );

  protected readonly sending = computed(() => this.mail.setupState().kind === 'sending');
  protected readonly refused = computed(() => {
    const s = this.mail.setupState();
    return s.kind === 'refused' ? s.why : null;
  });

  /** What keeps the form from being sent, in one sentence, or null. */
  protected readonly problem = computed<string | null>(() => {
    if (!this.tried()) return null;
    if (Object.keys(formProblems(this.schema(), this.values())).length) return 'Some fields above need a look.';
    if (!this.mailbox() && !this.typed()) return 'The mailbox’s password is needed to set it up.';
    if (this.typed() && this.mail.demo()) return 'Sample data keeps no passwords.';
    if (this.typed() && !this.mail.private()) return 'This connection cannot carry the password.';
    return null;
  });

  constructor() {
    this.mail.resetSetup();
    effect(() => {
      if (this.mail.setupState().kind !== 'done') return;
      untracked(() => {
        this.password.set({});
        this.mail.resetSetup();
        this.saved.emit();
      });
    });
  }

  ngOnInit(): void {
    const m = this.mailbox();
    if (m) this.values.set({ user: m.user, from: m.from === m.user ? '' : m.from, imap: m.imap, smtp: m.smtp });
  }

  protected submit(): void {
    this.tried.set(true);
    if (this.problem() !== null) return;
    const v = filledValues(this.values());
    this.mail.setup({
      user: v['user'] ?? '',
      from: v['from'],
      imap: v['imap'],
      smtp: v['smtp'],
      password: this.password()['password'] || undefined,
    });
  }
}
