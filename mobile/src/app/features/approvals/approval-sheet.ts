import {
  ChangeDetectionStrategy,
  Component,
  booleanAttribute,
  computed,
  input,
  linkedSignal,
  output,
  signal,
} from '@angular/core';
import { LucideChevronLeft, LucideChevronRight } from '@lucide/angular';
import { hostKeyTarget, sshTarget } from '../../core/kinds';
import { DENY_OPTION } from '../../core/protocol/nocturn-protocol';
import type { Ask } from '../../core/services/approval.service';
import { NAnswer, NFact, NId, NKey, NLed, NOptions, NSelect, NSheet, type Choice } from '../../shared/ui';
import {
  alwaysWhere,
  costWords,
  destination,
  parseHolder,
  question,
  rememberChoices,
  secretNote,
  type Who,
} from './words';

/**
 * One question on the approval sheet (mock 07, a-spec "Sheet"): the question in the owner's words as
 * the headline, Later at its right; under it one quiet line, an ask LED, who asks and where in the
 * queue ("1 of 2", with the two keys that page through the queue); then the facts (tool, target,
 * secret, the estimated cost, the request as data), how long the answer is remembered as one choice
 * of its own, then the answer: Deny (a tap) and Hold to allow, one segment of two halves. An ssh command shows its host, login and command line and the key it logs in with; a host
 * key to trust shows its fingerprint, and remembering is not a choice there: an allowed key is kept
 * as the host's.
 *
 * The answer and how long it is remembered are separate on purpose: a refusal is never remembered,
 * so Deny takes no part in the selector, and an allow takes whichever remember choice is lit. A wider
 * grant the daemon suggests is a line under "Always", never an answer of its own. Nothing here mints
 * an option: every allow is one of the ids the daemon offered, and Deny is the reserved refusal.
 *
 * Remake it per question (track it by id): the remember choice starts at Once for every new ask.
 */
@Component({
  selector: 'app-approval-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NSheet, NFact, NSelect, NOptions, NAnswer, NId, NKey, NLed, LucideChevronLeft, LucideChevronRight],
  template: `
    <n-sheet [name]="question()">
      <!-- The question and who asks are the sheet's head: they stay while the facts scroll. -->
      <div class="top" head>
        <h2 class="question">{{ question() }}</h2>
        <button type="button" class="later" (click)="later.emit()">Later</button>
      </div>
      <div class="who" head>
        <n-led state="ask" />
        <span class="holder"
          >{{ holder().label || 'The assistant' }}
          @if (holder().ident) {<span aria-hidden="true"> · </span><n-id>{{ holder().ident }}</n-id>}
        </span>
        @if (total() > 1) {
          <span class="sep" aria-hidden="true">·</span>
          <span class="count">{{ index() }} of {{ total() }}</span>
          <span class="pager">
            <button
              n-key
              tone="bare"
              type="button"
              aria-label="Previous question"
              [disabled]="index() <= 1"
              (click)="page.emit(-1)"
            >
              <svg lucideChevronLeft [size]="20" />
            </button>
            <button
              n-key
              tone="bare"
              type="button"
              aria-label="Next question"
              [disabled]="index() >= total()"
              (click)="page.emit(1)"
            >
              <svg lucideChevronRight [size]="20" />
            </button>
          </span>
        }
      </div>
      <div class="facts">
        @if (ask().tool) {
          <n-fact label="Tool">{{ tool() || ask().tool }}</n-fact>
        } @else {
          <n-fact label="Kind">{{ ask().kind }}</n-fact>
        }
        @if (ssh(); as s) {
          <n-fact label="Host">{{ s.host }}</n-fact>
          <n-fact label="User">{{ s.user }}</n-fact>
          <n-fact label="Command"><code class="command">{{ s.command }}</code></n-fact>
          @if (ask().secret) {
            <n-fact label="Key" [note]="secretNote()">{{ ask().secret }}</n-fact>
          }
        } @else if (hostKey(); as k) {
          <n-fact label="Host">{{ k.host }}</n-fact>
          <n-fact label="Key type">{{ k.type }}</n-fact>
          <n-fact label="Fingerprint" note="Compare it with the server’s own: ssh-keygen -lf on its host key."
            ><span class="fingerprint">{{ k.fingerprint }}</span></n-fact
          >
        } @else {
          @if (ask().target) {
            <n-fact label="Target">{{ ask().target }}</n-fact>
          }
          @if (ask().secret) {
            <n-fact label="Secret" [note]="secretNote()">{{ ask().secret }}</n-fact>
          }
        }
        @if (cost(); as c) {
          <n-fact label="Cost" note="at the price the owner set for this model">{{ c }}</n-fact>
        }
        @if (ask().args) {
          <n-fact label="Request">
            <span class="request">
              <span class="args" [class.all]="all()">{{ ask().args }}</span>
              <button
                type="button"
                class="more"
                [attr.aria-expanded]="all()"
                aria-label="Show the whole request"
                (click)="all.set(!all())"
              >
                {{ all() ? 'Less' : 'All' }}
              </button>
            </span>
          </n-fact>
        }
      </div>

      @if (hostKey()) {
        <p class="where">
          Allowed, the key is kept as this host’s in the workspace. A changed key is refused until you
          remove this one under Settings, SSH hosts.
        </p>
      } @else {
        <div class="cap remember-head">Remember</div>
        <n-select [options]="remember().choices" [(value)]="choice" label="Remember" />
        @if (choice() === 'always' && remember().wider) {
          <n-options class="reach" [options]="reaches()" [(value)]="reach" label="How far" />
        }
      }

      @if (offline()) {
        <p class="offline">No connection. Answer once it is back; the question keeps waiting.</p>
      }
      <n-answer class="answer" [disabled]="offline()" (deny)="answer.emit(deny)" (allow)="allow()" />
    </n-sheet>
  `,
  styleUrl: './approval-sheet.scss',
})
export class ApprovalSheet {
  readonly ask = input.required<Ask>();
  /** Where this question is in the queue, from 1, and how many wait. */
  readonly index = input(1);
  readonly total = input(1);
  /** Who asks, worded: "Chat · Install Immich". */
  readonly holder = input<Who>({ label: '' });
  /** The tool as the fact table shows it ("opnsense / unbound_add"); the raw name when absent. */
  readonly tool = input<string>();
  /** The socket is down: the answers wait. */
  readonly offline = input(false, { transform: booleanAttribute });

  /** The chosen option's id, or DENY_OPTION. */
  readonly answer = output<string>();
  readonly later = output<void>();
  /** Show the question before (-1) or after (1) this one in the queue. */
  readonly page = output<-1 | 1>();

  protected readonly deny = DENY_OPTION;
  protected readonly all = signal(false);

  private readonly parsed = computed(() => parseHolder(this.ask().holder, this.ask().chatId));
  protected readonly question = computed(() => question(this.ask()));
  protected readonly secretNote = computed(() => secretNote(destination(this.ask())));
  protected readonly cost = computed(() => costWords(this.ask().cost));
  /** An ssh command, read into its login, host and command line; undefined for any other ask. */
  protected readonly ssh = computed(() => (this.ask().kind === 'ssh' ? sshTarget(this.ask().target) : undefined));
  /** A host key to trust, read into host, type and fingerprint; undefined for any other ask. */
  protected readonly hostKey = computed(() =>
    this.ask().kind === 'ssh.hostkey' ? hostKeyTarget(this.ask().target) : undefined,
  );
  protected readonly where = computed(() => alwaysWhere(this.parsed()));
  protected readonly remember = computed(() => rememberChoices(this.ask().options, this.parsed(), !!this.ask().locked));

  /** Once is lit for every new question: the answer that remembers least is the default. */
  protected readonly choice = linkedSignal<string | null>(
    () => this.remember().choices.find((c) => !c.locked)?.value ?? null,
  );
  /** Under Always: the exact target, or the wider pattern the daemon suggested. */
  protected readonly reach = linkedSignal<string | null>(() => (this.remember().wider ? 'exact' : null));

  protected readonly reaches = computed<Choice[]>(() => {
    const w = this.remember().wider;
    const a = this.ask();
    // Labels are cap words; the identifiers go in the sub-lines, where they keep their case.
    return [
      { value: 'exact', label: 'This target', sub: [a.target, this.where()].filter(Boolean).join(', ') },
      { value: 'wider', label: 'Wider', sub: w ? `${w.target}, as the server suggests` : 'As the server suggests' },
    ];
  });

  /** The full hold has passed: answer with the lit remember choice, widened when that was chosen. */
  protected allow(): void {
    const r = this.remember();
    const c = this.choice();
    if (!c) return;
    if (c === 'always' && r.wider && this.reach() === 'wider') {
      this.answer.emit(r.wider.option);
      return;
    }
    const id = r.option[c];
    if (id) this.answer.emit(id);
  }
}
