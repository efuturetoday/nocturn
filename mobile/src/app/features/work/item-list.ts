import { ChangeDetectionStrategy, Component, booleanAttribute, inject, input, output } from '@angular/core';
import type { WorkItem } from '../../core/protocol/nocturn-protocol';
import { WorkService } from '../../core/services/work.service';
import { NLedCell, NRow } from '../../shared/ui';
import { AttachmentImage } from '../../shared/media/attachment-image';
import { nowTick } from '../../shared/time/now';
import { cardOf, itemSub, kindWord, statusWord } from './work.model';

/**
 * Items as rows: the kind column, the title, what it waits for or when, its status at the end. In a
 * collection of tasks (a shopping list) the end is a box that ticks the item done instead.
 */
@Component({
  selector: 'app-work-rows',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NRow, NLedCell],
  template: `
    @for (it of items(); track it.id) {
      <n-row
        [kind]="tickable() ? undefined : kindWord(it)"
        [name]="it.title"
        [mono]="!!it.call"
        [sub]="sub(it)"
        nav
        [class.closed]="it.status === 'done' || it.status === 'dropped'"
        (click)="open.emit(it)"
      >
        @if (tickable() && ticks(it)) {
          <button
            type="button"
            role="checkbox"
            class="tick"
            [class.done]="it.status === 'done'"
            [attr.aria-checked]="it.status === 'done'"
            [attr.aria-label]="(it.status === 'done' ? 'Open again: ' : 'Done: ') + it.title"
            (click)="toggle(it, $event)"
          >
            <span class="box" aria-hidden="true"></span>
          </button>
        } @else if (status(it); as s) {
          <n-led-cell [state]="s.state" [word]="s.word" [hollow]="s.hollow" />
        }
      </n-row>
    }
  `,
  styleUrl: './item-list.scss',
})
export class WorkRows {
  readonly items = input.required<readonly WorkItem[]>();
  /** Task rows end in a box that ticks them done (a shopping list). */
  readonly tickable = input(false, { transform: booleanAttribute });
  readonly open = output<WorkItem>();

  private readonly work = inject(WorkService);
  private readonly now = nowTick();

  protected kindWord(it: WorkItem): string {
    return kindWord(it, this.work.typeOf(it));
  }

  /** Whether a row ticks its item done: an item with a workflow and no parked call. */
  protected ticks(it: WorkItem): boolean {
    return !!this.work.typeOf(it)?.workflow && !it.call;
  }
  protected sub(it: WorkItem): string {
    return itemSub(it, this.now());
  }
  protected status(it: WorkItem) {
    return statusWord(it);
  }
  protected toggle(it: WorkItem, e: Event): void {
    e.stopPropagation();
    this.work.update(it.id, { status: it.status === 'done' ? 'open' : 'done' });
  }
}

/**
 * Items as cards (a collection whose type is shown so, recipes): the first picture, the title, the
 * facts in a Mono line. Square, a hairline round each, no shadow. An item without a picture has no
 * picture area: its card starts with the title.
 */
@Component({
  selector: 'app-work-cards',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [AttachmentImage],
  template: `
    @for (it of items(); track it.id) {
      <button type="button" class="card" (click)="open.emit(it)">
        @if (card(it).image; as ref) {
          <span class="pic"><app-attachment-image [ws]="ws()" [ref]="ref" [alt]="it.title" /></span>
        }
        <span class="title">{{ it.title }}</span>
        @if (card(it).facts.length) {
          <span class="facts">{{ card(it).facts.join(' · ') }}</span>
        }
      </button>
    }
  `,
  styleUrl: './item-list.scss',
  host: { class: 'cards' },
})
export class WorkCards {
  readonly items = input.required<readonly WorkItem[]>();
  readonly ws = input.required<string>();
  readonly open = output<WorkItem>();

  private readonly work = inject(WorkService);

  protected card(it: WorkItem) {
    return cardOf(it, this.work.type(it.type));
  }
}
