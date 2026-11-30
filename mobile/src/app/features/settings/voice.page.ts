import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { IonContent } from '@ionic/angular/standalone';
import { NNote, NPageHeader, NPageBody, NRow, NSectionHead, NSelect, type Choice } from '../../shared/ui';
import { ModelService } from '../../shared/model/model.service';
import { MAX_LENGTH_CHOICES, VoiceNoteSettings } from '../../shared/composer/voice-note';
import { Navigator } from '../../core/navigation/navigator';

/** A max length as the selector names it: `30 S`, `2 MIN`. */
export function lengthLabel(ms: number): string {
  return ms < 60_000 ? `${ms / 1000} s` : `${ms / 60_000} min`;
}

/**
 * Voice. Two things: voice notes, recorded in the composer and written down on the server, and
 * spoken sessions. The daemon owns who writes a voice note down (`model.list`'s `voiceNotes`) and the
 * voice provider, language and voice of a session; this page says who and where. What this phone
 * holds is how long a voice note may run, and what voice may do is in Permissions.
 */
@Component({
  selector: 'app-voice-settings',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonContent, NPageHeader, NPageBody, NSectionHead, NRow, NNote, NSelect],
  template: `
    <n-page-header heading="Voice" sub="This app" back="/app/settings" />
    <ion-content>
      <n-page-body>
        <n-section-head label="Voice notes" />
        @if (hearing().length || models.voiceNotes()) {
          @if (hearing().length) {
            <n-row name="Heard by" [sub]="hearing().join(', ') + ' · these models get the recording itself'" wrap />
          }
          <n-row name="Written down by" [sub]="writtenBy()" wrap />
          <n-row name="Longest note" sub="Sent by itself when it gets this long" wrap>
            <n-select
              label="Longest note"
              size="sm"
              [options]="lengths"
              [value]="String(settings.maxMs())"
              (valueChange)="setLength($event)"
            />
          </n-row>
          <n-note tone="info">
            Hold the microphone in an empty composer to record. The server keeps the recording beside the chat. A model
            that hears audio gets the recording; any other reads what was written down, and without a service to write
            it down the microphone does not show for it.
          </n-note>
        } @else {
          <n-row name="Off on this server" sub="No model hears audio, and nothing writes recordings down"
            ><span>off</span></n-row
          >
        }

        <n-section-head label="Spoken sessions" />
        <n-row name="Language" sub="Set on the server"><span>server</span></n-row>
        <n-row name="Voice" sub="Set on the server"><span>server</span></n-row>
        <n-row name="Start" sub="The waveform key in a chat's header and on the start page" wrap><span>header</span></n-row>

        <n-section-head label="What voice may do" />
        <n-row
          name="Voice in the tree"
          sub="Its own column: what it may do, what it asks, what it cannot"
          nav
          (click)="permissions()"
        />
        <n-note tone="info">
          A spoken request asks the same way a typed one does. Anything you have not allowed for voice waits for
          your answer on screen.
        </n-note>
      </n-page-body>
    </ion-content>
  `,
  styleUrl: './list.page.scss',
  host: { class: 'ion-page' },
})
export class VoiceSettingsPage {
  private readonly navigator = inject(Navigator);
  protected readonly models = inject(ModelService);
  protected readonly settings = inject(VoiceNoteSettings);
  protected readonly String = String;
  /** The presets that hear a voice note as it is. */
  protected readonly hearing = computed(() =>
    this.models
      .presets()
      .filter((p) => p.audio)
      .map((p) => p.label || p.name),
  );
  /** Who writes a voice note down for the other presets, and so where its recording goes. */
  protected readonly writtenBy = computed(() => {
    const notes = this.models.voiceNotes();
    return notes
      ? `${notes.by} · for the other models; the recording goes there, its words are the message`
      : 'Nobody: the other models take no voice notes';
  });
  protected readonly lengths: Choice[] = MAX_LENGTH_CHOICES.map((ms) => ({
    value: String(ms),
    label: lengthLabel(ms),
  }));

  protected setLength(value: string | null): void {
    if (value) this.settings.setMaxMs(Number(value));
  }

  protected permissions(): void {
    void this.navigator.open(['/app/permissions']);
  }
}
