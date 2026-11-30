import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { IonContent } from '@ionic/angular/standalone';
import { NLedCell, NLogLine, NPageHeader, NPageBody, NRow, NSectionHead, NState, NStrip } from '../../shared/ui';
import type { Agent, Chat } from '../../core/protocol/nocturn-protocol';
import { AgentService } from '../../core/services/agent.service';
import { ChatListService } from '../../core/services/chat-list.service';
import { ConnectionService } from '../../core/services/connection.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { stalled } from '../../shared/stalled';
import { agentLamp, agentSub, runOutcome, runsOf } from './automations.model';
import { nowTick } from '../../shared/time/now';
import { dayKey } from '../../shared/time/words';
import { Navigator } from '../../core/navigation/navigator';

/** How many runs the list shows before "All runs". */
const RECENT = 4;

/**
 * Automations (mock 15): the agents. Reminders are work items with a time (Work, Upcoming). An agent
 * row says its schedule in words and
 * how it last went, with a lamp cell at the right; the recent runs below are log lines that open the
 * run read-only. An agent opens its own page, where it is run by hand.
 */
@Component({
  selector: 'app-automations',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonContent, NPageHeader, NPageBody, NStrip, NSectionHead, NRow, NLedCell, NLogLine, NState],
  template: `
    <n-page-header heading="Automations" [sub]="ws.activeTitle()">
      @if (!conn.connected()) {
        <n-strip kind="offline" label="Offline"><b>No connection.</b> You can read; changes wait.</n-strip>
      }
    </n-page-header>
    <ion-content>
        <n-page-body>
          @if (failed()) {
            <n-state
              kind="error"
              title="Could not load the agents."
              [text]="'No answer from ' + (ws.activeTitle() || 'the server') + '.'"
              (retry)="retry()"
            />
          } @else if (!agentSvc.loaded()) {
            <n-state kind="loading" [rows]="3" />
          } @else {
            <n-section-head label="Agents" />
            @for (a of agentSvc.agents(); track a.name) {
              <n-row mono [name]="a.name" [sub]="sub(a)" nav (click)="openAgent(a.name)">
                <n-led-cell [state]="lamp(a).state" [word]="lamp(a).word" [hollow]="lamp(a).hollow" />
              </n-row>
            } @empty {
              <n-state
                kind="empty"
                title="No agents declared."
                text="An agent is declared on the server and appears here with its schedule."
              />
            }
            @if (runs().length) {
              <n-section-head
                label="Recent runs"
                [link]="runs().length > recent ? (allRuns() ? 'Fewer' : 'All runs') : undefined"
                (follow)="allRuns.set(!allRuns())"
              />
              @for (r of shown(); track r.id) {
                <n-log-line
                  [key]="key(r.updated)"
                  [duration]="outcome(r)"
                  [endState]="outcome(r) === 'failed' ? 'danger' : null"
                  (click)="openRun(r.id)"
                  (keydown.enter)="openRun(r.id)"
                >
                  <b class="who">{{ r.agent }}</b> {{ r.err || r.preview }}
                </n-log-line>
              }
            }
          }
        </n-page-body>
    </ion-content>
  `,
  styleUrl: './automations.page.scss',
})
export class AutomationsPage {
  protected readonly ws = inject(WorkspaceService);
  protected readonly conn = inject(ConnectionService);
  protected readonly agentSvc = inject(AgentService);
  private readonly chatList = inject(ChatListService);
  private readonly navigator = inject(Navigator);
  private readonly now = nowTick();

  protected readonly recent = RECENT;
  protected readonly allRuns = signal(false);

  private readonly wait = stalled(() => this.conn.connected() && !this.agentSvc.loaded());
  protected readonly failed = this.wait.stalled;

  protected readonly runs = computed(() => runsOf(this.chatList.chats()));
  protected readonly shown = computed(() => (this.allRuns() ? this.runs() : this.runs().slice(0, RECENT)));

  protected lamp(a: Agent) {
    return agentLamp(a, !!a.runId && this.chatList.approvalWaiting().has(a.runId));
  }
  protected sub(a: Agent): string {
    return agentSub(a, this.now());
  }
  protected key(iso: string): string {
    return dayKey(iso, this.now());
  }
  protected outcome(c: Chat): string {
    return runOutcome(c, this.agentSvc.agents());
  }

  protected retry(): void {
    this.wait.restart();
    this.agentSvc.refresh();
  }
  protected openAgent(name: string): void {
    void this.navigator.open(['/app/automations/agent', name]);
  }
  protected openRun(id: string): void {
    (document.activeElement as HTMLElement | null)?.blur();
    void this.navigator.open(['/app/automations/run', id]);
  }
}
