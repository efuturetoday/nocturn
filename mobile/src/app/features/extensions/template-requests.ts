import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import type { TemplateRequest } from '../../core/protocol/nocturn-protocol';
import { ConnectionService } from '../../core/services/connection.service';
import { LibraryService } from '../../core/services/library.service';
import { WidgetService } from '../../core/services/widget.service';
import { NButton, NFact, NLedCell, NNote, NRow, NSectionHead } from '../../shared/ui';
import { templateLines } from './template-requests.model';

/** One template as the section shows it. */
interface Shown {
  request: TemplateRequest;
  lines: ReturnType<typeof templateLines>;
}

/**
 * A plugin's widget templates on its extension page (ADR-40): each template's request, every call it
 * will ever make with the values each parameter may take, how often and when it refreshes, where its
 * widgets may stand and what the plugin's code reaches for it. Before the install this is part of the
 * review, and installing accepts it with the plugin (LibraryService.install sends the hashes shown);
 * once installed, each says whether it is accepted, and one waiting (installed by hand, or an update
 * that changed its request) is accepted here, exactly as shown. Accepted once, every widget made from
 * it runs without a question of its own.
 */
@Component({
  selector: 'app-template-requests',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NButton, NFact, NLedCell, NNote, NRow, NSectionHead],
  template: `
    @if (shown().length) {
      <n-section-head label="Its widgets will be allowed" />
      @if (!installed()) {
        <n-note class="lead">Installing accepts these once: a widget made from them asks nothing more.</n-note>
      }
      @for (s of shown(); track s.request.id) {
        <n-row [name]="s.request.title" [sub]="s.lines.refresh + ' · ' + s.lines.places" wrap>
          @if (installed()) {
            <n-led-cell
              [state]="s.request.accepted ? 'allow' : 'ask'"
              [word]="s.request.accepted ? 'accepted' : 'waiting'"
            />
          }
        </n-row>
        <div class="facts">
          @for (c of s.lines.calls; track c.tool + c.args) {
            <n-fact [label]="c.tool" [note]="c.how">{{ c.args || 'no arguments' }}</n-fact>
          }
          @if (s.lines.reach) {
            <n-fact label="Reach" prose>{{ s.lines.reach }}</n-fact>
          }
        </div>
        @if (installed()) {
          <div class="act">
            @if (s.request.accepted) {
              <button n-button small type="button" [disabled]="!online()" (click)="revoke(s.request)">Take back</button>
            } @else {
              <button n-button kind="primary" small type="button" [disabled]="!online()" (click)="accept(s.request)">
                Accept
              </button>
            }
          </div>
        }
      }
    }
  `,
  styleUrl: './template-requests.scss',
})
export class TemplateRequestsSection {
  /** The extension's id: the plugin's name. */
  readonly id = input.required<string>();

  private readonly library = inject(LibraryService);
  private readonly widgets = inject(WidgetService);
  private readonly conn = inject(ConnectionService);

  protected readonly online = this.conn.connected;

  /** The installed plugin's templates, as the daemon holds them with their acceptance. */
  private readonly own = computed(() =>
    this.widgets
      .templates()
      .filter((t) => t.plugin === this.id())
      .map((t) => t.request)
      .filter((r): r is TemplateRequest => !!r),
  );
  protected readonly installed = computed(() => this.own().length > 0);

  protected readonly shown = computed<Shown[]>(() => {
    const requests = this.installed()
      ? this.own()
      : (this.library.catalog()?.entries.find((e) => e.id === this.id())?.templates ?? []);
    return requests.map((request) => ({ request, lines: templateLines(request) }));
  });

  protected accept(r: TemplateRequest): void {
    this.widgets.acceptTemplate(r.plugin, r.id, r.hash);
  }

  protected revoke(r: TemplateRequest): void {
    this.widgets.revokeTemplate(r.plugin, r.id);
  }
}
