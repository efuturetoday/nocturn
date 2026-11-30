import { ChangeDetectionStrategy, Component } from '@angular/core';
import { CallEditor, type CallEdit } from './call-editor';
import { WorkBlockBase, type WorkBlockKind } from './work-block';

/** `call`: a draft's parked call, as an editor built from the tool's input schema (`call-editor.ts`),
    editable while the page takes the owner's edits (`emit.callEdit`), read-only otherwise. */
@Component({
  selector: 'app-work-call-block',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [CallEditor],
  template: `
    @if (item().call; as call) {
      <app-call-editor
        [call]="call"
        [item]="item().id"
        [ws]="ws()"
        [readonly]="!emit().callEdit"
        (edit)="edited($event)"
      />
    }
  `,
  styleUrl: './call-block.scss',
})
export class CallBlock extends WorkBlockBase {
  protected edited(edit: CallEdit): void {
    this.emit().callEdit?.(edit);
  }
}

export const CALL_BLOCK: WorkBlockKind = {
  component: CallBlock,
  has: (item) => !!item.call,
  headed: true,
};
