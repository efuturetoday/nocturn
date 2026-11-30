import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  model,
  output,
  signal,
  untracked,
} from '@angular/core';
import { IonModal } from '@ionic/angular/standalone';
import { cliCommand, fits, freeName, NOT_PRIVATE_VALUE, SecretService } from '../../core/services/secret.service';
import { SecretSourceService } from '../../core/services/secret-source.service';
import { LibraryService } from '../../core/services/library.service';
import { ConnectionService } from '../../core/services/connection.service';
import type { SecretChoice } from '../../core/protocol/nocturn-protocol';
import { NButton, NLed, NNote, NRow, NSectionHead, NSheet, sheetOptions } from '../ui';
import {
  choiceName,
  choiceWhere,
  credentialState,
  nounOf,
  phraseOf,
  type CredentialState,
  type SecretPick,
} from './credential.model';

/**
 * A consumer's credential (ADR-28, model rule 2): an MCP server's token, a plugin's key. The one way
 * it is given anywhere in the app. It is a line where its owner shows it (the value of a fact, under
 * a field's label): an LED with how it stands (`■ missing`, `■ set`, `■ Portainer API`), where its
 * value comes from under it (`nocturn’s vault`, `Vaultwarden · vault-home`), and one small key,
 * `Set token` or `Change`, which opens its sheet.
 *
 * The sheet is the common case first: a masked field to paste the value into and `Save token`, which
 * makes an entry of nocturn's vault for the consumer's hosts (named by itself, never asked) and gives
 * it to the consumer. Below, only when there are any, the secrets the owner keeps that may go to those
 * hosts, each by the name its source gives it; a tap uses it at once. Nothing that may not go there is
 * shown. Over a connection that is not private the field is closed, says why and gives the terminal's
 * command instead; the kept ones still work.
 *
 * With a `consumer` (`<extension>[/<credential>]`, an MCP server by its name) the sheet gives it the
 * secret itself and closes once the daemon has. Without one (a server not declared yet) it only picks:
 * `pick` is what the form that holds it sends along, and the line shows that.
 */
@Component({
  selector: 'app-credential',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonModal, NButton, NLed, NNote, NRow, NSectionHead, NSheet],
  template: `
    <div class="line">
      <span class="state">
        <span class="word"><n-led [state]="state().led" />{{ state().word }}</span>
        @if (state().where; as w) {
          <span class="where">{{ w }}</span>
        }
      </span>
      <button n-button small type="button" [disabled]="!canSet()" (click)="open.set(true)">
        {{ isSet() ? 'Change' : 'Set ' + noun() }}
      </button>
    </div>
    @if (why(); as w) {
      <p class="why">{{ w }}</p>
    }

    <ion-modal
      [isOpen]="open()"
      [handle]="false"
      [breakpoints]="sheet.breakpoints"
      [initialBreakpoint]="sheet.initialBreakpoint"
      [cssClass]="sheet.cssClass"
      (willPresent)="opened()"
      (didDismiss)="close()"
    >
      <ng-template>
        <n-sheet [heading]="heading()" [ident]="hostWords()" dismissLabel="Close" (dismiss)="close()">
          <div class="paste" [class.closed]="!canType()">
            <input
              [type]="shown() ? 'text' : 'password'"
              autocapitalize="off"
              autocomplete="off"
              spellcheck="false"
              [placeholder]="'Paste the ' + phrase()"
              [attr.aria-label]="'Paste the ' + phrase()"
              [disabled]="!canType()"
              [value]="value()"
              (input)="value.set($any($event.target).value)"
              (keydown.enter)="save()"
            />
            <button
              type="button"
              class="reveal"
              [disabled]="!canType()"
              [attr.aria-pressed]="shown()"
              (click)="shown.set(!shown())"
            >
              {{ shown() ? 'Hide' : 'Show' }}
            </button>
          </div>
          @if (notPrivate()) {
            <p class="quiet">{{ notPrivateWhy }} Run this on the machine nocturn runs on, then use it below:</p>
            <p class="cli">
              <code>{{ cli() }}</code>
            </p>
          } @else {
            <p class="quiet">Kept in nocturn’s vault and sent only to {{ hostWords() }}.</p>
          }
          @if (refused(); as why) {
            <n-note tone="danger" class="refused">{{ why }}</n-note>
          }
          @if (kept().length) {
            <n-section-head label="Or use one you keep" />
            @for (k of kept(); track k.alias) {
              <n-row
                [interactive]="!sending()"
                [name]="k.name"
                [sub]="k.where"
                [attr.aria-label]="'Use ' + k.name + ', ' + k.where"
                (click)="use(k.alias)"
              >
                @if (k.alias === current()) {
                  in use
                }
              </n-row>
            }
          }
          <div foot>
            <button n-button kind="primary" block type="button" [disabled]="!ready()" (click)="save()">
              {{ sending() === 'save' ? 'Saving…' : 'Save ' + noun() }}
            </button>
          </div>
        </n-sheet>
      </ng-template>
    </ion-modal>
  `,
  styleUrl: './credential.scss',
})
export class Credential {
  protected readonly secrets = inject(SecretService);
  private readonly sources = inject(SecretSourceService);
  private readonly library = inject(LibraryService);
  private readonly conn = inject(ConnectionService);

  /** What the consumer calls it: `Token` for an MCP bearer, a credential's declared label. */
  readonly word = input.required<string>();
  /** Whose it is, as the sheet's head names it: "Token for portainer". */
  readonly title = input.required<string>();
  /** The hosts the consumer sends it to; a kept secret is offered when it may go to all of them. */
  readonly hosts = input.required<readonly string[]>();
  /** Who is given it, when it exists already; without one the sheet only picks (`pick`). */
  readonly consumer = input<string>();
  /** The alias of the secret it points at now. */
  readonly current = input<string>();
  /** A value is kept with the consumer itself (no alias): set on the machine nocturn runs on. */
  readonly set = input(false);
  /** The secret it points at cannot be used for it. */
  readonly unusable = input(false);
  /** Why it cannot be set from here now (its host is not known yet), shown under the line. */
  readonly why = input<string>();
  /** The words a new vault entry's name is made of (the consumer's own name). */
  readonly suggest = input<string>('');

  /** The sheet is open; the owner's own "left to do" row opens it as the key does. */
  readonly open = model(false);
  /** Without a consumer: what was picked, for the form that holds it. */
  readonly pick = model<SecretPick | null>(null);
  /** With a consumer: the daemon gave it the secret (its alias). */
  readonly done = output<string>();

  protected readonly sheet = sheetOptions();
  protected readonly notPrivateWhy = NOT_PRIVATE_VALUE;
  protected readonly value = signal('');
  protected readonly shown = signal(false);
  /** What this credential sent that the service tracks: a save or a use; null when nothing. */
  private readonly mine = signal<'save' | 'use' | null>(null);

  protected readonly phrase = computed(() => phraseOf(this.word()));
  protected readonly noun = computed(() => nounOf(this.word()));
  protected readonly heading = computed(() => `${this.word()} for ${this.title()}`);
  protected readonly hostWords = computed(() => this.hosts().join(', '));

  private readonly where = (c: SecretChoice): string =>
    choiceWhere(
      c,
      this.sources.sources().map((s) => ({ name: s.name, title: this.sources.provider(s.type)?.title ?? s.type })),
      (ext) => this.library.catalog()?.entries.find((e) => e.id === ext)?.title ?? ext,
    );

  /** How it stands: what the consumer has, or, without one, what was picked. */
  protected readonly state = computed<CredentialState>(() => {
    if (!this.consumer()) {
      const p = this.pick();
      if (!p) return { led: 'ask', word: 'missing' };
      if ('alias' in p) return credentialState({ alias: p.alias }, this.secrets.choices(), this.where);
      return { led: 'allow', word: 'set', where: 'nocturn’s vault' };
    }
    return credentialState(
      { alias: this.current(), set: this.set(), unusable: this.unusable(), keptBy: this.title() },
      this.secrets.choices(),
      this.where,
    );
  });
  protected readonly isSet = computed(() => this.state().led === 'allow');
  protected readonly canSet = computed(() => !this.why() && this.hosts().length > 0 && this.conn.connected());

  /** The secrets the owner keeps that may go to the consumer's hosts, and nothing else: not one that
      cannot be used, not one for another host, not what the consumer's own extension keeps (the
      daemon refuses that). */
  protected readonly kept = computed(() => {
    const own = (this.consumer() ?? '').split('/')[0];
    return this.secrets
      .choices()
      .filter((c) => !c.warning && fits(c, this.hosts()) && !(own && c.owner === own))
      .map((c) => ({ alias: c.alias, name: choiceName(c), where: this.where(c) }));
  });

  protected readonly notPrivate = computed(() => this.secrets.loaded() && !this.secrets.private());
  protected readonly canType = computed(() => !this.notPrivate());
  /** The name a new entry gets, and the terminal's command that makes it. */
  private readonly name = computed(() => freeName(this.suggest() || this.title(), this.secrets.choices()));
  protected readonly cli = computed(() => cliCommand(this.name(), this.hosts()));

  protected readonly sending = computed(() => (this.secrets.action().kind === 'sending' ? this.mine() : null));
  protected readonly ready = computed(
    () =>
      this.canType() &&
      this.secrets.loaded() &&
      this.value().trim() !== '' &&
      !this.sending() &&
      (!this.consumer() || this.conn.connected()),
  );
  protected readonly refused = computed(() => {
    const a = this.secrets.action();
    return this.mine() && a.kind === 'refused' ? a.why : null;
  });

  constructor() {
    effect(() => {
      const a = this.secrets.action();
      if (!untracked(this.mine) || a.kind !== 'done') return;
      untracked(() => {
        this.mine.set(null);
        this.done.emit(a.alias);
        this.close();
      });
    });
  }

  /** A fresh start each time the sheet opens: nothing typed, nothing refused. */
  protected opened(): void {
    this.secrets.reset();
    this.mine.set(null);
    this.value.set('');
    this.shown.set(false);
  }

  protected close(): void {
    this.value.set('');
    this.shown.set(false);
    this.open.set(false);
  }

  /** Keep what was pasted in nocturn's vault for the consumer's hosts and give it to the consumer;
      without one, hand it to the form. */
  protected save(): void {
    if (!this.ready()) return;
    const value = this.value().trim();
    // The field is emptied whatever the answer, so nothing typed outlives the attempt.
    this.value.set('');
    const consumer = this.consumer();
    if (!consumer) {
      this.pick.set({ value });
      this.close();
      return;
    }
    this.mine.set('save');
    this.secrets.create(this.name(), value, [...this.hosts()], consumer);
  }

  /** Use a kept secret at once. */
  protected use(alias: string): void {
    if (this.sending()) return;
    const consumer = this.consumer();
    if (!consumer) {
      this.pick.set({ alias });
      this.close();
      return;
    }
    if (alias === this.current() && !this.unusable()) {
      this.close();
      return;
    }
    this.mine.set('use');
    this.secrets.bind(consumer, alias);
  }
}
