import { ChangeDetectionStrategy, Component, Injectable, computed, inject, input } from '@angular/core';
import type { Source, WorkLink } from '../../core/protocol/nocturn-protocol';
import { ConversationService } from '../../core/services/conversation.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { NState } from '../../shared/ui';
import { ThreadComponent } from '../../shared/conversation/thread';

/** How many of the conversation's last messages the item shows in place. */
export const MINI_MESSAGES = 4;

/**
 * The conversation about one work item: the same fold as a chat page's (ConversationService), its
 * own instance for the item page, bound to the item's chat — a run of an agent, or a chat of the
 * owner's. Its messages are written through `work.say`, never `chat.submit`: the daemon decides
 * where a message about an item goes (a send-back for a waiting draft), so what the page shows
 * comes back from the daemon's snapshot rather than from a guess here.
 */
@Injectable()
export class ItemConversation extends ConversationService {
  private source: Source = 'user';
  protected override get kind(): Source {
    return this.source;
  }

  /** Follow the item's conversation: open it when it is a new one, again when `again` (the daemon
      has just taken a message into it, and its snapshot carries that message). */
  bind(link: WorkLink | undefined, again = false): void {
    if (!link) return;
    if (!again && link.id === this.activeChatId() && this.source === (link.run ? 'agent' : 'user')) return;
    this.source = link.run ? 'agent' : 'user';
    this.openChat(link.id);
  }
}

/**
 * The item's conversation in place: its last few messages, laid out by the chat page's own thread.
 * The composer under the page writes to it (work.say).
 */
@Component({
  selector: 'app-item-chat',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ThreadComponent, NState],
  template: `
    @if (messages().length) {
      @if (hidden()) {
        <p class="more">{{ hidden() }} earlier {{ hidden() === 1 ? 'message' : 'messages' }}</p>
      }
      <app-thread
        [messages]="messages()"
        [from]="from()"
        [chatId]="link()?.id ?? ''"
        [kind]="link()?.run ? 'agent' : 'user'"
        [ws]="ws.active() ?? ''"
      />
    } @else {
      <n-state kind="empty" [title]="emptyTitle()" [text]="emptyText()" />
    }
  `,
  styleUrl: './item-chat.scss',
})
export class ItemChat {
  readonly link = input<WorkLink>();
  /** The item is a draft waiting for the owner: a message here sends it back. */
  readonly draft = input(false);

  protected readonly convo = inject(ConversationService);
  protected readonly ws = inject(WorkspaceService);

  protected readonly messages = computed(() => (this.link() ? this.convo.messages() : []));
  /** The first message shown: the last few are, the thread reads versions over all of them. */
  protected readonly from = computed(() => Math.max(0, this.messages().length - MINI_MESSAGES));
  protected readonly hidden = this.from;

  protected emptyTitle(): string {
    return this.draft() ? 'Ask for changes' : 'Nothing said yet';
  }
  protected emptyText(): string {
    return this.draft()
      ? 'Say below what to change. The agent writes a new draft, and it replaces this one.'
      : 'Ask about this item below. The assistant answers with the item in mind.';
  }
}
