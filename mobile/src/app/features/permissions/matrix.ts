import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  effect,
  inject,
  input,
  linkedSignal,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { IonModal } from '@ionic/angular/standalone';
import { LucideChevronDown, LucideChevronUp, LucidePin } from '@lucide/angular';
import type { HolderGroupId } from '../../core/holders/holder-kinds';
import { Navigator } from '../../core/navigation/navigator';
import { PermissionTreeService } from '../../core/services/permission-tree.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { NLedCell, NSectionHead, NState, sheetOptions } from '../../shared/ui';
import { GroupSheet, type GroupTarget } from './group-sheet';
import {
  type GroupColumn,
  type GroupSummary,
  type MemberCell,
  MAX_PINS,
  groupHead,
  groupSummary,
  loadPins,
  matrixLayout,
  savePins,
  togglePin,
} from './matrix-model';
import {
  type CellLook,
  type Filter,
  type HolderView,
  type TreeRow,
  columnOf,
  lookFor,
  nodeLink,
  rowCellOf,
} from './permission-model';

/** One holder's cell in a matrix line; `look` null where the holder cannot reach the place. */
interface HolderCell {
  holder: HolderView;
  look: CellLook | null;
}

/**
 * The permission matrix (from md): every place a line; Chat, Voice and the holders compared beside
 * them (pinned, up to three, kept on this device per workspace) as columns; then one column per group
 * of holders (Agents, Widgets & watches, Devices, Extensions) whose cell is the group's strongest
 * state and how many hold it ("■ ALLOW · 2"), opening a sheet of who allows and asks. A group's head
 * unfolds it into its holders' columns, one group at a time; they share one track that scrolls
 * sideways by itself (its heads scroll, every line's cells follow), while the place column and the
 * other columns stay. A holder that cannot reach a place shows a dash there.
 *
 * The place's name opens the node; a holder's cell asks the page to edit it (`edit`).
 */
@Component({
  selector: 'app-permission-matrix',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NgTemplateOutlet,
    IonModal,
    LucideChevronDown,
    LucideChevronUp,
    LucidePin,
    NLedCell,
    NSectionHead,
    NState,
    GroupSheet,
  ],
  templateUrl: './matrix.html',
  styleUrl: './matrix.scss',
})
export class PermissionMatrix {
  readonly holders = input.required<readonly HolderView[]>();
  readonly filter = input<Filter>('all');
  readonly query = input('');
  readonly now = input.required<number>();
  /** What a chat is called, for a timed grant's sub-line. */
  readonly chat = input<(id: string) => string>();
  /** A holder's cell was pressed: the page opens its sheet. */
  readonly edit = output<{ row: TreeRow; holder: string }>();

  protected readonly perms = inject(PermissionTreeService);
  private readonly workspaces = inject(WorkspaceService);
  private readonly navigator = inject(Navigator);

  protected readonly sheet = sheetOptions();
  protected readonly maxPins = MAX_PINS;

  /** The group unfolded into its holders' columns; one at a time. */
  protected readonly expanded = signal<HolderGroupId | null>(null);
  /** The holders compared beside Chat, kept on this device per workspace. */
  protected readonly pins = linkedSignal(() => loadPins(this.workspaces.active() ?? ''));
  protected readonly layout = computed(() => matrixLayout(this.holders(), this.expanded(), this.pins()));
  protected readonly grouping = signal<GroupTarget | null>(null);
  /** A holder's cell to show once the group sheet has closed. */
  private revealing: { holder: string; row: string } | null = null;

  private readonly matrixEl = viewChild<ElementRef<HTMLElement>>('matrixEl');
  private readonly segHead = viewChild<ElementRef<HTMLElement>>('segHead');
  private readonly byId = computed(() => new Map(this.holders().map((h) => [h.id, h])));

  /** The grid: the place, the fixed and folded columns, the unfolded group's share. */
  protected readonly template = computed(() => {
    const l = this.layout();
    const col = 'var(--n-perm-col)';
    return [
      'var(--n-perm-place)',
      ...Array<string>(l.fixed.length + l.before.length).fill(col),
      ...(l.open ? [`minmax(0, ${Math.max(1, l.open.holders.length)}fr)`] : []),
      ...Array<string>(l.after.length).fill(col),
    ].join(' ');
  });

  protected readonly matrix = computed(() => {
    const tree = this.perms.tree();
    if (!tree) return null;
    const l = this.layout();
    const rows = columnOf(tree, 'chat', {
      filter: this.filter(),
      query: this.query(),
      showAll: true,
      now: this.now(),
      chat: this.chat(),
      across: this.holders().map((h) => h.id),
    });
    const cellsOf = (r: TreeRow, hs: readonly HolderView[]): HolderCell[] =>
      hs.map((h) => {
        const c = rowCellOf(r, h.id);
        return { holder: h, look: !c || c.beyond ? null : this.lookAt(r, h.id) };
      });
    const groupsAt = (r: TreeRow, gs: readonly GroupColumn[]) =>
      gs.map((g) => {
        const members: MemberCell[] = [];
        for (const h of g.holders) {
          const c = rowCellOf(r, h.id);
          if (c) members.push({ holder: h, cell: c, look: this.lookAt(r, h.id) });
        }
        return { group: g, summary: groupSummary(g.group, members) };
      });
    return rows.sections.map((s) => ({
      ...s,
      rows: s.rows.map((r) => ({
        row: r,
        fixed: cellsOf(r, l.fixed),
        before: groupsAt(r, l.before),
        open: l.open ? cellsOf(r, l.open.holders) : null,
        after: groupsAt(r, l.after),
      })),
    }));
  });

  protected readonly heads = computed(() => {
    const l = this.layout();
    const pins = this.pins();
    return {
      fixed: l.fixed.map((h) => ({ holder: h, pinned: pins.includes(h.id) })),
      before: l.before.map((g) => ({ id: g.group.id, ...groupHead(g) })),
      open: l.open ? { id: l.open.group.id, ...groupHead(l.open), holders: l.open.holders } : null,
      after: l.after.map((g) => ({ id: g.group.id, ...groupHead(g) })),
      full: pins.length >= MAX_PINS,
    };
  });

  constructor() {
    // An unfolded group starts at its first holder.
    effect(() => {
      this.expanded();
      this.matrixEl()?.nativeElement.style.setProperty('--n-perm-shift', '0px');
      const head = this.segHead()?.nativeElement;
      if (head) head.scrollLeft = 0;
    });
  }

  private lookAt(r: TreeRow, holder: string): CellLook {
    return lookFor(r, holder, this.now(), this.perms.pending(holder, r.node.id, r.pattern ?? ''));
  }

  protected toggleGroup(id: HolderGroupId): void {
    this.expanded.update((g) => (g === id ? null : id));
  }

  protected togglePin(id: string): void {
    const next = togglePin(this.pins(), id);
    this.pins.set(next);
    savePins(this.workspaces.active() ?? '', next);
  }

  /** The unfolded group's heads scrolled: every line's cells follow. */
  protected scrolled(ev: Event): void {
    const left = (ev.target as HTMLElement).scrollLeft;
    this.matrixEl()?.nativeElement.style.setProperty('--n-perm-shift', `${left}px`);
  }

  /** A cell of the unfolded group took the focus: bring its column into view. */
  protected focused(ev: FocusEvent): void {
    const cell = (ev.target as HTMLElement).closest<HTMLElement>('.mseg .mcell');
    const head = this.segHead()?.nativeElement;
    if (!cell || !head) return;
    const left = cell.offsetLeft;
    const right = left + cell.offsetWidth;
    if (left < head.scrollLeft) head.scrollLeft = left;
    else if (right > head.scrollLeft + head.clientWidth) head.scrollLeft = right - head.clientWidth;
  }

  /** A sideways wheel over the unfolded group's cells scrolls its columns. */
  protected wheel(ev: WheelEvent): void {
    const head = this.segHead()?.nativeElement;
    if (!head || Math.abs(ev.deltaX) <= Math.abs(ev.deltaY)) return;
    if (!(ev.target as HTMLElement).closest('.mseg')) return;
    head.scrollLeft += ev.deltaX;
  }

  protected editCell(row: TreeRow, holder: string): void {
    this.edit.emit({ row, holder });
  }

  protected open(r: TreeRow): void {
    const link = nodeLink(r.node.id, r.pattern ?? undefined);
    void this.navigator.open(link.commands, { queryParams: link.queryParams });
  }

  protected openGroup(id: string): void {
    void this.navigator.open(nodeLink(id).commands);
  }

  protected openGroupCell(r: TreeRow, g: GroupColumn, s: GroupSummary): void {
    this.perms.dismissNotes();
    this.grouping.set({
      group: g.group,
      place: r.pattern === null ? r.name : `${r.node.name} · ${r.name}`,
      summary: s,
      holders: g.holders.length,
      row: r.key,
    });
  }

  /** From the group sheet: show this holder's cell in its own column, once the sheet is gone. */
  protected reveal(holder: string): void {
    const t = this.grouping();
    if (!t) return;
    const h = this.byId().get(holder);
    if (h && !this.pins().includes(holder)) this.expanded.set(h.group);
    this.revealing = { holder, row: t.row };
    this.grouping.set(null);
  }

  protected expandFromSheet(): void {
    const t = this.grouping();
    if (t) this.expanded.set(t.group.id);
    this.grouping.set(null);
  }

  protected groupSheetGone(): void {
    this.grouping.set(null);
    const r = this.revealing;
    this.revealing = null;
    if (!r) return;
    const el = this.matrixEl()?.nativeElement.querySelector<HTMLElement>(
      `[data-cell="${CSS.escape(`${r.row}|${r.holder}`)}"]`,
    );
    // After the modal has given the focus back to what opened it, which it does once it is gone.
    setTimeout(() => {
      el?.scrollIntoView({ block: 'center', inline: 'nearest' });
      el?.focus();
    });
  }
}
