import { Component, ChangeDetectionStrategy, input, inject, computed, signal, effect } from '@angular/core';
import { IonAccordion, IonAccordionGroup, IonItem } from '@ionic/angular/standalone';
import { ConversationService } from '../../core/services/conversation.service';
import { ApprovalService } from '../../core/services/approval.service';
import type { ToolView } from '../../core/services/chat-view';
import { highlightCode } from '../highlight';
import { formatMs, isDenial } from './steps';
import { NLed } from '../ui';

/**
 * One tool call in a log line's detail sheet, as an ACCORDION: a full-width, finger-sized header —
 * its state as a key word (OK, RUN, WAIT, DENY, ERR: at most four characters, the key column's
 * width), the name, a compact args preview (e.g. `GET google.de`) and a live duration — that expands in place to the syntax-highlighted input (args /
 * code) and output (result / error). Nested calls indent under the call that made them. Live
 * (running/err) or from a snapshot (done).
 */
@Component({
  selector: 'app-tool-frame',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonAccordion, IonAccordionGroup, IonItem, NLed],
  host: { class: 'tool-frame', '[style.--n-tool-indent.px]': 'tool().depth * 16' },
  template: `
    <ion-accordion-group (ionChange)="onToggle($event)">
      <ion-accordion [value]="tool().key">
        <ion-item slot="header" lines="none" class="head">
          <span class="key" [class]="state()"
            >@if (keyLed(); as l) {<n-led [state]="l" />}<span class="word">{{ keyWord() }}</span></span
          >
          <div class="head-main">
            <span class="tool-name">{{ tool().tool }}</span>
            @if (argsPreview()) {
              <span class="args">{{ argsPreview() }}</span>
            }
          </div>
          @if (!waiting() && durationLabel()) {
            <span slot="end" class="dur">{{ durationLabel() }}</span>
          }
        </ion-item>

        <div slot="content" class="detail">
          <section>
            <span class="io-label">input</span>
            @if (inputHtml()) {
              <pre><code [innerHTML]="inputHtml()"></code></pre>
            } @else {
              <pre>{{ inputSource().text }}</pre>
            }
          </section>
          @if (outputSource().text) {
            <section>
              <span class="io-label">output</span>
              @if (outputHtml()) {
                <pre [class.err]="outputSource().err"><code [innerHTML]="outputHtml()"></code></pre>
              } @else {
                <pre [class.err]="outputSource().err">{{ outputSource().text }}</pre>
              }
            </section>
          }
        </div>
      </ion-accordion>
    </ion-accordion-group>
  `,
  styleUrl: './tool-frame.scss',
})
export class ToolFrameComponent {
  readonly tool = input.required<ToolView>();
  // The active conversation this tool belongs to — the ConversationService the enclosing ChatPage
  // provided (user chat or agent run), so a parked-branch freeze reflects the right transcript.
  private readonly conversation = inject(ConversationService);
  private readonly approvals = inject(ApprovalService);

  // Highlight only once the accordion is expanded (lazy — hljs loads on first expand).
  private readonly expanded = signal(false);

  // WAIT sits on the EXACT tool the daemon named (an approval's frame) in THIS conversation: a frame
  // number is per chat, so another chat's approval with the same number does not make it wait.
  protected readonly waiting = computed(() => {
    const id = this.tool().id;
    return id != null && this.approvals.framesIn(this.conversation.activeChatId()).has(id);
  });

  // The TIMER freezes for the whole PARKED BRANCH: the waiting tool plus its ancestors (e.g. the
  // code_run around a nested http_read is suspended on that child), which the service walks up the
  // parentId chain. A parallel sibling branch, still executing, keeps ticking.
  private readonly frozen = computed(() => {
    const id = this.tool().id;
    return id != null && this.conversation.parkedToolIds().has(id);
  });

  // Ticks while the call runs so the duration counts up live; frozen once it ends (or parked).
  private readonly now = signal(Date.now());
  protected readonly inputHtml = signal('');
  protected readonly outputHtml = signal('');

  /** The call's state, which colours its key: the same words as the log lines. */
  protected readonly state = computed<'ok' | 'run' | 'wait' | 'denied' | 'failed'>(() => {
    const t = this.tool();
    if (this.waiting()) return 'wait';
    if (t.err) return isDenial(t.err) ? 'denied' : 'failed';
    return t.running ? 'run' : 'ok';
  });

  protected readonly keyWord = computed(() => KEY_WORDS[this.state()]);
  /** A call in a state says it with an LED before its word, as a log line does. */
  protected readonly keyLed = computed(() => KEY_LEDS[this.state()] ?? null);

  protected readonly durationLabel = computed(() => {
    const t = this.tool();
    // Running (and this branch not parked on an approval): tick live from the start stamp. Otherwise
    // the daemon's exact durationMs (set on end, restored from a snapshot). Neither → no timing.
    if (t.running && !this.frozen() && t.startedAt != null) {
      return formatMs(this.now() - t.startedAt);
    }
    return t.durationMs != null ? formatMs(t.durationMs) : '';
  });

  protected readonly argsPreview = computed(() => preview(this.tool().args));

  // Input: pull a code field out of the args (code_run et al) and show it as code; else pretty JSON.
  protected readonly inputSource = computed<Src>(() => {
    const args = this.tool().args ?? '';
    try {
      const o = JSON.parse(args) as Record<string, unknown>;
      if (o && typeof o === 'object') {
        const codeKey = ['code', 'script', 'source'].find((k) => typeof o[k] === 'string');
        if (codeKey) return { text: o[codeKey] as string, lang: 'javascript' };
        return { text: JSON.stringify(o, null, 2), lang: 'json' };
      }
    } catch {
      /* not JSON */
    }
    return { text: args, lang: undefined };
  });

  protected readonly outputSource = computed<Src & { err: boolean }>(() => {
    const t = this.tool();
    const out = t.err ?? t.result ?? '';
    try {
      return { text: JSON.stringify(JSON.parse(out), null, 2), lang: 'json', err: !!t.err };
    } catch {
      return { text: out, lang: undefined, err: !!t.err };
    }
  });

  constructor() {
    // Live timer while actually executing — frozen while this branch is parked on an approval (frozen()).
    effect((onCleanup) => {
      if (!this.tool().running || this.frozen()) return;
      const h = setInterval(() => this.now.set(Date.now()), 200);
      onCleanup(() => clearInterval(h));
    });

    // Highlight input/output only once expanded (lazy — hljs loads on first expand).
    effect(() => {
      if (!this.expanded()) return;
      const inp = this.inputSource();
      void highlightCode(inp.text, inp.lang).then((h) => this.inputHtml.set(h));
      const out = this.outputSource();
      if (out.text) void highlightCode(out.text, out.lang).then((h) => this.outputHtml.set(h));
      else this.outputHtml.set('');
    });
  }

  // The group emits its open accordion's value (undefined when collapsed) — flip expanded for our one.
  protected onToggle(ev: CustomEvent<{ value?: string | string[] }>): void {
    this.expanded.set(ev.detail.value === this.tool().key);
  }
}

const KEY_WORDS = { ok: 'OK', run: 'RUN', wait: 'WAIT', denied: 'DENY', failed: 'ERR' } as const;
const KEY_LEDS: Partial<Record<keyof typeof KEY_WORDS, 'ask' | 'off' | 'danger'>> = {
  wait: 'ask',
  denied: 'off',
  failed: 'danger',
};

interface Src {
  text: string;
  lang?: string;
}

/** A compact one-line args summary for the row — the string/number values joined (e.g. `GET
 * google.de`), else the raw string, truncated. */
function preview(args?: string): string {
  if (!args) return '';
  let s = args;
  try {
    const o = JSON.parse(args);
    if (o && typeof o === 'object') {
      s = Object.values(o)
        .filter((v) => typeof v === 'string' || typeof v === 'number')
        .join(' ');
    }
  } catch {
    /* not JSON — use the raw string */
  }
  s = s.replace(/\s+/g, ' ').trim();
  return s.length > 60 ? s.slice(0, 60) + '…' : s;
}
