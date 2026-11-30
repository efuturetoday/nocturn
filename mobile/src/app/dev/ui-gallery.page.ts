import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { IonContent } from '@ionic/angular/standalone';
import { LucideAudioLines, LucideMic, LucideSearch } from '@lucide/angular';
import { NRichText } from '../shared/ui/rich-text';
import { APPEARANCES, ThemeService, type Appearance } from '../core/theme/theme.service';
import {
  NAnswer,
  NButton,
  NFact,
  NKey,
  NLed,
  NLedCell,
  NLogLine,
  NMeter,
  NNote,
  NOptions,
  NPageHeader,
  NPageBody,
  NPager,
  NPane,
  NPlus,
  NRow,
  NSectionHead,
  NSelect,
  NSheet,
  NState,
  NStrip,
  NSwitch3,
  NTabs,
  NToggle,
  NTrack,
  type Cell,
  type Choice,
} from '../shared/ui';

/**
 * Every shared component (src/app/shared/ui) in one page, in the states the screens use, with the
 * appearance switch at the top so both themes can be checked. Development builds only: the route
 * comes from dev-routes.ts, which production replaces with an empty list.
 *
 * The content is the mockups' world (.agents/docs/app-design/), not the demo daemon's: this page
 * shows the components, not the app.
 */
@Component({
  selector: 'app-ui-gallery',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NRichText,
    IonContent,
    NPlus,
    LucideMic,
    LucideAudioLines,
    LucideSearch,
    NButton,
    NFact,
    NAnswer,
    NKey,
    NLed,
    NLedCell,
    NLogLine,
    NMeter,
    NNote,
    NOptions,
    NPageHeader,
    NPageBody,
    NPager,
    NPane,
    NRow,
    NSectionHead,
    NSelect,
    NSheet,
    NState,
    NStrip,
    NSwitch3,
    NTabs,
    NToggle,
    NTrack,
  ],
  templateUrl: './ui-gallery.page.html',
  styleUrl: './ui-gallery.page.scss',
})
export class UiGalleryPage {
  protected readonly theme = inject(ThemeService);
  protected readonly appearances: Choice[] = APPEARANCES.map((a) => ({ value: a, label: a }));

  protected readonly tab = signal<string | null>('waiting');
  protected readonly tabs: Choice[] = [
    { value: 'waiting', label: 'Waiting', count: 2, countAsk: true },
    { value: 'recent', label: 'Recent' },
  ];
  protected readonly holder = signal<string | null>('chat');
  protected readonly holders: Choice[] = [
    { value: 'chat', label: 'Chat', sub: 'holder' },
    { value: 'backup', label: 'backup', sub: 'agent' },
    { value: 'claude-desktop', label: 'claude-desktop', sub: 'device' },
    { value: 'voice', label: 'Voice', sub: 'holder' },
    { value: 'weather', label: 'weather', sub: 'code' },
  ];
  protected readonly paged = signal<string | null>('chat');
  /** Panes of different lengths, so each keeps a scroll position of its own. */
  protected paneRows(h: string): number[] {
    const n = [14, 3, 8, 1, 20][this.holders.findIndex((x) => x.value === h)] ?? 4;
    return Array.from({ length: n }, (_, i) => i + 1);
  }

  protected readonly chat = signal<Cell | null>('allow');
  protected readonly agent = signal<Cell | null>('ask');
  protected readonly remote = signal<Cell | null>('off');
  /** Allow on a holder that may not be given it here. */
  protected readonly noAllow: Cell[] = ['allow'];

  protected readonly remember = signal<string | null>('once');
  protected readonly rememberOptions: Choice[] = [
    { value: 'once', label: 'Once' },
    { value: 'chat', label: '2 h · this chat' },
    {
      value: 'always',
      label: 'Always',
      locked: true,
      reason: 'Always, in every chat is locked: this tool always asks.',
    },
  ];
  protected readonly effort = signal<string | null>('medium');
  protected readonly efforts: Choice[] = [
    { value: 'low', label: 'Low' },
    { value: 'medium', label: 'Medium' },
    { value: 'high', label: 'High' },
  ];
  protected readonly host = signal<string | null>('*.home.example');
  protected readonly hosts: Choice[] = [
    { value: 'any', label: 'Any host' },
    { value: '*.home.example', label: '*.home.example' },
    { value: 'github.com', label: 'github.com' },
  ];
  protected readonly filter = signal<string | null>('all');
  protected readonly filters: Choice[] = [
    { value: 'all', label: 'All' },
    { value: 'skills', label: 'Skills' },
    { value: 'plugins', label: 'Plugins' },
    { value: 'mcp', label: 'MCP' },
  ];

  protected readonly model = signal<string | null>('standard');
  protected readonly models: Choice[] = [
    { value: 'quick', label: 'Quick', sub: 'Small questions, lowest cost' },
    { value: 'standard', label: 'Standard', sub: 'The default' },
    { value: 'deep', label: 'Deep', sub: 'Hard problems, slowest' },
  ];
  protected readonly forNew = signal(false);
  protected readonly alwaysAsk = signal(true);

  protected readonly allowed = signal(0);
  protected readonly rich = signal(
    'Hi **Alice**, *thanks*.\n\n- the lemon tart\n- [the menu](https://example.com)\n\n> Friday at seven',
  );
  protected readonly level = signal(0.62);

  protected setAppearance(value: string | null): void {
    if (value) void this.theme.set(value as Appearance);
  }
}
