import { ChangeDetectionStrategy, Component, computed, input, signal } from '@angular/core';
import type { LibraryEntry } from '../../core/protocol/nocturn-protocol';
import { BlockComponent } from '../../shared/blocks/block';
import { MarkdownComponent } from '../../shared/markdown';
import { NButton, NFact, NLed, NLedCell, NNote, NRow, NSectionHead } from '../../shared/ui';
import {
  carriesWords,
  entryKinds,
  grantsOf,
  hostOf,
  meaningOf,
  ownToolName,
  primaryKind,
  sizeWord,
  stripFrontmatter,
} from './extensions.model';
import { KindLabel } from './kind-label';
import { needsOf, pitchOf, previewsOf, profileWords, versionWords } from './library.model';
import { TemplateRequestsSection } from './template-requests';

/**
 * An entry of the Library not yet installed, as a product page (the extension page draws it in its
 * body, its Install key fixed at the foot). On top what it shows: its widgets drawn from their
 * templates' demo data as Home draws them, or an example of what to ask it. Then what it is, first
 * (its kind and that kind's one line, `KINDS`), its pitch and its description, and four sections in
 * words: what it can do (each tool with what it does, its widgets, its
 * instructions), what it may reach (what the install review accepts once: its code's hosts, the
 * secrets its host holds, a server it dials, the household's fields, each widget's request), what
 * you need before it works, and about it (its kind first, then publisher, version, signature).
 */
@Component({
  selector: 'app-library-product',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    BlockComponent,
    KindLabel,
    MarkdownComponent,
    NButton,
    NFact,
    NLed,
    NLedCell,
    NNote,
    NRow,
    NSectionHead,
    TemplateRequestsSection,
  ],
  templateUrl: './library-product.html',
  styleUrl: './library-product.scss',
})
export class LibraryProduct {
  readonly entry = input.required<LibraryEntry>();
  /** The categories' labels, to name the shelf it stands on. */
  readonly shelf = input<string>();

  protected readonly reading = signal(false);

  protected readonly previews = computed(() => previewsOf(this.entry()));
  protected readonly pitch = computed(() => pitchOf(this.entry()));
  /** The description, where it says more than the pitch. */
  protected readonly about = computed(() => {
    const e = this.entry();
    return e.description && e.description !== this.pitch() ? e.description : '';
  });
  private readonly kinds = computed(() => entryKinds(this.entry()));
  /** What it is, said first (a plugin with its skill is a plugin), and what rides along. */
  protected readonly kind = computed(() => primaryKind(this.kinds()) ?? 'skill');
  protected readonly also = computed(() => this.kinds().find((k) => k !== this.kind()));
  protected readonly kindWords = computed(() => carriesWords(this.kinds()));
  /** The one line that says what that kind is (`KINDS`). */
  protected readonly meaning = computed(() => meaningOf(this.kinds()));
  protected readonly isPlugin = computed(() => this.kinds().includes('plugin'));
  protected readonly isServer = computed(() => this.kinds().includes('mcp'));
  protected readonly isSkill = computed(() => this.kinds().includes('skill'));

  /** Each tool as the tree will name it, with what it does in its own words. */
  protected readonly tools = computed(() => {
    const e = this.entry();
    const said = new Map((e.toolInfo ?? []).map((t) => [t.name, t.description ?? '']));
    return (e.tools ?? []).map((t) => ({ key: t, name: ownToolName(e.id, t), what: said.get(t) || undefined }));
  });

  /** What installing accepts, each with the cell it sets; the household's fields are not among them:
      they stay off until shared. */
  protected readonly grants = computed(() => grantsOf(this.entry()));
  protected readonly secrets = computed(() =>
    (this.entry().secrets ?? []).map((s) => ({
      name: s.label || s.name,
      to: s.host && !s.host.startsWith('{{') ? s.host : 'the address you give it',
    })),
  );
  protected readonly profile = computed(() => (this.entry().profile ?? []).map((f) => profileWords(f)));
  protected readonly server = computed(() => (this.entry().url ? hostOf(this.entry().url!) : ''));

  protected readonly needs = computed(() => needsOf(this.entry()));

  protected readonly skillText = computed(() => {
    const raw = this.entry().skill;
    return raw ? stripFrontmatter(raw) : '';
  });
  protected readonly skillNote = computed(() => {
    const bytes = this.entry().skill?.length ?? 0;
    return bytes ? `What it tells the assistant · ${sizeWord(bytes)}` : 'What it tells the assistant';
  });
  protected readonly version = computed(() => versionWords(this.entry()));
}
