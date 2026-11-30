import { Injectable, computed, inject, signal } from '@angular/core';
import { ActionSheetController, ModalController } from '@ionic/angular/standalone';
import type { Image } from '../../core/protocol/nocturn-protocol';
import { ModelService, type ModelChoice } from '../model/model.service';
import { openModelSheet } from '../model/model-sheet';
import { PendingAttachments } from './pending-attachments';
import { cancelled, pickImages, type PickSource } from './picker';
import { MediaViewer } from './viewer';

/**
 * What the composer writes besides its text, for the page it sits on: the pictures picked for the
 * message (`PendingAttachments`) and the model it goes to. The start page and a chat provide one
 * each (with `PendingAttachments` beside it), so the two composers behave the same.
 *
 * `chatId` names the chat being written to; null is the start page, where the choice is the one the
 * next new chat is started on.
 */
@Injectable()
export class ComposerDraft {
  readonly pending = inject(PendingAttachments);
  private readonly models = inject(ModelService);
  private readonly sheets = inject(ActionSheetController);
  private readonly modals = inject(ModalController);

  readonly chatId = signal<string | null>(null);
  /** The start page's choice, until the chat it starts takes it. */
  private readonly next = signal<ModelChoice | null>(null);

  readonly choice = computed<ModelChoice>(() => {
    const id = this.chatId();
    return id ? this.models.choiceOf(id) : (this.next() ?? this.models.newChats());
  });
  readonly modelLabel = computed(() => this.models.label(this.choice(), ' · '));
  /** The microphone shows: the chosen model hears audio, or the server writes voice notes down. It
      follows the model chip. */
  readonly voiceNotes = computed(() => this.models.takesVoiceNotes(this.choice()));
  /** A voice note for the chosen model is written down first: it hears no audio. */
  readonly transcribe = computed(() => this.models.needsTranscript(this.choice()));
  /** Why the chosen model cannot take pictures, or null. */
  readonly imagesRefused = computed(() => this.models.imagesRefused(this.choice()));

  /** The composer's one line: the model refuses the pictures in the tray, one failed, or a pick was
      cut short. */
  readonly note = computed(() => {
    const refused = this.imagesRefused();
    if (refused && this.pending.count()) return `${refused} Remove them or choose another model.`;
    const failure = this.pending.failure();
    if (failure) return failure;
    return this.pending.refused();
  });
  /** The message may go: every picture is up, and the model takes them. */
  readonly ready = computed(() => this.pending.ready() && !(this.pending.count() && this.imagesRefused()));

  /** The `+` key: Camera, Photos, Files, or — when the model takes no pictures — why not, and the way
      to a model that does. */
  async attach(): Promise<void> {
    const refused = this.imagesRefused();
    if (refused) {
      const sheet = await this.sheets.create({
        cssClass: 'n-overlay',
        header: `${refused} Choose a model that does to send them.`,
        buttons: [
          { text: 'Choose model', handler: () => void this.chooseModel() },
          { text: 'Cancel', role: 'cancel' },
        ],
      });
      await sheet.present();
      return;
    }
    const room = this.pending.room();
    if (room <= 0) {
      this.pending.refused.set(`At most ${this.pending.limit()} pictures in one message.`);
      return;
    }
    const pick = (source: PickSource) => () => void this.pick(source, room);
    const sheet = await this.sheets.create({
      cssClass: 'n-overlay',
      buttons: [
        { text: 'Camera', handler: pick('camera') },
        { text: 'Photos', handler: pick('photos') },
        { text: 'Files', handler: pick('files') },
        { text: 'Cancel', role: 'cancel' },
      ],
    });
    await sheet.present();
  }

  /** The model chip: the sheet, then the choice where it belongs. */
  async chooseModel(): Promise<void> {
    const result = await openModelSheet(this.modals, this.choice(), !this.chatId());
    if (!result) return;
    const id = this.chatId();
    if (id) this.models.configure(id, result.choice);
    else this.next.set(result.choice);
    if (result.forNewChats) this.models.setNewChats(result.choice);
  }

  /** A tray thumbnail: the tray's pictures large, from that one, each with Remove. */
  async view(id: string): Promise<void> {
    const items = this.pending.items();
    const start = Math.max(
      0,
      items.findIndex((i) => i.id === id),
    );
    const modal = await this.modals.create({
      component: MediaViewer,
      componentProps: {
        slides: items.map((i) => ({ id: i.id, url: i.url })),
        start,
        onRemove: (removed: string) => this.pending.remove(removed),
      },
      cssClass: 'n-viewer',
    });
    await modal.present();
  }

  /** Edit this: the chat's picture goes into the message being written, for the image tool to change
      as the words say. A model that takes no pictures is told in the composer's line, as for any. */
  async quote(ws: string, image: Image): Promise<void> {
    await this.pending.addKept(ws, image);
  }

  /** A message is going: its pictures, and the model it goes to. The start page's choice is spent. */
  take(): { images: Image[]; choice: ModelChoice } {
    const choice = this.choice();
    this.next.set(null);
    return { images: this.pending.take(), choice };
  }

  private async pick(source: PickSource, room: number): Promise<void> {
    try {
      const files = await pickImages(source, room);
      if (files.length) this.pending.add(files);
    } catch (err) {
      if (!cancelled(err)) {
        this.pending.refused.set(
          source === 'camera' ? 'The camera could not be opened.' : 'The pictures could not be read.',
        );
      }
    }
  }
}
