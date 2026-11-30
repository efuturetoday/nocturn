import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { NavigationEnd, Router, RouterLink } from '@angular/router';
import { NStrip } from './strip';
import { ConnectionService } from '../../core/services/connection.service';
import { toSignal } from '@angular/core/rxjs-interop';
import { filter, map } from 'rxjs';
import { DEMO_CONNECT_URL, DEMO_DEVICE, isDemoUrl } from '../../core/demo/is-demo';

/** The name of a server for a sentence: its host, or "the server" before there is one. */
export function serverName(url: string | null): string {
  if (!url) return 'the server';
  try {
    return new URL(url).hostname || 'the server';
  } catch {
    return 'the server';
  }
}

/** What the strip says: nothing outside /app (Discover and pairing, where "not connected" is the normal
    state), the demo notice, or offline once a server was chosen and the socket is down. */
export function stripKind(url: string, connected: boolean, serverUrl: string | null): 'offline' | 'demo' | null {
  if (!/^\/app(\/|\?|#|$)/.test(url) || serverUrl === null) return null;
  if (!connected) return 'offline';
  return isDemoUrl(serverUrl) ? 'demo' : null;
}

/**
 * The status strip under every page header: offline (the socket is down) or demo data, the latter as
 * one compact line whose CONNECT is a real target. `n-page-header`
 * renders it itself; it replaces the floating "Disconnected" pill and renders nothing while there is
 * nothing to say, nor outside /app.
 */
@Component({
  selector: 'n-status-strip',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NStrip, RouterLink],
  template: `
    @if (kind() === 'offline') {
      <n-strip kind="offline" [label]="connection.state() === 'disconnected' ? 'Offline' : 'Offline · retrying'">
        No connection to {{ server() }}. Trying again… You can read; sending waits.
      </n-strip>
    } @else if (kind() === 'demo') {
      <n-strip kind="info" label="Demo" compact>
        Sample data, nothing leaves this {{ device }}
        @if (connectUrl) {
          <!-- The demo site: no server to try from a page on GitHub Pages, so the way to your own is
               installing it. -->
          <a action class="connect" [href]="connectUrl" aria-label="Get started with your own server">Connect</a>
        } @else {
          <a action class="connect" routerLink="/discover" aria-label="Connect a server">Connect</a>
        }
      </n-strip>
    }
  `,
  styleUrl: './status-strip.scss',
})
export class NStatusStrip {
  protected readonly connection = inject(ConnectionService);
  protected readonly device = DEMO_DEVICE;
  protected readonly connectUrl = DEMO_CONNECT_URL;
  protected readonly server = computed(() => serverName(this.connection.currentUrl()));
  private readonly url = toSignal(
    inject(Router).events.pipe(
      filter((e): e is NavigationEnd => e instanceof NavigationEnd),
      map((e) => e.urlAfterRedirects),
    ),
    { initialValue: inject(Router).url },
  );
  protected readonly kind = computed(() =>
    stripKind(this.url(), this.connection.connected(), this.connection.currentUrl()),
  );
}
