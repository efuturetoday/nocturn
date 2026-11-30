import {
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  Input,
  signal,
  viewChild,
  type AfterViewInit,
  type OnInit,
  type OnDestroy,
} from '@angular/core';
import { ModalController } from '@ionic/angular/standalone';
import { LucideDownload, LucideShare, LucideX } from '@lucide/angular';
import { NKey } from '../ui';
import { AttachmentImage } from './attachment-image';
import { AttachmentService } from './attachment.service';

/** How far a picture must be pulled down to close the viewer, in px. */
export const CLOSE_PULL = 110;
/** Zoom bounds, and where a double tap goes. */
const MAX_ZOOM = 5;
const TAP_ZOOM = 2.5;

/** Zoom and pan of the picture on screen. */
export interface View {
  scale: number;
  x: number;
  y: number;
}

/** A pinch: the zoom two fingers ask for, kept within bounds; back to rest when it ends below 1. */
export function pinch(start: View, startDistance: number, distance: number): View {
  const scale = Math.min(MAX_ZOOM, Math.max(0.6, start.scale * (distance / Math.max(1, startDistance))));
  return { ...start, scale };
}

/** What a released downward pull does: close past the threshold, spring back short of it. */
export function pullOutcome(dy: number): 'close' | 'rest' {
  return dy > CLOSE_PULL ? 'close' : 'rest';
}

/** One picture of the viewer: a kept image by its ref (a message's), or one on this phone by its blob
    URL (the tray's, not sent yet). */
export interface ViewerSlide {
  id: string;
  ref?: string;
  url?: string;
}

/** The slides once one is removed, and which to show: the one after it, or the new last. */
export function afterRemoval(
  slides: readonly ViewerSlide[],
  id: string,
  index: number,
): { slides: ViewerSlide[]; index: number } {
  const next = slides.filter((s) => s.id !== id);
  return { slides: next, index: Math.max(0, Math.min(index, next.length - 1)) };
}

/** The name a saved picture gets: `nocturn-` and the start of its ref, with its type's extension. */
export function savedName(slide: ViewerSlide, mime: string): string {
  const ext = mime === 'image/jpeg' ? 'jpg' : mime === 'image/webp' ? 'webp' : 'png';
  return `nocturn-${(slide.ref ?? slide.id).slice(0, 12)}.${ext}`;
}

/**
 * The full-screen viewer: a message's pictures, or the tray's before they are sent, side by side, swiped through, the whole picture on
 * the page colour. Two fingers zoom (a double tap toggles), one finger pans a zoomed picture, and a
 * pull downwards on an unzoomed one closes it, as a photo app does. Close is also the key at the top.
 * A message's picture can be saved (Download) and handed to another app (Share, where the platform
 * shares files). Opened from the tray it offers Remove too (`onRemove`), which takes the picture out
 * of the message; opened in a chat whose image model edits, Edit this (`onEdit`), which puts the
 * picture into the message being written and closes.
 */
@Component({
  selector: 'app-media-viewer',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [AttachmentImage, NKey, LucideDownload, LucideShare, LucideX],
  template: `
    <div class="bar">
      <span class="count">{{ index() + 1 }} / {{ list().length }}</span>
      @if (onRemove) {
        <button n-key type="button" class="remove" (click)="removeCurrent()">Remove</button>
      }
      @if (onEdit && current()?.ref) {
        <button n-key type="button" class="edit" (click)="editCurrent()">Edit this</button>
      }
      @if (current()?.ref) {
        <button n-key tone="bare" type="button" aria-label="Download" (click)="download()">
          <svg lucideDownload [size]="20" />
        </button>
        @if (sharesFiles) {
          <button n-key tone="bare" type="button" aria-label="Share" (click)="share()">
            <svg lucideShare [size]="20" />
          </button>
        }
      }
      <button n-key tone="bare" type="button" aria-label="Close" (click)="close()">
        <svg lucideX [size]="20" />
      </button>
    </div>
    <div
      #strip
      class="strip"
      [class.zoomed]="zoomed()"
      [style.transform]="pullTransform()"
      [style.opacity]="pullOpacity()"
      (scroll)="onScroll()"
      (pointerdown)="down($event)"
      (pointermove)="move($event)"
      (pointerup)="up($event)"
      (pointercancel)="up($event)"
      (dblclick)="toggleZoom()"
    >
      @for (slide of list(); track slide.id; let i = $index) {
        <div class="slide">
          @if (slide.ref) {
            <app-attachment-image
              fit="contain"
              [ws]="ws"
              [ref]="slide.ref"
              [alt]="'Picture ' + (i + 1) + ' of ' + list().length"
              [style.transform]="i === index() ? zoomTransform() : null"
            />
          } @else {
            <img
              class="local"
              [src]="slide.url"
              [alt]="'Picture ' + (i + 1) + ' of ' + list().length"
              draggable="false"
              [style.transform]="i === index() ? zoomTransform() : null"
            />
          }
        </div>
      }
    </div>
  `,
  styleUrl: './viewer.scss',
})
export class MediaViewer implements OnInit, AfterViewInit, OnDestroy {
  // Plain inputs: ModalController assigns componentProps onto the instance, which a signal input
  // would not survive.
  @Input() slides: readonly ViewerSlide[] = [];
  @Input() ws = '';
  @Input() start = 0;
  /** Given, the viewer offers Remove and calls this with the removed slide's id. */
  @Input() onRemove?: (id: string) => void;
  /** Given, a kept picture offers Edit this, which calls this with its ref and closes the viewer. */
  @Input() onEdit?: (ref: string) => void;

  protected readonly list = signal<ViewerSlide[]>([]);
  /** The platform hands files to other apps (the Web Share API with files: iOS, Android, Safari). */
  protected readonly sharesFiles = typeof navigator !== 'undefined' && typeof navigator.canShare === 'function';

  private readonly modals = inject(ModalController);
  private readonly attachments = inject(AttachmentService);
  private readonly strip = viewChild.required<ElementRef<HTMLElement>>('strip');

  protected readonly index = signal(0);
  protected readonly current = computed<ViewerSlide | undefined>(() => this.list()[this.index()]);
  protected readonly view = signal<View>({ scale: 1, x: 0, y: 0 });
  protected readonly pull = signal(0);
  protected readonly zoomed = computed(() => this.view().scale > 1.01);
  protected readonly zoomTransform = computed(() => {
    const v = this.view();
    return `translate(${v.x}px, ${v.y}px) scale(${v.scale})`;
  });
  protected readonly pullTransform = computed(() => (this.pull() ? `translateY(${this.pull()}px)` : null));
  protected readonly pullOpacity = computed(() => (this.pull() ? Math.max(0.3, 1 - this.pull() / 400) : null));

  private sized: ResizeObserver | null = null;
  /** The strip is on the picture it opened on: its scrolling is the owner's from here. */
  private placed = false;
  private readonly pointers = new Map<number, { x: number; y: number }>();
  private gesture: { view: View; distance: number; x: number; y: number; vertical: boolean | null } | null = null;

  ngOnInit(): void {
    this.list.set([...this.slides]);
  }

  ngAfterViewInit(): void {
    const i = Math.min(Math.max(0, this.start), this.list().length - 1);
    this.index.set(i);
    // The strip has no width until the modal is laid out: place it on the picture once it has one,
    // and again whenever its width changes (a turned phone), on the picture shown.
    const el = this.strip().nativeElement;
    this.sized = new ResizeObserver(() => {
      if (!el.clientWidth) return;
      el.scrollLeft = this.index() * el.clientWidth;
      this.placed = true;
    });
    this.sized.observe(el);
  }

  ngOnDestroy(): void {
    this.sized?.disconnect();
  }

  protected close(): void {
    void this.modals.dismiss();
  }

  /** Put the picture on screen into the message being written, and go back to write it. */
  protected editCurrent(): void {
    const ref = this.current()?.ref;
    if (!ref) return;
    this.onEdit?.(ref);
    this.close();
  }

  /** Save the picture on screen as a file (a browser's download; a phone offers it in its files). */
  protected async download(): Promise<void> {
    const slide = this.current();
    const blob = slide?.ref ? await this.attachments.file(this.ws, slide.ref).catch(() => null) : null;
    if (!slide || !blob) return;
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = savedName(slide, blob.type);
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  /** Hand the picture on screen to another app through the platform's share sheet. */
  protected async share(): Promise<void> {
    const slide = this.current();
    const blob = slide?.ref ? await this.attachments.file(this.ws, slide.ref).catch(() => null) : null;
    if (!slide || !blob) return;
    const file = new File([blob], savedName(slide, blob.type), { type: blob.type });
    if (!navigator.canShare?.({ files: [file] })) {
      await this.download();
      return;
    }
    await navigator.share({ files: [file] }).catch(() => undefined); // dismissed: nothing to say
  }

  /** Take the picture on screen out of the message; the viewer closes with the last one. */
  protected removeCurrent(): void {
    const current = this.list()[this.index()];
    if (!current) return;
    this.onRemove?.(current.id);
    const next = afterRemoval(this.list(), current.id, this.index());
    if (!next.slides.length) {
      this.close();
      return;
    }
    this.list.set(next.slides);
    this.index.set(next.index);
    this.view.set({ scale: 1, x: 0, y: 0 });
    requestAnimationFrame(() => {
      const el = this.strip().nativeElement;
      el.scrollLeft = next.index * el.clientWidth;
    });
  }

  protected onScroll(): void {
    if (!this.placed) return;
    const el = this.strip().nativeElement;
    const i = Math.round(el.scrollLeft / Math.max(1, el.clientWidth));
    if (i !== this.index()) {
      this.index.set(i);
      this.view.set({ scale: 1, x: 0, y: 0 });
    }
  }

  protected toggleZoom(): void {
    this.view.set(this.zoomed() ? { scale: 1, x: 0, y: 0 } : { scale: TAP_ZOOM, x: 0, y: 0 });
  }

  protected down(e: PointerEvent): void {
    this.pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    this.begin();
  }

  protected move(e: PointerEvent): void {
    if (!this.pointers.has(e.pointerId) || !this.gesture) return;
    this.pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    const g = this.gesture;
    const pts = [...this.pointers.values()];
    if (pts.length >= 2) {
      this.view.set(pinch(g.view, g.distance, distance(pts[0], pts[1])));
      return;
    }
    const dx = pts[0].x - g.x;
    const dy = pts[0].y - g.y;
    if (this.zoomed()) {
      this.view.set({ ...g.view, x: g.view.x + dx, y: g.view.y + dy });
      return;
    }
    // Unzoomed: a mostly vertical drag downwards pulls the picture away; sideways is the strip's.
    if (g.vertical === null && Math.hypot(dx, dy) > 8) g.vertical = Math.abs(dy) > Math.abs(dx);
    if (g.vertical) this.pull.set(Math.max(0, dy));
  }

  protected up(e: PointerEvent): void {
    this.pointers.delete(e.pointerId);
    if (this.pointers.size) {
      this.begin();
      return;
    }
    if (this.view().scale < 1) this.view.set({ scale: 1, x: 0, y: 0 });
    if (pullOutcome(this.pull()) === 'close') this.close();
    else this.pull.set(0);
    this.gesture = null;
  }

  /** A gesture restarts whenever a finger comes or goes, from where the picture is now. */
  private begin(): void {
    const pts = [...this.pointers.values()];
    this.gesture = {
      view: this.view(),
      distance: pts.length >= 2 ? distance(pts[0], pts[1]) : 0,
      x: pts[0]?.x ?? 0,
      y: pts[0]?.y ?? 0,
      vertical: null,
    };
  }
}

function distance(a: { x: number; y: number }, b: { x: number; y: number }): number {
  return Math.hypot(a.x - b.x, a.y - b.y);
}
