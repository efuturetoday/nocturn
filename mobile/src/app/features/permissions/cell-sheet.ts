import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import type { Cell, PermissionCell, PermissionNode } from '../../core/protocol/nocturn-protocol';
import { NButton, NFact, NNote, NSheet, NSwitch3 } from '../../shared/ui';
import { ANY, allowBlocked, patternLabel, typeWords } from './permission-model';

/** What the cell sheet edits: one holder's cell at one place. */
export interface CellTarget {
  holder: string;
  holderLabel: string;
  node: PermissionNode;
  pattern: string | null;
  cell: PermissionCell;
  /** The cell's origin in words. */
  where: string;
  locked: boolean;
}

/**
 * The sheet a tree row's cell opens: Allow / Ask / Off for one holder at one place, and Back to
 * default where a rule sits here. Allow on a tool that takes targets is not offered; the sheet says
 * to allow a target instead, and offers Any host as what it is, a blank cheque.
 */
@Component({
  selector: 'app-cell-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NSheet, NSwitch3, NFact, NNote, NButton],
  template: `
    @let t = at();
    <n-sheet [ident]="place()" [heading]="heading()" dismissLabel="Close" (dismiss)="closed.emit()">
      <div class="body">
        <n-fact label="Now" [note]="t.where">{{ t.cell.cell }}</n-fact>
        <div class="switch">
          <n-switch3
            [value]="t.cell.cell"
            [unavailable]="blocked() ? ['allow'] : []"
            [disabled]="!online()"
            [label]="t.holderLabel + ' at ' + place()"
            (valueChange)="choose($event)"
          />
        </div>
        @if (blocked(); as why) {
          <p class="why">{{ why }}</p>
          @if (t.node.kind === 'tool' && t.node.type && !t.pattern) {
            <div class="row">
              <button n-button small type="button" [disabled]="!online()" (click)="allowAny.emit()">
                Allow {{ anyLabel() }}
              </button>
              <button n-button small type="button" (click)="open.emit()">Add a {{ one() }}</button>
            </div>
          }
        }
        @if (t.pattern === any && t.cell.cell === 'allow') {
          <n-note tone="ask">{{ anyLabel() }} is a blank cheque: every {{ one() }} passes.</n-note>
        }
        @if (!online()) {
          <p class="why">Offline: changes wait until the connection is back.</p>
        }
        <div class="row">
          @if (t.cell.origin === 'set') {
            <button n-button type="button" [grow]="1" [disabled]="!online()" (click)="reset.emit()">
              Back to default
            </button>
          }
          <button n-button type="button" [grow]="1" (click)="open.emit()">Open {{ t.node.name }}</button>
        </div>
      </div>
    </n-sheet>
  `,
  styleUrl: './cell-sheet.scss',
})
export class CellSheet {
  readonly at = input.required<CellTarget>();
  readonly online = input(true);
  /** The owner chose a cell. */
  readonly chosen = output<Cell>();
  readonly reset = output<void>();
  readonly allowAny = output<void>();
  readonly open = output<void>();
  readonly closed = output<void>();

  protected readonly any = ANY;
  protected readonly place = computed(() => {
    const t = this.at();
    return t.pattern === null ? t.node.name : `${t.node.name} · ${patternLabel(t.pattern, t.node.type)}`;
  });
  protected readonly heading = computed(() => `What may ${this.at().holderLabel} do here?`);
  protected readonly blocked = computed(() => {
    const t = this.at();
    return allowBlocked(t.node, t.pattern, t.holder, t.locked);
  });
  protected readonly anyLabel = computed(() => typeWords(this.at().node.type).any);
  protected readonly one = computed(() => typeWords(this.at().node.type).one);

  protected choose(c: Cell | null): void {
    if (c && c !== this.at().cell.cell) this.chosen.emit(c);
  }
}
