import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { ModalController } from '@ionic/angular/standalone';
import type { Image } from '../../core/protocol/nocturn-protocol';
import { AttachmentImage } from './attachment-image';
import { MediaViewer } from './viewer';

/** How many tiles a message shows; the rest are counted on the last one. */
const TILES = 4;

/** The layout of a message's pictures: one alone, two side by side, more as a 2 x 2 grid. */
export function mediaLayout(count: number): 'one' | 'two' | 'grid' {
  if (count <= 1) return 'one';
  return count === 2 ? 'two' : 'grid';
}

/**
 * The pictures a message carries (projected into `app-message`'s `[media]` slot): the owner's above
 * their text, one picture up to 260px wide, two side by side, three or more as a 2 x 2 grid whose last
 * tile counts what does not fit ("+3"); the ones an answer's tools made (`full`) after its text, at
 * the column's width, square. A tap opens the full-screen viewer on that picture, which offers Edit
 * this when `editable` and emits `edit` with the picture's ref.
 */
@Component({
  selector: 'app-message-media',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [AttachmentImage],
  template: `
    @for (img of tiles(); track img.ref; let i = $index) {
      <button type="button" class="tile" [attr.aria-label]="'Open picture ' + (i + 1) + ' of ' + images().length" (click)="open(i)">
        <app-attachment-image [ws]="ws()" [ref]="img.ref" />
        @if (i === tiles().length - 1 && more()) {
          <span class="more" aria-hidden="true"><span>+{{ more() }}</span></span>
        }
      </button>
    }
  `,
  styleUrl: './message-media.scss',
  host: { '[class]': 'layout()', '[class.full]': 'full()' },
})
export class MessageMedia {
  readonly images = input.required<readonly Image[]>();
  readonly ws = input.required<string>();
  /** The column's width: an answer's pictures. */
  readonly full = input(false);
  /** The viewer offers Edit this. */
  readonly editable = input(false);
  /** Edit this, with the picture's ref. */
  readonly edit = output<string>();

  private readonly modals = inject(ModalController);

  protected readonly layout = computed(() => mediaLayout(this.images().length));
  protected readonly tiles = computed(() => this.images().slice(0, TILES));
  protected readonly more = computed(() => Math.max(0, this.images().length - TILES));

  protected async open(index: number): Promise<void> {
    const modal = await this.modals.create({
      component: MediaViewer,
      componentProps: {
        slides: this.images().map((i) => ({ id: i.ref, ref: i.ref })),
        ws: this.ws(),
        start: index,
        onEdit: this.editable() ? (ref: string) => this.edit.emit(ref) : undefined,
      },
      cssClass: 'n-viewer',
    });
    await modal.present();
  }
}
