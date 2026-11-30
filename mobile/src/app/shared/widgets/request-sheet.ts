import { booleanAttribute, ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import type { WidgetRequest, WidgetRequestTool } from '../../core/protocol/nocturn-protocol';
import { NAnswer, NFact, NId, NLed, NNote, NSheet } from '../ui';
import type { WatchWords } from './watch-words';

/** One line of the request: the cell accepting gives a tool, the tool, and what it reaches. */
export interface RequestLine {
  cell: string;
  tool: string;
  reach: string;
  how: string;
}

/** A request's tools as the sheet lists them: every call, the cell it is given, what it reaches. */
export function requestLines(tools: readonly WidgetRequestTool[]): RequestLine[] {
  return tools.map((t) => {
    const via = t.via;
    const how = [
      t.attended ? 'a key you press calls it; it asks you' : 'its refreshes call it, with nobody asked',
      via ? `made by ${via}’s own code` : '',
      t.held !== 'off' && t.held !== t.proposed ? `now ${t.held}` : '',
    ]
      .filter(Boolean)
      .join(' · ');
    return {
      cell: t.proposed,
      tool: t.tool,
      reach: t.targets?.length ? t.targets.join(', ') : 'any arguments',
      how,
    };
  });
}

/**
 * A widget's or a watch's request, reviewed before anything runs (ADR-38): every call it can make, as
 * the approval sheet's fact table — the cell accepting gives it in the label column, the tool and the
 * targets its refreshes reach as the value, how it is called under it. Accepting is held, as an
 * allow is: it writes the widget's column. It accepts the request exactly as shown, by its hash; a
 * request that changed meanwhile is refused by the daemon and shown again.
 *
 * A watch's request also carries what the watch does (`does`: its condition and its actions, which
 * accepting accepts too and which notify and change work items with no call of the tree): said as
 * facts above the calls, `When` and `Then`.
 *
 * The answer, as the approval sheet's, is one joined segment, `n-answer`: Not now (a tap) and Hold to
 * accept. With `rejectLabel` its first half is a refusal instead (`Reject`, which emits `reject`: a
 * pending watch the owner does not want is removed, as a rejected draft is ended); Later stays.
 */
@Component({
  selector: 'app-widget-request-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NSheet, NFact, NNote, NLed, NAnswer, NId],
  template: `
    <n-sheet [name]="heading()">
      <div class="top">
        <h2 class="question">{{ heading() }}</h2>
        <button type="button" class="later" (click)="later.emit()">Later</button>
      </div>
      <div class="who">
        <n-led state="ask" />
        <span class="holder"
          >{{ request().kind }}<span aria-hidden="true"> · </span><n-id>{{ request().name }}</n-id></span
        >
      </div>
      <p class="lead">
        It runs as <code>{{ request().holder }}</code>, which starts with nothing. Accepted, it may make exactly
        these calls; a refresh is never asked about, so anything it is not given is refused.
        @if (does()) {
          When its condition holds it does what follows, with nobody asked.
        }
      </p>
      <div class="facts">
        @if (does(); as d) {
          <n-fact label="When" prose>{{ d.when }}</n-fact>
          @for (t of d.then; track $index) {
            <n-fact [label]="$first ? 'Then' : ''" prose>{{ t }}</n-fact>
          } @empty {
            <n-fact label="Then" prose>Nothing.</n-fact>
          }
        }
        @for (l of lines(); track l.tool) {
          <n-fact [label]="l.cell" [note]="l.how">
            <span class="tool">{{ l.tool }}</span>
            <span class="reach">→ {{ l.reach }}</span>
          </n-fact>
        } @empty {
          <n-fact label="Calls" prose>Nothing.</n-fact>
        }
      </div>
      @if (request().problem; as p) {
        <n-note tone="danger" class="problem">{{ p }}</n-note>
      }
      @if (offline()) {
        <p class="offline">No connection. Accept once it is back.</p>
      }
      @if (request().accepted) {
        <p class="done">Accepted. Its column holds these cells.</p>
      } @else {
        <n-answer
          class="answer"
          [denyLabel]="rejectLabel() || 'Not now'"
          allowLabel="Hold to accept"
          [disabled]="offline() || !!request().problem"
          (deny)="rejectLabel() ? reject.emit() : later.emit()"
          (allow)="accept.emit(request().hash)"
        />
      }
    </n-sheet>
  `,
  styleUrl: './request-sheet.scss',
})
export class WidgetRequestSheet {
  readonly request = input.required<WidgetRequest>();
  readonly title = input('');
  readonly offline = input(false, { transform: booleanAttribute });
  /** What a watch does, when the request is a watch's. */
  readonly does = input<WatchWords | null>(null);
  /** The answer's first half refuses (`Reject`) instead of putting off; empty keeps `Not now`. */
  readonly rejectLabel = input('');

  /** The hash of the request as shown: what the daemon accepts. */
  readonly accept = output<string>();
  readonly later = output<void>();
  readonly reject = output<void>();

  protected readonly lines = computed(() => requestLines(this.request().tools ?? []));
  protected readonly heading = computed(() => {
    const n = this.lines().length;
    const what = this.title() || this.request().name;
    return n === 1 ? `Let ${what} make this call?` : `Let ${what} make these ${n} calls?`;
  });
}
