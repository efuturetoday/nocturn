import { ChangeDetectionStrategy, Component, computed, inject, Input, signal, type OnInit } from '@angular/core';
import { ModalController } from '@ionic/angular/standalone';
import type { Effort } from '../../core/protocol/nocturn-protocol';
import { ConnectionService } from '../../core/services/connection.service';
import {
  NButton,
  NNote,
  NOptions,
  NRow,
  NSectionHead,
  NSelect,
  NSheet,
  NState,
  NToggle,
  serverName,
  sheetOptions,
  type Choice,
} from '../ui';
import { ModelService, presetOf, type ModelChoice } from './model.service';

/** What the sheet answers with on Done; nothing on Close. */
export interface ModelSheetResult {
  choice: ModelChoice;
  /** "Use for new chats too" was on. */
  forNewChats: boolean;
}

const EFFORTS: Choice<Exclude<Effort, ''>>[] = [
  { value: 'low', label: 'Low' },
  { value: 'medium', label: 'Medium' },
  { value: 'high', label: 'High' },
];

/** A preset's one line: its provider id, and what it does not take. */
export function presetLine(p: { model: string; images: boolean; effort: boolean }, isDefault: boolean): string {
  return [p.model, isDefault ? 'the default' : '', p.images ? '' : 'no pictures', p.effort ? '' : 'no effort']
    .filter(Boolean)
    .join(' · ');
}

/**
 * The model sheet (06): the daemon's presets as an option list with one line each, effort as a square
 * selector ("how long it may think", locked with the reason on a preset that takes none), and "Use
 * for new chats too". "Use this model" answers the choice; Close, the sheet's one dismiss, leaves
 * everything as it was.
 *
 * Opened by `openModelSheet`, which the start page and the chat share.
 */
@Component({
  selector: 'app-model-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NSheet, NOptions, NSectionHead, NSelect, NRow, NToggle, NButton, NState, NNote],
  template: `
    <n-sheet [heading]="heading" dismissLabel="Close" (dismiss)="close()">
      <div class="models">
        @if (models.loaded()) {
          @if (options().length) {
            <n-options label="Model" [options]="options()" [(value)]="preset" />
          } @else {
            <n-state
              kind="empty"
              title="No models named"
              text="This server answers every chat with its one model. Its owner names more in models.json."
            />
          }
        } @else if (!connection.connected()) {
          <n-note>No connection to {{ server() }}. The models appear when it is back.</n-note>
        } @else {
          <n-state kind="loading" [rows]="3" />
        }
      </div>

      <n-section-head label="Effort" />
      <p class="hint">How long it may think.</p>
      <n-select label="Effort" [options]="efforts()" [(value)]="effort" />

      <n-row name="Use for new chats too">
        <n-toggle label="Use for new chats too" [(checked)]="forNewChats" />
      </n-row>

      <div foot>
        <button n-button kind="primary" block type="button" class="done" (click)="done()">Use this model</button>
      </div>
    </n-sheet>
  `,
  styleUrl: './model-sheet.scss',
})
export class ModelSheet implements OnInit {
  // Plain inputs: ModalController assigns componentProps onto the instance, which a signal input
  // would not survive.
  /** The choice the sheet opens on. */
  @Input() choice: ModelChoice = { model: '', effort: '' };
  /** The start page: the choice is the next new chat's. */
  @Input() newChat = false;

  protected readonly models = inject(ModelService);
  protected readonly connection = inject(ConnectionService);
  private readonly modals = inject(ModalController);

  protected readonly preset = signal<string | null>(null);
  protected readonly effort = signal<string | null>(null);
  protected readonly forNewChats = signal(false);

  protected get heading(): string {
    return this.newChat ? 'Model for the new chat' : 'Model for this chat';
  }
  protected readonly server = computed(() => serverName(this.connection.currentUrl()));

  protected readonly options = computed<Choice[]>(() =>
    this.models.presets().map((p) => ({
      value: p.name,
      label: p.label || p.name,
      sub: presetLine(p, p.name === this.models.defaultName()),
    })),
  );

  private readonly chosen = computed(() =>
    presetOf(this.models.presets(), this.models.defaultName(), { model: this.preset() ?? '', effort: '' }),
  );

  protected readonly efforts = computed<Choice[]>(() => {
    const p = this.chosen();
    if (!p || p.effort) return EFFORTS;
    return EFFORTS.map((e, i) => ({
      ...e,
      locked: true,
      reason: i === 0 ? `${p.label || p.name} takes no effort: it answers without thinking first.` : undefined,
    }));
  });

  ngOnInit(): void {
    const c = this.choice;
    this.preset.set(this.models.presetFor(c)?.name ?? (c.model || null));
    this.effort.set(c.effort || null);
  }

  protected close(): void {
    void this.modals.dismiss(null, 'cancel');
  }

  protected done(): void {
    const original = this.choice;
    const picked = this.preset() ?? '';
    // The default stays "the default" (""), so it follows the owner's models.json, unless another
    // preset was picked.
    const model = !original.model && picked === this.models.presetFor(original)?.name ? '' : picked;
    const result: ModelSheetResult = {
      choice: { model, effort: (this.effort() ?? '') as Effort },
      forNewChats: this.forNewChats(),
    };
    void this.modals.dismiss(result, 'done');
  }
}

/** Open the model sheet on a choice; the result on Done, null on Close. */
export async function openModelSheet(
  modals: ModalController,
  choice: ModelChoice,
  newChat: boolean,
): Promise<ModelSheetResult | null> {
  const modal = await modals.create({
    ...sheetOptions(),
    component: ModelSheet,
    componentProps: { choice, newChat },
  });
  // As tall as its content: the list is as long as the owner's models.json.
  modal.style.setProperty('--height', 'auto');
  await modal.present();
  const { data, role } = await modal.onDidDismiss<ModelSheetResult>();
  return role === 'done' && data ? data : null;
}
