import { ChangeDetectionStrategy, Component, computed, effect, inject, input, output, untracked } from '@angular/core';
import { IonModal } from '@ionic/angular/standalone';
import type { WidgetRequest } from '../../core/protocol/nocturn-protocol';
import { ConnectionService } from '../../core/services/connection.service';
import { WidgetService } from '../../core/services/widget.service';
import { sheetOptions } from '../ui';
import { WidgetRequestSheet } from './request-sheet';
import { watchWords } from './watch-words';

/**
 * A watch's request under review, wherever a pending watch is shown (the Inbox, the work item it
 * follows): the request sheet in a sheet, opened by naming the watch. Opening asks the daemon for the
 * request as it is now (`widget.request`); the sheet shows its calls and what the watch does when its
 * condition holds. Hold to accept accepts it exactly as shown (`widget.accept`, by its hash); Reject
 * removes the watch (`widget.delete`), which then never runs; Later leaves it waiting.
 */
@Component({
  selector: 'app-watch-review',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonModal, WidgetRequestSheet],
  template: `
    <ion-modal
      [isOpen]="!!name()"
      [handle]="false"
      [breakpoints]="sheet.breakpoints"
      [initialBreakpoint]="sheet.initialBreakpoint"
      [cssClass]="sheet.cssClass"
      (didDismiss)="closed.emit()"
    >
      <ng-template>
        @if (request(); as r) {
          <app-widget-request-sheet
            [request]="r"
            [title]="title()"
            [does]="does()"
            [offline]="!online()"
            rejectLabel="Reject"
            (accept)="accept(r, $event)"
            (reject)="reject(r)"
            (later)="closed.emit()"
          />
        }
      </ng-template>
    </ion-modal>
  `,
})
export class WatchReview {
  /** The watch to review; null keeps the sheet closed. */
  readonly name = input<string | null>(null);
  /** The sheet went away: answered, put off or swiped down. */
  readonly closed = output<void>();

  private readonly widgets = inject(WidgetService);
  protected readonly online = inject(ConnectionService).connected;
  protected readonly sheet = sheetOptions();

  private readonly watch = computed(() => this.widgets.all().find((w) => w.name === this.name()));
  protected readonly request = computed<WidgetRequest | null>(() => {
    const n = this.name();
    return n ? (this.widgets.requests()[n] ?? null) : null;
  });
  protected readonly title = computed(() => this.watch()?.title ?? this.name() ?? '');
  protected readonly does = computed(() => watchWords(this.watch()?.spec));

  constructor() {
    // The request as the daemon has it now, every time a watch is opened.
    effect(() => {
      const n = this.name();
      if (n) untracked(() => this.widgets.request(n));
    });
  }

  protected accept(r: WidgetRequest, hash: string): void {
    this.widgets.accept(r.name, hash);
    this.closed.emit();
  }

  protected reject(r: WidgetRequest): void {
    this.widgets.remove(r.name);
    this.closed.emit();
  }
}
