import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { IonModal } from '@ionic/angular/standalone';
import type { LibraryCategory } from '../../core/protocol/nocturn-protocol';
import { LibraryService } from '../../core/services/library.service';
import { NRow, NSearch, NSectionHead, NSelect, NSheet, NState, sheetOptions, type Choice } from '../../shared/ui';
import {
  entryKinds,
  installedFor,
  KIND_ORDER,
  KINDS,
  passes,
  type Installed,
  type Kind,
  type KindFilter,
} from './extensions.model';
import { KindGlyph } from './kind-glyph';
import { KindLabel } from './kind-label';
import { LibraryCard } from './library-card';
import { featuredOf, searchLibrary, SHELF_CARDS, shelvesOf } from './library.model';

/** The kind filter: everything, then each kind by its plural, simplest first. */
const KIND_CHOICES: Choice[] = [
  { value: 'all', label: 'All' },
  ...KIND_ORDER.map((k) => ({ value: k, label: KINDS[k].plural })),
];

/** The chip that is every shelf. */
const ALL = 'all';

/**
 * The Library as a shop. Its search stands at the top, always; under it what an entry is, as a
 * selector (All · Skills · Plugins · MCP servers) with one line under it: the chosen kind's meaning,
 * or with All the question that opens "What's what" (a sheet that says each kind once and chooses
 * one); then the shelves as chips. Two axes, two shapes: the kinds are three fixed values that change
 * what an entry may do, so they are the app's selector, always in view; the shelves are an open list
 * of what an entry is for, so they scroll as chips. Then a Featured shelf that scrolls sideways (the
 * entries the catalog features, with their pitch), then a shelf per category, each a grid of cards
 * (two to a phone's line, up to four on a desktop) whose head offers the whole shelf when it holds
 * more than a line. A kind narrows every shelf and drops the empty ones; a chip shows one shelf whole;
 * words in the search show what they find. A card opens the entry's page: its product page, or once
 * it is installed the page that manages it.
 */
@Component({
  selector: 'app-library-home',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonModal, KindGlyph, KindLabel, LibraryCard, NRow, NSearch, NSectionHead, NSelect, NSheet, NState],
  templateUrl: './library-home.html',
  styleUrl: './library-home.scss',
})
export class LibraryHome {
  /** What the workspace has installed, so a card can say so. */
  readonly installed = input<readonly Installed[]>([]);
  /** The workspace installs land in, for the closing line. */
  readonly ws = input('');
  /** A card was opened: the entry's id. */
  readonly open = output<string>();
  /** "Add an MCP server by address" was asked for. */
  readonly addByAddress = output<void>();

  protected readonly library = inject(LibraryService);
  protected readonly kindChoices = KIND_CHOICES;
  protected readonly kindOrder = KIND_ORDER;
  protected readonly kindInfo = KINDS;
  protected readonly shelfCards = SHELF_CARDS;
  protected readonly sheet = sheetOptions();

  protected readonly query = signal('');
  /** The shelf a chip chose; `all` is the home with every shelf. */
  protected readonly category = signal(ALL);
  protected readonly kind = signal<string | null>('all');
  /** "What's what" is open. */
  protected readonly explaining = signal(false);

  private readonly filter = computed(() => (this.kind() ?? 'all') as KindFilter);
  /** The kind chosen, or null for All. */
  protected readonly chosenKind = computed(() => (this.filter() === 'all' ? null : (this.filter() as Kind)));
  private readonly categories = computed<LibraryCategory[]>(() => this.library.catalog()?.categories ?? []);
  private readonly entries = computed(() => this.library.catalog()?.entries ?? []);
  /** The entries of the kind chosen: what every shelf, the featured and the search draw from. */
  private readonly ofKind = computed(() => this.entries().filter((e) => passes(entryKinds(e), this.filter())));
  protected readonly shelves = computed(() => shelvesOf(this.categories(), this.ofKind()));
  protected readonly featured = computed(() => featuredOf(this.ofKind()));
  /** All, then every shelf that holds something of the kind chosen, in the daemon's order. */
  protected readonly chips = computed(() => [
    { id: ALL, label: 'All' },
    ...this.shelves().map((s) => ({ id: s.id, label: s.label })),
  ]);
  /** The shelf chosen while it holds something of the kind chosen; else every shelf. */
  protected readonly shelf = computed(() =>
    this.chips().some((c) => c.id === this.category()) ? this.category() : ALL,
  );

  /** The home: no words searched for and no shelf chosen. */
  protected readonly home = computed(() => this.query().trim() === '' && this.shelf() === ALL);

  protected readonly results = computed(() =>
    searchLibrary(
      this.entries(),
      this.query(),
      this.filter(),
      this.shelf() === ALL ? null : this.shelf(),
      this.categories(),
    ),
  );
  /** The head over what a chip or a search shows: the shelf's name, or what was searched for. */
  protected readonly resultsLabel = computed(() => {
    const shelf = this.shelf() === ALL ? null : this.chips().find((c) => c.id === this.shelf());
    const q = this.query().trim();
    if (q) return shelf ? `“${q}” in ${shelf.label}` : `“${q}”`;
    return shelf?.label ?? 'All';
  });

  protected isInstalled(id: string): boolean {
    const e = this.entries().find((x) => x.id === id);
    return !!e && installedFor(e, this.installed()) !== undefined;
  }

  protected choose(id: string): void {
    this.category.set(this.shelf() === id && id !== ALL ? ALL : id);
  }

  /** A kind chosen in "What's what": the sheet closes on the Library showing that kind. */
  protected show(kind: Kind): void {
    this.kind.set(kind);
    this.explaining.set(false);
  }

  protected retry(): void {
    this.library.refresh();
  }
}
