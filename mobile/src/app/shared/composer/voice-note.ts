import { Injectable, inject, signal } from '@angular/core';
import { Preferences } from '@capacitor/preferences';
import type { Audio } from '../../core/protocol/nocturn-protocol';
import { WorkspaceService } from '../../core/services/workspace.service';
import { AttachmentService, type Upload } from '../media/attachment.service';
import type { Recording } from './recorder';

/** How long a voice note may run before it is sent by itself, as the owner chose (Settings, Voice). */
export const MAX_LENGTH_CHOICES = [30_000, 60_000, 120_000, 300_000] as const;
export const DEFAULT_MAX_LENGTH_MS = 120_000;
const MAX_LENGTH_KEY = 'nocturn.voiceNotes.maxMs';

/** The max length kept as text, or the default for anything that is not one of the choices. */
export function parseMaxLength(raw: string | null | undefined): number {
  const n = Number(raw);
  return (MAX_LENGTH_CHOICES as readonly number[]).includes(n) ? n : DEFAULT_MAX_LENGTH_MS;
}

/** The voice notes' settings on this phone: how long one may run. */
@Injectable({ providedIn: 'root' })
export class VoiceNoteSettings {
  private readonly _maxMs = signal(DEFAULT_MAX_LENGTH_MS);
  readonly maxMs = this._maxMs.asReadonly();

  constructor() {
    void Preferences.get({ key: MAX_LENGTH_KEY }).then(({ value }) => this._maxMs.set(parseMaxLength(value)));
  }

  setMaxMs(ms: number): void {
    const v = parseMaxLength(String(ms));
    this._maxMs.set(v);
    void Preferences.set({ key: MAX_LENGTH_KEY, value: String(v) });
  }
}

/** A voice note the server kept: the recording a submit names, and its words when they were written
    down ('' for a model that hears the recording itself). */
export interface SentVoiceNote {
  audio: Audio;
  transcript: string;
}

/** Where a voice note being sent is: going up and being written down, or refused with why. */
export type VoiceNoteState =
  { phase: 'idle' } | { phase: 'sending'; durationMs: number } | { phase: 'failed'; durationMs: number; error: string };

/**
 * A recording on its way to becoming a message: uploaded like a picture (`POST /attachments/{ws}`),
 * answered with its ref and the words the server heard in it (ADR-31). Provided per page beside the
 * composer, as the pictures are. A failed one is kept until it is sent again or thrown away.
 */
@Injectable()
export class VoiceNoteDraft {
  private readonly service = inject(AttachmentService);
  private readonly workspaces = inject(WorkspaceService);

  private readonly _state = signal<VoiceNoteState>({ phase: 'idle' });
  readonly state = this._state.asReadonly();
  private pending: Recording | null = null;
  private transcribe = false;
  private upload: Upload | null = null;

  /** Send a recording up, written down by the server when `transcribe` (the chat's model hears no
      audio); the kept voice note, or null when it failed (`state` says why). */
  async send(rec: Recording, transcribe: boolean): Promise<SentVoiceNote | null> {
    this.pending = rec;
    this.transcribe = transcribe;
    const ws = this.workspaces.active();
    this._state.set({ phase: 'sending', durationMs: rec.durationMs });
    try {
      if (!ws) throw new Error('No workspace is selected.');
      this.upload = this.service.upload(ws, rec.blob, undefined, 'audio', transcribe);
      const kept = await this.upload.done;
      if (this.pending !== rec) return null;
      // The bytes are on this phone: playing the sent note needs no fetch.
      this.service.prime(ws, kept.ref, rec.blob);
      this.pending = null;
      this._state.set({ phase: 'idle' });
      return {
        audio: { ref: kept.ref, mime: kept.mime, durationMs: Math.round(rec.durationMs) },
        transcript: kept.transcript ?? '',
      };
    } catch (err) {
      if (this.pending !== rec) return null;
      const error = err instanceof Error ? err.message : 'The voice note could not be sent.';
      this._state.set({ phase: 'failed', durationMs: rec.durationMs, error });
      return null;
    } finally {
      this.upload = null;
    }
  }

  /** Send the failed recording again. */
  retry(): Promise<SentVoiceNote | null> {
    return this.pending ? this.send(this.pending, this.transcribe) : Promise.resolve(null);
  }

  /** Throw the failed or sending recording away. */
  discard(): void {
    this.upload?.abort();
    this.pending = null;
    this._state.set({ phase: 'idle' });
  }
}
