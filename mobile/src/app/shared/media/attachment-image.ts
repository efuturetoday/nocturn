import { ChangeDetectionStrategy, Component, effect, inject, input, signal } from '@angular/core';
import { AttachmentService } from './attachment.service';

/**
 * One kept image, fetched with the device's bearer and shown through a blob URL that it revokes when
 * it goes (ADR-30: the bearer never rides in an `<img src>`). While it loads it is a flat block in
 * `rule`; when it cannot be had it says so in a cap line. The effect's cleanup is the revoke, on a
 * new ref and on destroy alike.
 */
@Component({
  selector: 'app-attachment-image',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (url(); as u) {
      <img [src]="u" [alt]="alt()" draggable="false" />
    } @else if (failed()) {
      <span class="failed">{{ failed() }}</span>
    }
  `,
  styleUrl: './attachment-image.scss',
  host: {
    '[class.loading]': '!url() && !failed()',
    '[class.contain]': "fit() === 'contain'",
    '[attr.aria-busy]': '!url() && !failed()',
  },
})
export class AttachmentImage {
  readonly ws = input.required<string>();
  readonly ref = input.required<string>();
  readonly alt = input('Picture');
  /** `cover` crops to the box (a tile); `contain` shows the whole picture in it (the viewer). */
  readonly fit = input<'cover' | 'contain'>('cover');

  private readonly service = inject(AttachmentService);
  protected readonly url = signal<string | null>(null);
  protected readonly failed = signal<string | null>(null);

  constructor() {
    effect((onCleanup) => {
      const ws = this.ws();
      const ref = this.ref();
      let live = true;
      let made: string | null = null;
      this.failed.set(null);
      this.service.file(ws, ref).then(
        (blob) => {
          if (!live) return;
          made = URL.createObjectURL(blob);
          this.url.set(made);
        },
        () => live && this.failed.set('Not available'),
      );
      onCleanup(() => {
        live = false;
        if (made) URL.revokeObjectURL(made);
        this.url.set(null);
      });
    });
  }
}
