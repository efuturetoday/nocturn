import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  signal,
  type OnDestroy,
} from '@angular/core';
import { LucidePause, LucidePlay } from '@lucide/angular';
import type { Audio as Recording } from '../../core/protocol/nocturn-protocol';
import { AttachmentService } from '../media/attachment.service';
import { clockOf } from '../composer/hold';
import { NKey, NTrack } from '../ui';

/** What the readout beside the play key says: the length at rest, the time played while playing or
    paused part-way. */
export function voiceClock(durationMs: number, playedMs: number, playing: boolean): string {
  return playing || playedMs > 0 ? `${clockOf(playedMs)} / ${clockOf(durationMs)}` : clockOf(durationMs);
}

/**
 * A voice note's recording, in the owner's box above its words: a square play key, the length, and a
 * thin track of what has been played. No waveform. The bytes are fetched once, with the device's
 * bearer (`AttachmentService.file`), and played from a blob URL; one just sent plays from what this
 * phone recorded.
 */
@Component({
  selector: 'app-voice-note',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NKey, NTrack, LucidePlay, LucidePause],
  template: `
    <button
      n-key
      type="button"
      class="play"
      [attr.aria-label]="playing() ? 'Pause voice note' : 'Play voice note'"
      [disabled]="!!failed()"
      (click)="toggle()"
    >
      @if (playing()) {
        <svg lucidePause [size]="16" [strokeWidth]="1.5" />
      } @else {
        <svg lucidePlay [size]="16" [strokeWidth]="1.5" />
      }
    </button>
    <div class="line">
      <span class="cap">{{ failed() || 'Voice' }}</span>
      <n-track tone="text" [value]="share()" />
    </div>
    <span class="clock">{{ readout() }}</span>
  `,
  styleUrl: './voice-note.scss',
})
export class VoiceNoteComponent implements OnDestroy {
  readonly audio = input.required<Recording>();
  readonly ws = input.required<string>();

  private readonly service = inject(AttachmentService);
  private element: HTMLAudioElement | null = null;
  private url: string | null = null;

  protected readonly playing = signal(false);
  protected readonly playedMs = signal(0);
  protected readonly failed = signal<string | null>(null);
  /** The length as the recording itself says once loaded; the recorder's word until then. */
  private readonly lengthMs = signal(0);

  protected readonly durationMs = computed(() => this.lengthMs() || this.audio().durationMs);
  protected readonly share = computed(() => (this.durationMs() ? this.playedMs() / this.durationMs() : 0));
  protected readonly readout = computed(() => voiceClock(this.durationMs(), this.playedMs(), this.playing()));

  constructor() {
    // Another recording in the same place (a reused row): start again from its beginning.
    effect(() => {
      this.audio();
      this.reset();
    });
  }

  ngOnDestroy(): void {
    this.reset();
  }

  protected async toggle(): Promise<void> {
    if (this.playing()) {
      this.element?.pause();
      return;
    }
    try {
      const el = await this.load();
      await el.play();
    } catch {
      this.failed.set('Not available');
    }
  }

  private async load(): Promise<HTMLAudioElement> {
    if (this.element) return this.element;
    const blob = await this.service.file(this.ws(), this.audio().ref);
    this.url = URL.createObjectURL(blob);
    const el = new Audio(this.url);
    el.onplay = () => this.playing.set(true);
    el.onpause = () => this.playing.set(false);
    el.ontimeupdate = () => this.playedMs.set(el.currentTime * 1000);
    el.onloadedmetadata = () => Number.isFinite(el.duration) && this.lengthMs.set(el.duration * 1000);
    el.onended = () => {
      this.playing.set(false);
      this.playedMs.set(0);
    };
    this.element = el;
    return el;
  }

  private reset(): void {
    this.element?.pause();
    this.element = null;
    if (this.url) URL.revokeObjectURL(this.url);
    this.url = null;
    this.playing.set(false);
    this.playedMs.set(0);
    this.lengthMs.set(0);
    this.failed.set(null);
  }
}
