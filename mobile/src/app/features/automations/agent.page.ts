import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { IonContent } from '@ionic/angular/standalone';
import { LucidePlay } from '@lucide/angular';
import {
  NButton,
  NLed,
  NLedCell,
  NNote,
  NPageHeader,
  NPageBody,
  NRow,
  NSectionHead,
  NState,
  NStrip,
} from '../../shared/ui';
import type { Chat } from '../../core/protocol/nocturn-protocol';
import { AgentService } from '../../core/services/agent.service';
import { ChatListService } from '../../core/services/chat-list.service';
import { ConnectionService } from '../../core/services/connection.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { stalled } from '../../shared/stalled';
import { cronWords, effortWords, mayWords, nextWords, runOutcome, runsOf } from './automations.model';
import { clock, dayKey } from '../../shared/time/words';
import { nowTick } from '../../shared/time/now';
import { Navigator } from '../../core/navigation/navigator';

/** A run that was asked for and has not shown up as running yet gives up after this. */
const START_GRACE_MS = 8000;

/**
 * One agent (mock 16): what it does, Run now, when it runs, what it may do, how it thinks, its runs.
 *
 * Running by hand is two deliberate taps: RUN NOW opens the question in place ("starts one run now,
 * its tools run unattended"), RUN confirms. From then on the page shows the run in place: a block with
 * a lit LED, how long it has gone and a Stop key; when it ends the same block says how it ended. A toast
 * is never the only sign.
 */
@Component({
  selector: 'app-agent',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonContent,
    LucidePlay,
    NButton,
    NLedCell,
    NNote,
    NPageHeader,
    NPageBody,
    NRow,
    NSectionHead,
    NState,
    NStrip,
    NLed,
  ],
  template: `
    <n-page-header [heading]="name() ?? ''" mono [sub]="ws.activeTitle() ? ws.activeTitle() + ' · Agent' : 'Agent'" back="/app/automations">
      @if (!conn.connected()) {
        <n-strip kind="offline" label="Offline"><b>No connection.</b> You can read; changes wait.</n-strip>
      }
    </n-page-header>
    <ion-content>
      <n-page-body>
        @if (agent(); as a) {
          @if (a.description) {
            <p class="what">{{ a.description }}</p>
          }

          @if (busy()) {
            <div class="live" role="status">
              <n-led-cell state="allow" word="Running" [detail]="waiting() ? 'waiting for you' : 'started ' + since()" />
              <div class="live-keys">
                @if (a.runId) {
                  <button n-button small type="button" (click)="openRun(a.runId)">Watch</button>
                }
                <button n-button small kind="destructive" type="button" [disabled]="!a.running" (click)="stop()">
                  Stop
                </button>
              </div>
            </div>
          } @else if (confirming()) {
            <div class="confirm">
              <p class="ask">Starts one run now. Its tools run on their own, without you watching.</p>
              <div class="pair">
                <button n-button [grow]="1" type="button" (click)="confirming.set(false)">Not now</button>
                <button n-button kind="primary" [grow]="1.6" type="button" (click)="fire()">Run it</button>
              </div>
            </div>
          } @else {
            <button n-button block class="run" type="button" [disabled]="!conn.connected()" (click)="confirming.set(true)">
              <svg lucidePlay [size]="14" aria-hidden="true" />
              Run now
            </button>
            @if (ended(); as e) {
              <n-note [tone]="e.err ? 'danger' : 'info'" class="outcome">
                <b>{{ e.err ? 'The run failed.' : 'The run finished.' }}</b>
                {{ e.err || 'It ended well at ' + e.at + '.' }}
                @if (e.id) {
                  <button type="button" class="open" (click)="openRun(e.id)">Open run</button>
                }
              </n-note>
            }
          }

          <n-row kind="When" [name]="when()" [sub]="whenSub()" monoSub />
          <n-row kind="May" [name]="may()" interactive (click)="openTree(a.name)">
            <span class="link">Tree</span>
          </n-row>
          @if (a.pending?.length) {
            <n-row kind="Asks" [name]="a.pending!.join(', ')" sub="Off until you accept." monoSub interactive (click)="openRequest(a.name)">
              <span class="link ask-link"><n-led state="ask" />Review</span>
            </n-row>
          }
          <n-row kind="Model" [name]="model()" />

          <n-section-head label="Runs" />
          @for (r of runs(); track r.id) {
            <n-row [kind]="key(r.updated)" [name]="r.err || r.preview || r.name" nav (click)="openRun(r.id)">
              <n-led-cell [state]="led(r).state" [word]="led(r).word" [hollow]="led(r).hollow" />
            </n-row>
          } @empty {
            <p class="none">No runs yet.</p>
          }
        } @else if (failed()) {
          <n-state
            kind="error"
            title="Could not load this agent."
            [text]="'No answer from ' + (ws.activeTitle() || 'the server') + '.'"
            (retry)="retry()"
          />
        } @else if (!svc.loaded()) {
          <n-state kind="loading" [rows]="3" />
        } @else {
          <n-state kind="empty" title="No such agent." text="It is not declared in this workspace." />
        }
      </n-page-body>
    </ion-content>
  `,
  styleUrl: './agent.page.scss',
})
export class AgentPage {
  /** From the route. */
  readonly name = input<string>();

  protected readonly svc = inject(AgentService);
  protected readonly ws = inject(WorkspaceService);
  protected readonly conn = inject(ConnectionService);
  private readonly chatList = inject(ChatListService);
  private readonly navigator = inject(Navigator);
  private readonly now = nowTick(10_000);

  protected readonly agent = computed(() => this.svc.agents().find((a) => a.name === this.name()));
  protected readonly confirming = signal(false);
  /** Run confirmed, the roster has not said "running" yet. */
  private readonly starting = signal(false);
  protected readonly busy = computed(() => this.starting() || !!this.agent()?.running);
  protected readonly waiting = computed(() => {
    const id = this.agent()?.runId;
    return !!id && this.chatList.approvalWaiting().has(id);
  });
  /** How the run the page watched ended, kept until the next one starts. */
  protected readonly ended = signal<{ err?: string; id?: string; at: string } | null>(null);
  private readonly startedTick = signal(Date.now());

  private readonly wait = stalled(() => this.conn.connected() && !this.svc.loaded());
  protected readonly failed = this.wait.stalled;

  protected readonly runs = computed(() => runsOf(this.chatList.chats(), this.name()));
  protected readonly when = computed(() => cronWords(this.agent()?.when, this.agent()?.next));
  protected readonly whenSub = computed(() => {
    const a = this.agent();
    if (!a?.when) return '';
    return [nextWords(a, this.now()), a.when].filter(Boolean).join(' · ');
  });
  protected readonly may = computed(() => (this.agent() ? mayWords(this.agent()!) : ''));
  protected readonly model = computed(() => effortWords(this.agent()?.effort));
  protected readonly since = computed(() => {
    const s = Math.max(0, Math.round((this.now() - this.startedTick()) / 1000));
    return s < 60 ? `${s} s ago` : `${Math.round(s / 60)} min ago`;
  });

  constructor() {
    // The run's life: asked for -> running -> ended. The ending is read from the roster's `last`.
    let wasRunning = false;
    effect(() => {
      const a = this.agent();
      const running = !!a?.running;
      untracked(() => {
        if (running) {
          this.starting.set(false);
          if (!wasRunning) {
            this.startedTick.set(Date.now());
            this.ended.set(null);
          }
        } else if (wasRunning && a?.last) {
          this.ended.set({ err: a.last.err, id: a.last.id, at: clock(a.last.at) });
        }
        wasRunning = running;
      });
    });
  }

  protected led(c: Chat) {
    const o = runOutcome(c, this.svc.agents());
    return o === 'running'
      ? { word: 'Running', state: 'allow' as const, hollow: false }
      : o === 'failed'
        ? { word: 'Failed', state: 'danger' as const, hollow: false }
        : { word: 'Done', state: 'allow' as const, hollow: false };
  }
  protected key(iso: string): string {
    return dayKey(iso, this.now());
  }

  /** Second tap: the run starts. */
  protected fire(): void {
    const a = this.agent();
    if (!a) return;
    this.confirming.set(false);
    this.starting.set(true);
    this.ended.set(null);
    this.startedTick.set(Date.now());
    this.svc.fire(a.name);
    // If the daemon never reports it running, hand the button back rather than spin.
    setTimeout(() => {
      if (this.starting() && !this.agent()?.running) this.starting.set(false);
    }, START_GRACE_MS);
  }
  protected stop(): void {
    const a = this.agent();
    if (a) this.svc.stop(a.name);
  }
  protected retry(): void {
    this.wait.restart();
    this.svc.refresh();
  }
  protected openRun(id: string): void {
    void this.navigator.open(['/app/automations/run', id]);
  }
  /** The agent's column of the tree. Slice G's tree page reads `holder`; until it does, this opens the tree. */
  protected openTree(name: string): void {
    void this.navigator.open(['/app/permissions'], { queryParams: { holder: `agent:${name}` } });
  }
  protected openRequest(name: string): void {
    void this.navigator.open(['/app/permissions/request', `agent:${name}`]);
  }
}
