import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import type { Image, Source } from '../../core/protocol/nocturn-protocol';
import type { ChatMessageView } from '../../core/services/chat-view';
import { blockVersions } from '../blocks/versions';
import { MessageMedia } from '../media/message-media';
import { MessageComponent } from './message';

/** A picture of a message the person asked to edit: the message's pictures and the one chosen. */
export interface ImageEdit {
  images: readonly Image[];
  ref: string;
}

/**
 * A conversation's messages as one column: each message with its pictures, one gap between them.
 * The one place a run of messages is laid out, wherever it stands — a chat page shows all of it, a
 * work item its last few (`from`). Versions of blocks are read over all of `messages`, so a block
 * replaced in a message out of sight still points on. What follows the last message (a failed
 * turn) is projected and keeps the same gap.
 */
@Component({
  selector: 'app-thread',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MessageComponent, MessageMedia],
  template: `
    @for (m of shown(); track m.index) {
      <app-message
        [message]="m.message"
        [index]="m.index"
        [chatId]="chatId()"
        [kind]="kind()"
        [ws]="ws()"
        [versions]="versions()"
        (menu)="menu.emit(m.index)"
        (review)="review.emit($event)"
      >
        @if (m.message.images?.length) {
          <app-message-media
            media
            [images]="m.message.images!"
            [ws]="ws()"
            [full]="m.message.role === 'assistant'"
            [editable]="editable()"
            (edit)="edit.emit({ images: m.message.images!, ref: $event })"
          />
        }
      </app-message>
    }
    <ng-content />
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: var(--n-space-4);
    }
  `,
})
export class ThreadComponent {
  /** The whole conversation. */
  readonly messages = input.required<readonly ChatMessageView[]>();
  /** The first message shown; the ones before it are left out (a work item shows its last few). */
  readonly from = input(0);
  readonly chatId = input.required<string>();
  readonly kind = input<Source>('user');
  readonly ws = input('');
  /** Pictures offer Edit this. */
  readonly editable = input(false);

  /** A message was long-pressed: its index in the conversation. */
  readonly menu = output<number>();
  /** A WAIT line was tapped: the tool call (frame) whose question waits, when the line knows it. */
  readonly review = output<number | undefined>();
  readonly edit = output<ImageEdit>();

  protected readonly shown = computed(() => {
    const from = Math.max(0, this.from());
    return this.messages()
      .slice(from)
      .map((message, i) => ({ message, index: from + i }));
  });
  protected readonly versions = computed(() => blockVersions(this.messages()));
}
