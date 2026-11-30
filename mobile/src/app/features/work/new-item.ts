import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  linkedSignal,
  output,
  signal,
} from '@angular/core';
import { WorkService } from '../../core/services/work.service';
import type { WorkType } from '../../core/protocol/nocturn-protocol';
import { NButton, NSelect, NSheetFoot, type Choice } from '../../shared/ui';

/** The data a new item of a type starts with: what its schema requires, empty. */
export function emptyData(t: WorkType | undefined): { [key: string]: unknown } | undefined {
  const s = t?.schema;
  if (!s) return undefined;
  const props = (s['properties'] as Record<string, { type?: string }> | undefined) ?? {};
  const out: { [key: string]: unknown } = {};
  for (const key of (s['required'] as string[] | undefined) ?? []) {
    const type = props[key]?.type;
    out[key] =
      type === 'array' ? [] : type === 'object' ? {} : type === 'boolean' ? false : type === 'string' ? '' : null;
  }
  return out;
}

/** The days a reminder can be put on from the form; a time to the minute is said in its chat. */
export const DAYS: Choice[] = [
  { value: '', label: 'None' },
  { value: '0', label: 'Today' },
  { value: '1', label: 'Tomorrow' },
  { value: '7', label: 'In a week' },
];
/** The times of day it offers, set in Mono as values. */
export const TIMES: Choice[] = ['08:00', '12:00', '18:00', '21:00'].map((t) => ({ value: t, label: t }));

/** A day (days from today, as `DAYS` holds it) at a time of day, as the instant the daemon reads
    (RFC3339); empty with no day. */
export function instantOf(day: string, time: string, now: number): string {
  if (day === '') return '';
  const [h, m] = time.split(':').map(Number);
  const t = new Date(now);
  t.setDate(t.getDate() + Number(day));
  t.setHours(h || 0, m || 0, 0, 0);
  return t.toISOString();
}

/**
 * The owner writes an item: a title, its type (a collection's own by default), what it says, and a
 * time and a place when it has them. A type with content (a recipe) starts empty and is filled in
 * its conversation ("write down the recipe from that link") or by the assistant.
 */
@Component({
  selector: 'app-work-new-item',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NButton, NSelect, NSheetFoot],
  template: `
    <label class="field">
      <span class="label">Title</span>
      <input type="text" placeholder="Call the dentist" [value]="title()" (input)="title.set($any($event.target).value)" />
    </label>
    @if (!collection()) {
      <div class="field">
        <span class="label">Type</span>
        <n-select size="sm" [options]="types()" [(value)]="type" label="Type" />
      </div>
    }
    <label class="field">
      <span class="label">Note</span>
      <textarea rows="3" placeholder="What it is about" [value]="body()" (input)="body.set($any($event.target).value)"></textarea>
    </label>
    <!-- When: the app's own selectors, a day and then a time, no native date field. -->
    <div class="field">
      <span class="label">When (optional)</span>
      <n-select size="sm" [options]="days" [(value)]="day" label="Day" />
      @if (day()) {
        <n-select class="time" size="sm" lower [options]="times" [(value)]="time" label="Time" />
      }
    </div>
    <label class="field">
      <span class="label">Place (optional)</span>
      <input type="text" [value]="place()" (input)="place.set($any($event.target).value)" />
    </label>
    <ng-template nSheetFoot>
      <button n-button kind="primary" block type="button" [disabled]="!title().trim()" (click)="add()">Make item</button>
    </ng-template>
  `,
  styleUrl: './new-item.scss',
})
export class NewItem {
  /** The collection the item goes in; its type is the item's. */
  readonly collection = input<string>();
  readonly done = output<void>();

  private readonly work = inject(WorkService);

  protected readonly title = signal('');
  protected readonly body = signal('');
  protected readonly days = DAYS;
  protected readonly times = TIMES;
  protected readonly day = signal<string | null>('');
  protected readonly time = signal<string | null>('08:00');
  protected readonly place = signal('');
  protected readonly type = linkedSignal<string | null>(() => this.work.defaultType() || null);

  /** The types this form can make: not a parked one, and none whose content has fields of its own. */
  protected readonly types = computed<Choice[]>(() =>
    this.work
      .types()
      .filter((t) => !t.parked && !t.schema)
      .map((t) => ({ value: t.name, label: t.label })),
  );

  protected add(): void {
    const c = this.work.collection(this.collection());
    const typeName = c?.type ?? this.type() ?? this.work.defaultType();
    const data = emptyData(this.work.type(typeName));
    this.work.create({
      title: this.title().trim(),
      type: typeName,
      ...(c ? { collection: c.id } : {}),
      ...(this.body().trim() ? { body: this.body().trim() } : {}),
      ...(this.day() ? { remindAt: instantOf(this.day()!, this.time() ?? '08:00', Date.now()) } : {}),
      ...(this.place().trim() ? { place: this.place().trim() } : {}),
      ...(data ? { data } : {}),
    });
    this.done.emit();
  }
}

/** The owner makes a collection: a name and what goes in it. */
@Component({
  selector: 'app-work-new-collection',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NButton, NSelect, NSheetFoot],
  template: `
    <label class="field">
      <span class="label">Name</span>
      <input type="text" placeholder="Recipes" [value]="name()" (input)="name.set($any($event.target).value)" />
    </label>
    <div class="field">
      <span class="label">Holds</span>
      <n-select size="sm" [options]="types()" [(value)]="type" label="Holds" />
    </div>
    <ng-template nSheetFoot>
      <button n-button kind="primary" block type="button" [disabled]="!name().trim()" (click)="add()">
        Make collection
      </button>
    </ng-template>
  `,
  styleUrl: './new-item.scss',
})
export class NewCollection {
  readonly done = output<void>();
  private readonly work = inject(WorkService);
  protected readonly name = signal('');
  protected readonly type = linkedSignal<string | null>(() => this.work.defaultType() || null);
  protected readonly types = computed<Choice[]>(() =>
    this.work
      .types()
      .filter((t) => !t.parked)
      .map((t) => ({ value: t.name, label: t.label })),
  );

  protected add(): void {
    this.work.createCollection(this.name().trim(), this.type() ?? this.work.defaultType());
    this.done.emit();
  }
}
