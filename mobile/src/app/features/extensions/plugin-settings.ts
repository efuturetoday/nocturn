import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  linkedSignal,
  signal,
  untracked,
} from '@angular/core';
import { ConnectionService } from '../../core/services/connection.service';
import { PluginService } from '../../core/services/plugin.service';
import { FormComponent, formProblems } from '../../shared/form';
import { Credential } from '../../shared/secrets';
import { NButton, NNote, NSectionHead, NState } from '../../shared/ui';

/**
 * A plugin's settings on its extension page (ADR-37, ADR-39): the form its plugin.json declares,
 * rendered by the one form renderer, and its credentials, each under its declared label as a
 * credential line (`app-credential`): how it stands and the key that opens its sheet, where a value is
 * pasted once (only over a private connection) or one of the owner's secrets that may go to the
 * credential's host is used. The credential then points at that secret; its value is never sent back.
 */
@Component({
  selector: 'app-plugin-settings',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [Credential, FormComponent, NButton, NNote, NSectionHead, NState],
  template: `
    @if (settings(); as s) {
      @if (s.schema || s.credentials.length) {
        <n-section-head label="Settings" />
        @if (missing()) {
          <n-note tone="ask" class="missing">Still needed: {{ missing() }}.</n-note>
        }
        @if (s.schema) {
          <div class="form">
            <app-form [schema]="s.schema" [(values)]="values" [showProblems]="tried()" />
            <button n-button kind="secondary" block type="button" [disabled]="!online() || !dirty()" (click)="save()">
              Save settings
            </button>
          </div>
        }
        @for (c of s.credentials; track c.name) {
          <div class="credential">
            <span class="label">{{ c.label || c.name }}</span>
            <app-credential
              [word]="c.label || c.name"
              [title]="title() || plugin()"
              [hosts]="c.host ? [c.host] : []"
              [consumer]="plugin() + '/' + c.name"
              [current]="c.secret"
              [set]="c.set"
              [suggest]="plugin() + '-' + c.name"
              [why]="c.host ? undefined : 'Its host comes from the settings above; save them first.'"
            />
          </div>
        }
      }
    } @else if (online()) {
      <n-section-head label="Settings" />
      <n-state kind="loading" [rows]="2" />
    }
  `,
  styleUrl: './plugin-settings.scss',
})
export class PluginSettingsSection {
  readonly plugin = input.required<string>();
  /** What the page calls the plugin ("Fuel prices"), for its credentials' sheets. */
  readonly title = input<string>();

  private readonly plugins = inject(PluginService);
  private readonly conn = inject(ConnectionService);

  protected readonly online = this.conn.connected;
  protected readonly settings = computed(() => this.plugins.settings()[this.plugin()] ?? null);
  /** What the form holds: the stored values until edited, again whenever the daemon sends new ones. */
  protected readonly values = linkedSignal(() => ({ ...(this.settings()?.values ?? {}) }));
  protected readonly tried = signal(false);
  /** The settings still needed, by their titles. A missing credential says so on its own line. */
  protected readonly missing = computed(() => {
    const s = this.settings();
    if (!s) return '';
    return (s.missing ?? [])
      .filter((n) => !s.credentials.some((c) => c.name === n))
      .map((n) => s.schema?.properties[n]?.title || n)
      .join(', ');
  });
  protected readonly dirty = computed(() => {
    const stored = this.settings()?.values ?? {};
    const now = this.values();
    const keys = new Set([...Object.keys(stored), ...Object.keys(now)]);
    return [...keys].some((k) => (stored[k] ?? '') !== (now[k] ?? ''));
  });

  constructor() {
    effect(() => {
      const name = this.plugin();
      if (this.conn.connected()) untracked(() => this.plugins.readSettings(name));
    });
  }

  protected save(): void {
    this.tried.set(true);
    if (Object.keys(formProblems(this.settings()?.schema, this.values())).length) return;
    const values: Record<string, string> = {};
    for (const [k, v] of Object.entries(this.values())) if (v.trim() !== '') values[k] = v.trim();
    this.plugins.configure(this.plugin(), values, {});
    this.tried.set(false);
  }
}
