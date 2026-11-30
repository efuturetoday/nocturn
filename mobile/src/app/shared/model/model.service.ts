import { Injectable, computed, effect, inject, signal } from '@angular/core';
import { Preferences } from '@capacitor/preferences';
import type { Effort, ImageModel, ModelPreset, ServerEvent, VoiceNotes } from '../../core/protocol/nocturn-protocol';
import { ConnectionService } from '../../core/services/connection.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { ChatListService } from '../../core/services/chat-list.service';

/** A chat's model and effort as the daemon keeps them: a preset's name and an effort, "" for the
    daemon's default preset and the model's own effort. */
export interface ModelChoice {
  model: string;
  effort: Effort;
}

/** What a new chat runs on until the owner says otherwise with "Use for new chats too": the daemon's
    default preset at medium effort. */
export const APP_DEFAULT: ModelChoice = { model: '', effort: 'medium' };

const NEW_CHATS_KEY = 'nocturn.model.newChats';

/** The preset a choice runs on: the one it names, else the daemon's default, else none (a daemon
    that names no presets answers every chat with its one model). */
export function presetOf(presets: readonly ModelPreset[], fallback: string, choice: ModelChoice): ModelPreset | null {
  return presets.find((p) => p.name === choice.model) ?? presets.find((p) => p.name === fallback) ?? presets[0] ?? null;
}

/** How a voice note reaches a preset: as its recording when it hears audio, written down when the
    server has a transcriber, else not at all (the microphone does not show). */
export function voiceNoteRoute(
  preset: ModelPreset | null,
  transcriber: VoiceNotes | null,
): 'direct' | 'transcribe' | null {
  if (preset?.audio) return 'direct';
  return transcriber ? 'transcribe' : null;
}

/** The effort a choice really asks for: none on a preset that takes no effort. */
export function effectiveEffort(preset: ModelPreset | null, choice: ModelChoice): Effort {
  return preset && !preset.effort ? '' : choice.effort;
}

/** A choice in words: `Standard · medium` in the composer's chip, `Standard / medium` in a header. */
export function choiceLabel(preset: ModelPreset | null, choice: ModelChoice, sep: ' · ' | ' / '): string {
  const name = preset?.label || preset?.name || 'Default';
  const effort = effectiveEffort(preset, choice);
  return effort ? `${name}${sep}${effort}` : name;
}

/**
 * The model presets the daemon offers (`model.list`) and which one each chat runs on.
 *
 * A chat's choice is the daemon's (`chat.configure` keeps it in the chat's meta, `chat.configured`
 * tells every device), so this service holds no truth of its own about an existing chat: it reads the
 * chat list's meta and lays what `chat.configured` said since on top. The one thing it keeps is what
 * a NEW chat starts on, on this phone, as "Use for new chats too" set it.
 */
@Injectable({ providedIn: 'root' })
export class ModelService {
  private readonly conn = inject(ConnectionService);
  private readonly workspaces = inject(WorkspaceService);
  private readonly chatList = inject(ChatListService);

  private readonly _presets = signal<ModelPreset[]>([]);
  private readonly _default = signal('');
  private readonly _loaded = signal(false);
  /** The presets in the owner's order. */
  readonly presets = this._presets.asReadonly();
  /** The preset a chat that names none runs on. */
  readonly defaultName = this._default.asReadonly();
  /** `model.list` has been answered since the connection opened. */
  readonly loaded = this._loaded.asReadonly();
  private readonly _voiceNotes = signal<VoiceNotes | null>(null);
  /** The daemon takes voice notes, and who it has write them down; null: it takes none, and the
      composer offers no microphone. */
  readonly voiceNotes = this._voiceNotes.asReadonly();
  private readonly _imageModel = signal<ImageModel | null>(null);
  /** The model the image tools draw with; null: the daemon makes no pictures. An approval of an image
      tool names it, and a picture offers "Edit this" when it edits. */
  readonly imageModel = this._imageModel.asReadonly();

  private readonly _newChats = signal<ModelChoice>(APP_DEFAULT);
  /** What a new chat starts on. */
  readonly newChats = this._newChats.asReadonly();

  /** chat.configured since the list was last read, by chat id. */
  private readonly configured = signal<ReadonlyMap<string, ModelChoice>>(new Map());

  private readonly metaChoices = computed(() => {
    const out = new Map<string, ModelChoice>();
    for (const c of this.chatList.chats()) out.set(c.id, { model: c.model ?? '', effort: c.effort ?? '' });
    return out;
  });

  constructor() {
    this.conn.onEvent((e) => this.reduce(e));
    effect(() => {
      if (this.conn.state() === 'connected') this.conn.send({ cmd: 'model.list' });
      else this._loaded.set(false);
    });
    void Preferences.get({ key: NEW_CHATS_KEY }).then(({ value }) => {
      const saved = parseChoice(value);
      if (saved) this._newChats.set(saved);
    });
  }

  /** The choice of a chat; `null` is the start page, which writes the next new chat. */
  choiceOf(chatId: string | null | undefined): ModelChoice {
    if (!chatId) return this._newChats();
    return this.configured().get(chatId) ?? this.metaChoices().get(chatId) ?? this._newChats();
  }

  presetFor(choice: ModelChoice): ModelPreset | null {
    return presetOf(this._presets(), this._default(), choice);
  }

  label(choice: ModelChoice, sep: ' · ' | ' / '): string {
    return choiceLabel(this.presetFor(choice), choice, sep);
  }

  /** A voice note can go with this choice: its preset hears audio, or the server writes voice notes
      down. */
  takesVoiceNotes(choice: ModelChoice): boolean {
    return voiceNoteRoute(this.presetFor(choice), this._voiceNotes()) !== null;
  }

  /** The server must write a voice note down for this choice: its preset hears no audio. */
  needsTranscript(choice: ModelChoice): boolean {
    return voiceNoteRoute(this.presetFor(choice), this._voiceNotes()) !== 'direct';
  }

  /** Why a choice cannot carry pictures, or null when it can. Unknown presets do not refuse: the
      daemon is asked, and it answers. */
  imagesRefused(choice: ModelChoice): string | null {
    const preset = this.presetFor(choice);
    return preset && !preset.images ? `${preset.label || preset.name} takes no pictures.` : null;
  }

  /** Set a chat's model and effort from its next message on. A chat that has not begun may be
      configured too, so a new chat is configured before its first message. */
  configure(chatId: string, choice: ModelChoice): void {
    const ws = this.workspaces.active();
    if (!ws) return;
    this.configured.update((m) => new Map(m).set(chatId, choice));
    this.conn.send({ cmd: 'chat.configure', ws, kind: 'user', id: chatId, model: choice.model, effort: choice.effort });
  }

  /** What new chats start on from now, on this phone. */
  setNewChats(choice: ModelChoice): void {
    this._newChats.set(choice);
    void Preferences.set({ key: NEW_CHATS_KEY, value: JSON.stringify(choice) });
  }

  private reduce(e: ServerEvent): void {
    switch (e.type) {
      case 'model.list':
        this._presets.set(e.presets ?? []);
        this._default.set(e.default ?? '');
        this._voiceNotes.set(e.voiceNotes ?? null);
        this._imageModel.set(e.imageModel ?? null);
        this._loaded.set(true);
        break;
      case 'chat.configured':
        if (e.ws === this.workspaces.active() && e.kind !== 'agent') {
          this.configured.update((m) => new Map(m).set(e.id, { model: e.model ?? '', effort: e.effort ?? '' }));
        }
        break;
      case 'chat.list':
        // The list is the daemon's word again for every chat in it; a chat configured before its first
        // message is not in it yet and keeps what chat.configured said.
        if (e.kind !== 'agent' && e.ws === this.workspaces.active()) {
          const listed = new Set(e.chats.map((c) => c.id));
          this.configured.update((m) => new Map([...m].filter(([id]) => !listed.has(id))));
        }
        break;
    }
  }
}

function parseChoice(value: string | null): ModelChoice | null {
  if (!value) return null;
  try {
    const v = JSON.parse(value) as Partial<ModelChoice>;
    const efforts: Effort[] = ['', 'low', 'medium', 'high'];
    if (typeof v.model !== 'string' || !efforts.includes(v.effort as Effort)) return null;
    return { model: v.model, effort: v.effort as Effort };
  } catch {
    return null;
  }
}
