import { ChangeDetectionStrategy, Component, computed, inject, input, linkedSignal, signal } from '@angular/core';
import { Router } from '@angular/router';
import { IonContent, IonModal } from '@ionic/angular/standalone';
import { LucideEllipsis } from '@lucide/angular';
import { ActionSheetController } from '@ionic/angular/standalone';
import type { WorkItem } from '../../core/protocol/nocturn-protocol';
import { ConnectionService } from '../../core/services/connection.service';
import { WorkService } from '../../core/services/work.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import {
  NKey,
  NPageHeader,
  NPageBody,
  NRow,
  NSectionHead,
  NSheet,
  NState,
  NStrip,
  NPager,
  NPane,
  NTabs,
  type Choice,
} from '../../shared/ui';
import { nowTick } from '../../shared/time/now';
import { WorkCards, WorkRows } from './item-list';
import { NewCollection, NewItem } from './new-item';
import { isClosed, itemsOf, looseItems, tabOf } from './work.model';
import { Navigator } from '../../core/navigation/navigator';

/** How many loose items the top level shows before it offers all of them. */
export const LOOSE_SHOWN = 8;

/**
 * Work (ADR-32), the top level: what waits on the owner first (the morning's drafts, a question),
 * then the collections, each with how many of its items are open, and "All open", the whole of the
 * owner's work with its status tabs; then the items in no collection that are still open (a note, a
 * task the assistant wrote down), newest first, the first few of them and a way to all. A new item
 * or a new collection starts here.
 */
@Component({
  selector: 'app-work',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonContent,
    IonModal,
    NPageHeader,
    NPageBody,
    NSectionHead,
    NRow,
    NState,
    NStrip,
    NSheet,
    WorkRows,
    NewItem,
    NewCollection,
  ],
  template: `
    <n-page-header heading="Work" [sub]="ws.activeTitle()">
      @if (!conn.connected()) {
        <n-strip kind="offline" label="Offline"><b>No connection.</b> You can read; changes wait.</n-strip>
      }
    </n-page-header>
    <ion-content>
      <n-page-body>
        @if (!work.loaded()) {
          <n-state kind="loading" [rows]="4" />
        } @else {
          @if (work.waiting().length) {
            <n-section-head label="Waiting on you" [count]="work.waiting().length" />
            <app-work-rows [items]="work.waiting()" (open)="open($event)" />
          }
          <n-section-head label="Collections" [count]="work.collections().length || undefined" />
          <n-row name="All open" [sub]="allSub()" nav (click)="all()">
            <span class="value">{{ openCount() }}</span>
          </n-row>
          @for (c of work.collections(); track c.id) {
            <n-row [name]="c.name" [sub]="typeLabel(c.type) + (c.view === 'cards' ? ' · cards' : '')" nav (click)="collection(c.id)">
              <span class="value">{{ c.open }}</span>
            </n-row>
          }
          <n-row action name="New collection" interactive (click)="making.set('collection')" />
          <n-section-head label="Items" [count]="loose().length || undefined" />
          <app-work-rows [items]="looseShown()" (open)="open($event)" />
          @if (loose().length > looseShown().length) {
            <n-row nav name="Show all" sub="Every open item, in a collection or not" (click)="allOpen()">
              <span class="value">{{ loose().length }}</span>
            </n-row>
          }
          <n-row action name="New item" interactive (click)="making.set('item')" />
        }
      </n-page-body>
    </ion-content>

    <ion-modal [isOpen]="making() !== null" [handle]="false" [breakpoints]="[0, 1]" [initialBreakpoint]="1" cssClass="n-sheet" (didDismiss)="making.set(null)">
      <ng-template>
        <n-sheet [label]="making() === 'item' ? 'Work' : 'Collections'" [heading]="making() === 'item' ? 'New item' : 'New collection'" dismissLabel="Close" (dismiss)="making.set(null)">
          @if (making() === 'item') {
            <app-work-new-item (done)="making.set(null)" />
          } @else {
            <app-work-new-collection (done)="making.set(null)" />
          }
        </n-sheet>
      </ng-template>
    </ion-modal>
  `,
  styleUrl: './work.page.scss',
})
export class WorkPage {
  protected readonly work = inject(WorkService);
  protected readonly ws = inject(WorkspaceService);
  protected readonly conn = inject(ConnectionService);
  private readonly navigator = inject(Navigator);
  private readonly now = nowTick();

  protected readonly making = signal<'item' | 'collection' | null>(null);

  protected readonly openCount = computed(
    () => itemsOf(this.work.items(), 'open', this.now()).length + this.work.waiting().length,
  );
  /** The open items in no collection, and the first of them the page shows. */
  protected readonly loose = computed(() => looseItems(this.work.items()));
  protected readonly looseShown = computed(() => this.loose().slice(0, LOOSE_SHOWN));
  protected readonly allSub = computed(() => {
    const up = itemsOf(this.work.items(), 'upcoming', this.now()).length;
    return up ? `${up} with a time to come` : 'Everything not done';
  });

  protected typeLabel(name: string): string {
    return this.work.type(name)?.label ?? name;
  }
  protected open(it: WorkItem): void {
    void this.navigator.open(['/app/work', it.id]);
  }
  protected all(): void {
    void this.navigator.open(['/app/work/all']);
  }
  protected allOpen(): void {
    void this.navigator.open(['/app/work/all'], { queryParams: { tab: 'open' } });
  }
  protected collection(id: string): void {
    void this.navigator.open(['/app/work/c', id]);
  }
}

/**
 * All of the owner's work, by status: what waits on them, what is open, what has a time to come
 * (soonest first: the reminders), what is done. The shared tabs over the shared pager; `?tab=open`
 * opens on a tab other than Waiting.
 */
@Component({
  selector: 'app-work-all',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonContent, NPageHeader, NPageBody, NTabs, NPager, NPane, NState, WorkRows],
  template: `
    <n-page-header heading="All open" [sub]="ws.activeTitle()" back="/app/work" [rule]="false">
      <n-tabs [items]="tabs()" [(value)]="tab" [pager]="pager" label="Work" />
    </n-page-header>
    <ion-content [scrollY]="false">
      <n-pager #pager [items]="tabs()" [(value)]="tab">
        <ng-template nPane let-v>
          <n-page-body>
            @if (!work.loaded()) {
              <n-state kind="loading" [rows]="4" />
            } @else {
              <app-work-rows [items]="shown(v)" (open)="open($event)" />
              @if (!shown(v).length) {
                <n-state kind="empty" [title]="empty(v).title" [text]="empty(v).text" />
              }
            }
          </n-page-body>
        </ng-template>
      </n-pager>
    </ion-content>
  `,
  styleUrl: './work.page.scss',
})
export class WorkAllPage {
  protected readonly work = inject(WorkService);
  protected readonly ws = inject(WorkspaceService);
  private readonly navigator = inject(Navigator);
  private readonly now = nowTick();

  /** The tab to open on, from the query (`?tab=open`); Waiting without one. */
  readonly start = input<string>(undefined, { alias: 'tab' });
  protected readonly tab = linkedSignal<string | null>(() => tabOf(this.start()) ?? 'waiting');

  protected readonly tabs = computed<Choice[]>(() => {
    const n = this.work.waiting().length;
    const up = itemsOf(this.work.items(), 'upcoming', this.now()).length;
    return [
      { value: 'waiting', label: 'Waiting', count: n || '', countAsk: n > 0 },
      { value: 'open', label: 'Open' },
      { value: 'upcoming', label: 'Upcoming', count: up || '' },
      { value: 'done', label: 'Done' },
    ];
  });

  /** The items of the pane for tab v. */
  protected shown(v: string | null): WorkItem[] {
    return itemsOf(this.work.items(), tabOf(v) ?? 'waiting', this.now());
  }

  protected empty(v: string | null): { title: string; text: string } {
    switch (v) {
      case 'open':
        return {
          title: 'Nothing open.',
          text: 'Tasks the assistant or you write down appear here until they are done.',
        };
      case 'upcoming':
        return {
          title: 'Nothing coming up.',
          text: 'Ask in a chat: “remind me on Thursday at nine”. It appears here until its time.',
        };
      case 'done':
        return { title: 'Nothing done yet.', text: 'Done and dropped items are kept here.' };
      default:
        return {
          title: 'Nothing waits on you.',
          text: 'Drafts an agent wants you to review and its questions appear here.',
        };
    }
  }

  protected open(it: WorkItem): void {
    void this.navigator.open(['/app/work', it.id]);
  }
}

/**
 * One collection: its items as a list (a shopping list's rows tick done) or as cards (recipes), and
 * how to add to it, rename it, show it otherwise or remove it.
 */
@Component({
  selector: 'app-work-collection',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonContent,
    IonModal,
    NPageHeader,
    NPageBody,
    NKey,
    NRow,
    NState,
    NSheet,
    WorkRows,
    WorkCards,
    NewItem,
    LucideEllipsis,
  ],
  template: `
    <n-page-header [heading]="col()?.name || 'Collection'" [sub]="sub()" back="/app/work">
      <ng-container end>
        <button n-key tone="bare" type="button" aria-label="More" [disabled]="!col()" (click)="more()">
          <svg lucideEllipsis [size]="20" />
        </button>
      </ng-container>
    </n-page-header>
    <ion-content>
      <n-page-body>
        @if (!work.loaded()) {
          <n-state kind="loading" [rows]="4" />
        } @else if (!col()) {
          <n-state kind="empty" title="No such collection." text="It was removed, or it belongs to another workspace." />
        } @else {
          @if (col()!.view === 'cards') {
            <app-work-cards [items]="items()" [ws]="ws.active() ?? ''" (open)="open($event)" />
          } @else {
            <app-work-rows [items]="items()" tickable (open)="open($event)" />
          }
          @if (!items().length) {
            <n-state kind="empty" title="Empty." [text]="'Ask in a chat: “put it in ' + col()!.name + '”. It appears here.'" />
          }
          <n-row action name="New item" interactive (click)="adding.set(true)" />
        }
      </n-page-body>
    </ion-content>

    <ion-modal [isOpen]="adding()" [handle]="false" [breakpoints]="[0, 1]" [initialBreakpoint]="1" cssClass="n-sheet" (didDismiss)="adding.set(false)">
      <ng-template>
        <n-sheet [label]="col()?.name ?? ''" heading="New item" dismissLabel="Close" (dismiss)="adding.set(false)">
          <app-work-new-item [collection]="id()" (done)="adding.set(false)" />
        </n-sheet>
      </ng-template>
    </ion-modal>
  `,
  styleUrl: './work.page.scss',
})
export class WorkCollectionPage {
  readonly id = input<string>();

  protected readonly work = inject(WorkService);
  protected readonly ws = inject(WorkspaceService);
  private readonly router = inject(Router);
  private readonly navigator = inject(Navigator);
  private readonly sheets = inject(ActionSheetController);

  protected readonly adding = signal(false);
  protected readonly col = computed(() => this.work.collection(this.id()));
  /** Open first, then done ones, each newest first. */
  protected readonly items = computed(() => {
    const id = this.id();
    const mine = this.work.items().filter((i) => i.collection === id);
    return [...mine.filter((i) => !isClosed(i)), ...mine.filter(isClosed)];
  });
  protected readonly sub = computed(() => {
    const c = this.col();
    if (!c) return this.ws.activeTitle();
    // Context first (the workspace, what the collection holds), then its state (how many are open).
    return [this.ws.activeTitle(), this.work.type(c.type)?.label ?? c.type, `${c.open} open`]
      .filter(Boolean)
      .join(' · ');
  });

  protected open(it: WorkItem): void {
    void this.navigator.open(['/app/work', it.id]);
  }

  protected async more(): Promise<void> {
    const c = this.col();
    if (!c) return;
    const sheet = await this.sheets.create({
      cssClass: 'n-overlay',
      buttons: [
        {
          text: c.view === 'cards' ? 'Show as a list' : 'Show as cards',
          handler: () => this.view(c.view === 'cards' ? 'list' : 'cards'),
        },
        { text: 'Remove collection', role: 'destructive', handler: () => this.remove() },
        { text: 'Cancel', role: 'cancel' },
      ],
    });
    await sheet.present();
  }

  private view(v: 'list' | 'cards'): void {
    const id = this.id();
    if (id) this.work.setView(id, v);
  }

  private remove(): void {
    const id = this.id();
    if (!id) return;
    this.work.deleteCollection(id);
    void this.router.navigate(['/app/work'], { replaceUrl: true });
  }
}
