import { Component, ChangeDetectionStrategy, input, computed } from '@angular/core';
import { IonBadge } from '@ionic/angular/standalone';
import type { Chat } from '../../../core/protocol/nocturn-protocol';

/** Relative time for an RFC3339 timestamp, Apple-Mail style. */
export function relativeTime(iso: string): string {
  const then = new Date(iso).getTime();
  if (isNaN(then)) return '';
  const s = Math.max(0, Math.round((Date.now() - then) / 1000));
  if (s < 60) return 'now';
  const m = Math.round(s / 60);
  if (m < 60) return `${m}m ago`;
  const h = Math.round(m / 60);
  if (h < 24) return `${h}h ago`;
  const d = Math.round(h / 24);
  if (d === 1) return 'yesterday';
  if (d < 7) return `${d}d ago`;
  if (d < 14) return 'last week';
  return new Date(then).toLocaleDateString();
}

/**
 * One lean chat-list row (Apple-Mail style): name + relative time on top, last-message preview below,
 * unread dot / approval badge on the right. Self-contained (no ion-item slots), so it drops into
 * an <ion-item> in the chat list AND the home dashboard — one source of truth for the row.
 */
@Component({
  selector: 'app-chat-row',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonBadge],
  template: `
    <div class="row">
      <div class="lead" aria-hidden="true">
        @if (unread() && !approval()) {
          <span class="dot" aria-label="unread"></span>
        }
      </div>
      <div class="main">
        <div class="text">
          <span class="name" [class.unread]="unread()">{{ chat().name || 'Untitled chat' }}</span>
          <div class="bottom">
            <span class="sub">{{ chat().preview || 'No messages yet' }}</span>
            @if (approval()) {
              <ion-badge color="warning">approval</ion-badge>
            }
          </div>
        </div>
        <span class="time">{{ ago() }}</span>
      </div>
    </div>
  `,
  styleUrl: './chat-row.scss',
})
export class ChatRowComponent {
  readonly chat = input.required<Chat>();
  readonly unread = input(false);
  readonly approval = input(false);
  protected readonly ago = computed(() => relativeTime(this.chat().updated));
}
