import {
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
import { NgComponentOutlet } from '@angular/common';
import type { Block, Detail } from '../../core/protocol/nocturn-protocol';
import { ToastService } from '../../core/services/toast.service';
import { BLOCK_CONTROLS, type UseControl } from '../widgets';
import { frameBlock, type LiveControl, type UseLiveControl } from './live';

/** A detail a drill-in answered, as the shell shows it in a sheet: what it is called and its block. */
export interface LiveDetail {
  label: string;
  block: Block;
}

/**
 * A live block's controls row: each control drawn by its kind's renderer from `BLOCK_CONTROLS`, a kind
 * this app does not know left out (the daemon still has it). Using one goes through the place's
 * `use`; its answer is handled the way its kind says: a detail goes up to the shell, which shows it
 * as a block in a sheet; an answer is said in a toast; a choice's new frame arrives as the block's
 * next update. While an answer is awaited that control is disabled, all of them while offline.
 */
@Component({
  selector: 'app-block-controls',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgComponentOutlet],
  template: `
    @if (rows().length) {
      <div class="controls">
        @for (c of rows(); track $index) {
          @if (c.renderer; as r) {
            <ng-container
              [ngComponentOutlet]="r"
              [ngComponentOutletInputs]="{ model: c.model, disabled: offline() || busy() === $index, use: c.use }"
            />
          }
        }
      </div>
    }
  `,
  styleUrl: './controls.scss',
})
export class BlockControls {
  readonly controls = input.required<readonly LiveControl[]>();
  readonly use = input.required<UseLiveControl>();
  readonly offline = input(false, { transform: booleanAttribute });
  /** The title of the block, for a detail that names nothing itself. */
  readonly title = input('');

  /** A drill-in answered: show this. */
  readonly detail = output<LiveDetail>();

  private readonly toasts = inject(ToastService);
  /** The control whose answer is awaited. */
  protected readonly busy = signal(-1);

  protected readonly rows = computed(() =>
    this.controls().map((c, i) => ({
      renderer: BLOCK_CONTROLS[c.kind]?.renderer ?? null,
      model: c.model,
      use: ((input?: Record<string, unknown>) => void this.run(i, input)) as UseControl,
    })),
  );
  /** The control a tap on the drawing uses: the first that opens on a tap, or -1. */
  readonly onTap = computed(() => this.controls().findIndex((c) => BLOCK_CONTROLS[c.kind]?.opensOnTap));

  /** Use the control a tap on the drawing uses, if there is one and the block can be reached. */
  tap(): void {
    const i = this.onTap();
    if (i >= 0 && !this.offline()) void this.run(i);
  }

  /** Use a control and do with its answer what its kind says. */
  private async run(index: number, input?: Record<string, unknown>): Promise<void> {
    const c = this.controls()[index];
    const kind = c ? BLOCK_CONTROLS[c.kind] : undefined;
    if (!c || !kind) return;
    this.busy.set(index);
    const answer = await this.use()(index, input);
    this.busy.set(-1);
    if (!answer.ok) return; // the refusal reached the toast already, as every server error does
    if (kind.answer === 'detail' && isDetail(answer.result)) {
      const label = (c.model as { label?: string } | undefined)?.label ?? this.title();
      this.detail.emit({ label, block: frameBlock(answer.result.kind, answer.result.model, label) });
    } else if (kind.answer === 'say' && answer.result && typeof answer.result === 'object') {
      const text = (answer.result as { answer?: unknown }).answer;
      if (typeof text === 'string' && text) void this.toasts.show(text);
    }
  }
}

function isDetail(v: unknown): v is Detail {
  return !!v && typeof v === 'object' && typeof (v as Detail).kind === 'string' && 'model' in v;
}
