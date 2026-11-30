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
import type { WidgetRequest, WidgetTemplate } from '../../core/protocol/nocturn-protocol';
import { WidgetService } from '../../core/services/widget.service';
import { FormComponent, filledValues, formProblems } from '../../shared/form';
import { NButton, NRow, NSheet, NState } from '../../shared/ui';
import { BLOCK_KINDS } from '../../shared/blocks/registry';
import { nameFor } from './widget-block';

/**
 * Add a widget (ADR-37): the templates the installed plugins offer (`widget.list`'s templates), one
 * row each with its view's kind, and once one is picked its parameters as a form rendered from the
 * template's schema, a title above them. Adding sends `widget.create {from}` and hands the request
 * that comes back to be reviewed: nothing runs until the owner accepts what it calls.
 */
@Component({
  selector: 'app-add-widget',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NSheet, NRow, NState, NButton, FormComponent],
  template: `
    @if (picked(); as t) {
      <n-sheet label="New widget" [ident]="t.plugin" [heading]="t.title" dismissLabel="Back" (dismiss)="back()">
        @if (t.description) {
          <p class="lead">{{ t.description }}</p>
        }
        <div class="field">
          <label class="label" for="widget-title">Title</label>
          <input
            id="widget-title"
            type="text"
            maxlength="80"
            autocomplete="off"
            [placeholder]="t.title"
            [value]="title()"
            (input)="title.set($any($event.target).value)"
          />
        </div>
        <app-form [schema]="t.params" [(values)]="values" [showProblems]="tried()" />
        <div foot>
          <button n-button kind="primary" block type="button" [disabled]="offline() || sending()" (click)="add(t)">
            {{ sending() ? 'Adding…' : 'Add and review' }}
          </button>
          <p class="hint">Next you see every call it would make. Nothing runs before you accept them.</p>
        </div>
      </n-sheet>
    } @else {
      <n-sheet label="Front panel" heading="New widget" dismissLabel="Close" (dismiss)="done.emit(null)">
        @for (t of templates(); track t.plugin + '/' + t.id) {
          <n-row
            [kind]="viewLabel(t.view)"
            [name]="t.title"
            [sub]="t.plugin + (t.description ? ' · ' + t.description : '')"
            wrap
            interactive
            (click)="pick(t)"
          />
        } @empty {
          <n-state
            kind="empty"
            title="No widgets to add"
            text="A plugin offers widgets. Install one from Extensions: fuel prices, departures or the weather."
          />
        }
      </n-sheet>
    }
  `,
  styleUrl: './add-widget.scss',
})
export class AddWidget {
  readonly templates = input.required<readonly WidgetTemplate[]>();
  /** The names taken already, so a new one does not collide. */
  readonly taken = input<readonly string[]>([]);
  readonly offline = input(false, { transform: booleanAttribute });
  /** Made, with its request to review; or null when the sheet was left. */
  readonly done = output<WidgetRequest | null>();

  private readonly widgets = inject(WidgetService);

  protected readonly picked = signal<WidgetTemplate | null>(null);
  protected readonly values = signal<Record<string, string>>({});
  protected readonly title = signal('');
  protected readonly tried = signal(false);
  protected readonly sending = signal(false);

  protected readonly problems = computed(() => formProblems(this.picked()?.params, this.values()));

  protected viewLabel(view: string): string {
    return BLOCK_KINDS[view]?.label ?? view;
  }

  protected pick(t: WidgetTemplate): void {
    this.picked.set(t);
    this.values.set({});
    this.title.set('');
    this.tried.set(false);
  }

  protected back(): void {
    this.picked.set(null);
  }

  protected async add(t: WidgetTemplate): Promise<void> {
    this.tried.set(true);
    if (Object.keys(this.problems()).length) return;
    const title = this.title().trim();
    const name = nameFor(title || t.title, this.taken());
    this.sending.set(true);
    const req = await this.widgets.create(
      name,
      { plugin: t.plugin, id: t.id, params: filledValues(this.values()) },
      title,
    );
    this.sending.set(false);
    if (req) this.done.emit(req);
  }
}
