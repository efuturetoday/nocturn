import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  booleanAttribute,
  effect,
  inject,
  input,
  signal,
  viewChild,
} from '@angular/core';
import type { WidgetSize } from '../../core/protocol/nocturn-protocol';
import { nextTask, readTheme } from '../tokens';
import { renderDiagram, svgDataUrl } from './diagram';
import { IDENTITY, attachPanZoom } from './pan-zoom';
import { BlockProblem } from './problem';
import type { BlockRenderer, SaveOption } from './renderer';
import { download, fileName } from './save';

/**
 * A diagram block's renderer: Mermaid's SVG shown as an image (diagram.ts), so nothing in it runs or
 * loads, in the colours on the page when it draws (the block shell draws it anew when they change). Saves as SVG. Full screen, it fills the screen and
 * pans and zooms (pan-zoom.ts): drag, pinch, the wheel, a double tap to fit it again.
 */
@Component({
  selector: 'app-diagram-view',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [BlockProblem],
  template: `
    @if (error(); as e) {
      <app-block-problem [text]="'Could not draw this diagram: ' + e" />
    } @else if (src(); as s) {
      @if (full()) {
        <div #frame class="frame">
          <img [src]="s" [alt]="label()" draggable="false" [style.transform]="transform()" />
        </div>
      } @else {
        <img [src]="s" [alt]="label()" draggable="false" />
      }
    } @else {
      <div class="loading" role="progressbar" aria-label="Drawing the diagram"><i></i><i></i></div>
    }
  `,
  styleUrl: './diagram-view.scss',
  host: { '[class.full]': 'full()' },
})
export class DiagramView implements BlockRenderer {
  readonly body = input.required<string>();
  readonly label = input('');
  readonly full = input(false, { transform: booleanAttribute });
  /** Drawn alike in a cell of a panel. */
  readonly compact = input<WidgetSize | null>(null);

  protected readonly src = signal('');
  /** Where the picture is in full screen, as a CSS transform. */
  protected readonly transform = signal('');
  private readonly frame = viewChild<ElementRef<HTMLElement>>('frame');
  protected readonly error = signal('');
  private svgText = '';
  private generation = 0;
  private gone = false;

  constructor() {
    inject(DestroyRef).onDestroy(() => (this.gone = true));
    effect((onCleanup) => {
      const frame = this.frame()?.nativeElement;
      if (!frame) return;
      const show = (v: typeof IDENTITY): void => this.transform.set(`translate(${v.x}px, ${v.y}px) scale(${v.s})`);
      show(IDENTITY);
      onCleanup(attachPanZoom(frame, show));
    });
    effect(() => {
      const body = this.body();
      void this.draw(body);
    });
  }

  saveOptions(): SaveOption[] {
    const svg = this.svgText;
    return svg
      ? [
          {
            text: 'Download SVG',
            handler: () => void download(fileName(this.label(), 'diagram', 'svg'), 'image/svg+xml', svg),
          },
        ]
      : [];
  }

  private async draw(body: string): Promise<void> {
    const gen = ++this.generation;
    await nextTask();
    if (gen !== this.generation) return;
    try {
      const svg = await renderDiagram(body, readTheme());
      if (gen !== this.generation || this.gone) return;
      this.svgText = svg;
      this.error.set('');
      this.src.set(svgDataUrl(svg));
    } catch (e) {
      if (gen !== this.generation || this.gone) return;
      this.error.set(e instanceof Error ? e.message : String(e));
    }
  }
}
