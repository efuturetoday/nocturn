import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';

/** Where one picked picture is on its way to the daemon. */
export type TrayState = 'preparing' | 'uploading' | 'ready' | 'failed';

/** One thumbnail of the tray. */
export interface TrayItem {
  id: string;
  /** A blob URL of the picture on this phone. */
  url: string;
  state: TrayState;
  /** The share uploaded, 0 to 1. */
  progress: number;
  error?: string;
}

/** The cap word under a thumbnail. */
export function trayCaption(item: TrayItem): string {
  switch (item.state) {
    case 'preparing':
      return 'converting';
    case 'uploading':
      return `${Math.round(item.progress * 100)} %`;
    case 'ready':
      return 'ready';
    case 'failed':
      return 'retry';
  }
}

/**
 * The attachment tray above the composer's field: a 64px square thumbnail per picture, a square
 * remove mark on its corner, a 2px upload bar under it and a cap state (`45 %`, `ready`). A failed
 * upload draws its bar in danger and its state is a RETRY key; what went wrong is the composer's note.
 * A tap on a thumbnail opens it large (`open`).
 */
@Component({
  selector: 'app-composer-tray',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @for (item of items(); track item.id; let i = $index) {
      <div class="thumb" [class.failed]="item.state === 'failed'" [attr.title]="item.error ?? null">
        <button type="button" class="pic" [attr.aria-label]="'Show picture ' + (i + 1)" (click)="open.emit(item.id)">
          <img [src]="item.url" alt="" draggable="false" (error)="$any($event.target).classList.add('unshown')" />
        </button>
        <button type="button" class="remove" [attr.aria-label]="'Remove picture ' + (i + 1)" (click)="remove.emit(item.id)">
          ×
        </button>
        <span class="bar" aria-hidden="true"><i [style.width.%]="barOf(item)"></i></span>
        @if (item.state === 'failed') {
          <button type="button" class="state retry" [attr.aria-label]="'Retry: ' + (item.error ?? '')" (click)="retry.emit(item.id)">
            {{ caption(item) }}
          </button>
        } @else {
          <span class="state" role="status">{{ caption(item) }}</span>
        }
      </div>
    }
  `,
  styleUrl: './tray.scss',
})
export class ComposerTray {
  readonly items = input.required<readonly TrayItem[]>();
  readonly remove = output<string>();
  readonly retry = output<string>();
  /** A thumbnail was tapped: show it large. */
  readonly open = output<string>();

  protected caption(item: TrayItem): string {
    return trayCaption(item);
  }

  protected barOf(item: TrayItem): number {
    if (item.state === 'failed' || item.state === 'ready') return 100;
    return item.state === 'uploading' ? Math.round(item.progress * 100) : 0;
  }
}
