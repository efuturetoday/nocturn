import { ChangeDetectionStrategy, Component, booleanAttribute, computed, inject, input } from '@angular/core';
import type { WidgetSize } from '../../core/protocol/nocturn-protocol';
import { NSandboxFrame } from '../sandbox';
import { PageRuns } from './page-runs';
import type { BlockRenderer, SaveOption } from './renderer';
import { download, fileName } from './save';

/**
 * An html block's renderer: the page in the shared sandbox frame. It is drawn first as its markup
 * alone, its scripts off, under a line with Run; a tap on Run starts it (`PageRuns`), for this
 * session. Saves as a .html file.
 */
@Component({
  selector: 'app-html-view',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NSandboxFrame],
  template: `
    <n-sandbox-frame [html]="body()" [label]="label()" [full]="full()" [scripts]="running()" />
    @if (!running()) {
      <div class="run">
        <span class="note">Scripts off</span>
        <button type="button" class="key" [attr.aria-label]="'Run ' + label()" (click)="run()">Run</button>
      </div>
    }
  `,
  styleUrl: './html-view.scss',
})
export class HtmlView implements BlockRenderer {
  readonly body = input.required<string>();
  readonly label = input('');
  readonly full = input(false, { transform: booleanAttribute });
  /** Drawn alike in a cell of a panel. */
  readonly compact = input<WidgetSize | null>(null);

  private readonly runs = inject(PageRuns);
  protected readonly running = computed(() => this.runs.started(this.body()));

  protected run(): void {
    this.runs.start(this.body());
  }

  saveOptions(): SaveOption[] {
    return [
      {
        text: 'Download HTML',
        handler: () => void download(fileName(this.label(), 'page', 'html'), 'text/html', this.body()),
      },
    ];
  }
}
