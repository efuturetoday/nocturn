import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { Router } from '@angular/router';
import { IonContent } from '@ionic/angular/standalone';
import { App } from '@capacitor/app';
import { Capacitor } from '@capacitor/core';
import { AuthService } from '../../core/services/auth.service';
import { ConnectionService } from '../../core/services/connection.service';
import { WorkspaceService } from '../../core/services/workspace.service';
import { APPEARANCES, ThemeService, type Appearance } from '../../core/theme/theme.service';
import { DEMO_DEVICE, isDemoUrl } from '../../core/demo/is-demo';
import {
  NButton,
  NLedCell,
  NPageHeader,
  NPageBody,
  NRow,
  NSectionHead,
  NSelect,
  NStrip,
  type Choice,
} from '../../shared/ui';
import { PushPermission } from './push-permission.service';
import { ProfileService } from '../../core/services/profile.service';
import { Navigator } from '../../core/navigation/navigator';
import { duration } from '../approvals/words';

/**
 * How long "for a while" lasts in the active workspace, as its approvals say it ("2 h", "30 min"). It
 * is the workspace's own setting (workspace.json "forAWhile"), carried on its entry of the workspace
 * list; shown read-only, since no command changes it. A daemon that does not say keeps its default,
 * two hours.
 */
export function grantLasts(forAWhileMs: number | undefined): string {
  return duration(forAWhileMs || DEFAULT_FOR_A_WHILE_MS);
}

/** The daemon's default length of "for a while" (internal/workspace defaultWhile). */
const DEFAULT_FOR_A_WHILE_MS = 2 * 60 * 60_000;

const APPEARANCE_CHOICES: readonly Choice<Appearance>[] = APPEARANCES.map((a) => ({
  value: a,
  label: a === 'system' ? 'System' : a === 'light' ? 'Light' : 'Dark',
}));

/**
 * Settings (mock 19): what belongs to the household and to the app, one ruled list whose rows open
 * pushed pages and carry their value at the right. Only true settings live here: what an extension
 * connects to (an MCP server's account, SSH hosts, the mailbox, secret sources) is a connection on
 * that extension's page (model.md), and the one row here points there.
 */
@Component({
  selector: 'app-settings',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonContent, NPageHeader, NPageBody, NSectionHead, NRow, NLedCell, NSelect, NButton, NStrip],
  template: `
    <n-page-header heading="Settings">
      @if (!conn.connected()) {
        <n-strip kind="offline" label="Offline"
          ><b>No connection to {{ server() }}.</b> You can read; changes wait.</n-strip
        >
      }
    </n-page-header>
    <ion-content>
      <n-page-body>
        <n-section-head label="Server" />
        <n-row [name]="server()" mono [sub]="address()" [wrap]="false" [monoSub]="!demo()">
          @if (conn.connected()) {
            <n-led-cell state="allow" word="Online" />
          } @else {
            <n-led-cell state="off" word="Offline" hollow />
          }
        </n-row>

        <n-section-head label="Household" />
        <n-row name="Profile" [sub]="profileSub()" nav (click)="open('household')" />
        <n-row name="Devices" [sub]="devicesSub()" nav (click)="open('devices')"
          ><span>{{ auth.devices().length || '…' }}</span></n-row
        >
        <n-row name="Workspaces" [sub]="workspacesSub()" nav (click)="open('workspaces')"
          ><span>{{ workspaces.workspaces().length || '…' }}</span></n-row
        >
        <n-row
          name="Connections"
          sub="Accounts, SSH hosts, the mailbox and secret sources stand on their extensions’ pages"
          nav
          wrap
          (click)="openExtensions()"
        />

        <n-section-head label="This app" />
        <n-row name="Notifications" sub="Approvals, agent results, reminders" nav (click)="open('notifications')"
          ><span>{{ pushWord() }}</span></n-row
        >
        <n-row name="Voice" sub="Voice notes and spoken sessions" nav (click)="open('voice')" />
        <n-row name="Appearance" wrap>
          <n-select
            class="appearance"
            label="Appearance"
            [options]="choices"
            [value]="theme.appearance()"
            (valueChange)="setAppearance($event)"
          />
        </n-row>
        <n-row name="“For a while” lasts" sub="Timed approvals · set on the server"
          ><span>{{ grantLasts() }}</span></n-row
        >

        <div class="leave">
          <n-row [name]="'Disconnect from ' + server()" sub="Back to choosing a server; nothing on it changes">
            <button n-button small kind="destructive" type="button" (click)="disconnect()">Disconnect</button>
          </n-row>
        </div>
        <p class="foot">nocturn {{ version() }} · demo data {{ demo() ? 'on' : 'off' }}</p>
      </n-page-body>
    </ion-content>
  `,
  styleUrl: './settings.page.scss',
  host: { class: 'ion-page' },
})
export class SettingsPage {
  protected readonly conn = inject(ConnectionService);
  protected readonly auth = inject(AuthService);
  protected readonly workspaces = inject(WorkspaceService);
  protected readonly theme = inject(ThemeService);
  private readonly push = inject(PushPermission);
  private readonly profiles = inject(ProfileService);
  private readonly router = inject(Router);
  private readonly navigator = inject(Navigator);

  protected readonly choices = APPEARANCE_CHOICES;
  protected readonly grantLasts = computed(() => grantLasts(this.workspaces.activeInfo()?.forAWhileMs));

  protected readonly demo = computed(() => isDemoUrl(this.conn.currentUrl()));
  private readonly url = computed(() => {
    try {
      return new URL(this.conn.currentUrl() ?? '');
    } catch {
      return null;
    }
  });
  protected readonly server = computed(() => this.url()?.hostname ?? 'server');
  protected readonly address = computed(() => {
    const u = this.url();
    return u ? (this.demo() ? `sample data · nothing leaves this ${DEMO_DEVICE}` : u.host) : '—';
  });

  /** The profile's places and language, or what it still lacks. */
  protected readonly profileSub = computed(() => {
    const p = this.profiles.profile();
    if (!p) return 'Places, language, units, time zone';
    const places = p.places.map((pl) => pl.name).join(', ') || 'no places';
    return [places, p.language, p.timeZone].filter(Boolean).join(' · ');
  });
  protected readonly devicesSub = computed(() => {
    const n = this.auth.devices().length;
    return n ? `${n} paired · this ${this.selfName()}` : 'Paired devices';
  });
  protected readonly workspacesSub = computed(
    () =>
      this.workspaces
        .workspaces()
        .map((w) => w.title)
        .join(', ') || 'Folders of chats and agents',
  );
  protected readonly pushWord = computed(() => {
    switch (this.push.status()) {
      case 'granted':
        return 'on';
      case 'unknown':
        return '…';
      default:
        // Denied, not asked yet, or no push on this platform: nothing will notify.
        return 'off';
    }
  });
  protected readonly version = signal(Capacitor.isNativePlatform() ? '' : 'web');

  constructor() {
    void this.push.refresh();
    if (Capacitor.isNativePlatform()) {
      void App.getInfo().then(
        (i) => this.version.set(i.version),
        () => undefined,
      );
    }
  }

  private selfName(): string {
    const self = this.auth.devices().find((d) => d.id === this.auth.selfId());
    return self?.name ?? 'device';
  }

  protected open(page: string): void {
    void this.navigator.open(['/app/settings', page]);
  }

  /** Where the connections live: each on its extension's page, listed under Extensions. */
  protected openExtensions(): void {
    void this.navigator.open(['/app/extensions']);
  }

  protected setAppearance(a: string | null): void {
    if (!a) return;
    void this.theme.set(a as Appearance);
  }

  protected disconnect(): void {
    this.conn.disconnect();
    void this.router.navigate(['/discover'], { replaceUrl: true });
  }
}
