import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal } from '@angular/core';
import { IonContent, IonFooter, NavController } from '@ionic/angular/standalone';
import type { AgentRequest, AgentRequestTool, Cell } from '../../core/protocol/nocturn-protocol';
import { AgentService } from '../../core/services/agent.service';
import { ConnectionService } from '../../core/services/connection.service';
import { PermissionTreeService } from '../../core/services/permission-tree.service';
import {
  NButton,
  NLed,
  NLedCell,
  NPageHeader,
  NPageBody,
  NRow,
  NSectionHead,
  NState,
  NStrip,
  NSwitch3,
} from '../../shared/ui';
import { ANY, cellOf, findNode, holderName, patternsOf, typeWords } from './permission-model';

/** One requested line: the switch starts at what the agent holds, else at what it proposes. */
interface Line {
  tool: AgentRequestTool;
  value: Cell;
  changed: boolean;
}

/**
 * An agent asks for tools (mock 14): its `tools:` as a proposed column. Each requested tool has a
 * three-way switch preset to what the agent holds, or to what accepting proposes where it holds
 * nothing; the owner may change any line before granting, and a changed line says what was proposed.
 * "Grant these" accepts (`agent.accept`, with the owner's own cell for every line that differs from
 * the proposal); "Not now" leaves the agent with what it has, and nothing where it has nothing.
 *
 * The route is `/app/permissions/request/<holder>`, the holder being `agent:<name>` (a bare name is
 * read as an agent's).
 */
@Component({
  selector: 'app-permission-request',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonContent,
    IonFooter,
    NButton,
    NLedCell,
    NPageHeader,
    NPageBody,
    NRow,
    NSectionHead,
    NState,
    NStrip,
    NSwitch3,
    NLed,
  ],
  templateUrl: './request.page.html',
  styleUrl: './request.page.scss',
  host: { class: 'ion-page' },
})
export class PermissionRequestPage {
  /** From the route. */
  readonly holder = input<string>();

  protected readonly perms = inject(PermissionTreeService);
  private readonly conn = inject(ConnectionService);
  private readonly agents = inject(AgentService);
  private readonly nav = inject(NavController);

  protected readonly online = this.conn.connected;
  protected readonly name = computed(() => {
    const h = this.holder() ?? '';
    return h.includes(':') ? holderName(h) : h;
  });
  protected readonly request = computed<AgentRequest | null>(() => this.perms.requests().get(this.name()) ?? null);

  /** The owner's choices, by tool; a line without one shows its starting value. */
  private readonly choices = signal<ReadonlyMap<string, Cell>>(new Map());
  protected readonly granting = signal(false);

  protected readonly lines = computed<Line[]>(() =>
    (this.request()?.tools ?? [])
      .filter((t) => t.requested)
      .map((t) => {
        const value = this.choices().get(t.tool) ?? this.accepted(t.tool) ?? t.proposed ?? 'off';
        return { tool: t, value, changed: value !== t.proposed };
      }),
  );
  /** What it holds without having asked for it: shown, changed on the tree. */
  protected readonly held = computed(() => (this.request()?.tools ?? []).filter((t) => !t.requested && t.has));
  protected readonly changedCount = computed(() => this.lines().filter((l) => l.changed).length);

  protected readonly sub = computed(() => {
    const a = this.agents.agents().find((x) => x.name === this.name());
    if (!a) return 'Agent';
    return a.when ? 'Agent · runs on a schedule' : 'Agent · runs when fired';
  });

  constructor() {
    effect(() => {
      if (this.online() && this.name()) this.perms.request(this.name());
    });
    // The daemon answers an accept with the request as it now stands: then the page has done its job.
    let seen: AgentRequest | null = null;
    effect(() => {
      const r = this.request();
      if (this.granting() && r && r !== seen) {
        this.granting.set(false);
        this.leave();
      }
      if (!this.granting()) seen = r;
    });
    effect(() => {
      if (this.perms.requestError()) this.granting.set(false);
    });
  }

  /** What a line's tool takes as targets, in words: Allow on it is every one, `*`. */
  protected targetWords(tool: string): string {
    const node = findNode(this.perms.tree(), `builtin/${tool}`)?.node;
    if (!node?.type) return 'no target named';
    const w = typeWords(node.type);
    return `${w.by} · allow is ${w.any.toLowerCase()} (*)`;
  }

  /**
   * The cell accepting would replace: the agent's rule on the tool itself, or on `*` (an Allow on a
   * tool with targets). `has` is the strictest of all its rules there, a pattern's among them, and a
   * line preset to an Allow it holds only at one host would grant every host.
   */
  private accepted(tool: string): Cell | null {
    const node = findNode(this.perms.tree(), `builtin/${tool}`)?.node;
    if (!node) return null;
    const holder = `agent:${this.name()}`;
    const any = patternsOf(node).find((p) => p.pattern === ANY);
    const anyCell = any && cellOf(any, holder);
    if (anyCell?.origin === 'set' && anyCell.cell === 'allow') return 'allow';
    const own = cellOf(node, holder);
    return own?.origin === 'set' ? own.cell : null;
  }

  /** What the agent holds at a tool now, its patterns included: "allow at *.home.example". */
  protected holds(t: AgentRequestTool): string {
    const node = findNode(this.perms.tree(), `builtin/${t.tool}`)?.node;
    const holder = `agent:${this.name()}`;
    if (!node) return t.has ? `has ${t.has}` : 'has nothing yet';
    const parts: string[] = [];
    const own = cellOf(node, holder);
    if (own?.origin === 'set') parts.push(`has ${own.cell}`);
    for (const p of patternsOf(node)) {
      const c = cellOf(p, holder);
      if (c?.origin === 'set') parts.push(`${c.cell} at ${p.pattern}`);
    }
    return parts.length ? parts.join(' · ') : 'has nothing yet';
  }

  protected choose(tool: string, c: Cell | null): void {
    if (c) this.choices.update((m) => new Map(m).set(tool, c));
  }

  protected grant(): void {
    const cells: Record<string, Cell> = {};
    for (const l of this.lines()) if (l.changed) cells[l.tool.tool] = l.value;
    this.granting.set(true);
    this.perms.accept(this.name(), cells);
  }

  protected leave(): void {
    void this.nav.navigateBack(['/app/permissions'], { queryParams: { holder: `agent:${this.name()}` } });
  }
}
