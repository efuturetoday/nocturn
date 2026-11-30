import { Component, ChangeDetectionStrategy, inject, computed, signal, DestroyRef } from '@angular/core';
import { Router } from '@angular/router';
import { IonContent, ModalController } from '@ionic/angular/standalone';
import { PairPage } from '../pair/pair.page';
import { AddressSheet, type Address } from './address-sheet';
import { Greeting } from './greeting';
import { DiscoveryService } from '../../core/services/discovery.service';
import { DaemonService } from '../../core/services/daemon.service';
import { ConnectionService } from '../../core/services/connection.service';
import { AuthService } from '../../core/services/auth.service';
import { DEMO_BEARER, DEMO_HOST, isDemoUrl } from '../../core/demo/is-demo';
import { NButton, NNote, NPageBody, NRow, NSectionHead, NState, NStrip, sheetOptions } from '../../shared/ui';

const RESCAN_MS = 4000;

@Component({
  selector: 'app-discover',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonContent, Greeting, NButton, NPageBody, NRow, NSectionHead, NState, NStrip, NNote],
  template: `
    <ion-content [fullscreen]="true">
      @if (offline()) {
        <n-strip kind="offline" label="No network">This phone is offline. Sample data still works.</n-strip>
      }
      <n-page-body fill end="screen">
        <!-- The mark: nocturn and a block caret, the same mark as the app icon, over the slogan. -->
        <app-greeting class="hero" />

        @if (sameOrigin()) {
          <!-- Served by the daemon: there is exactly one host and we are already at it. -->
          <div class="found">
            @if (pairingCancelled()) {
              <!-- Cancelling used to leave a spinner with no control on it: the whole screen is
                   hidden in same-origin mode, so there was nothing else to press. -->
              <n-section-head label="This server" />
              <n-row kind="srv" mono [name]="daemonName()" sub="Served to this browser">
                <button n-button small type="button" (click)="pairHere()">Pair</button>
              </n-row>
            } @else {
              <n-state kind="loading" [rows]="1" />
              <p class="wait">Pairing this browser…</p>
            }
          </div>
        } @else {
          <div class="found">
            <n-section-head label="On this network" [count]="discovery.available ? 'scanning' : undefined" />
            @if (connecting()) {
              <n-state kind="loading" [rows]="1" />
              <p class="wait">Connecting…</p>
            } @else if (discovery.error()) {
              <n-state
                kind="error"
                title="Could not look for servers."
                text="Enter the address instead, or check that nocturn may use the local network."
                retryLabel="Look again"
                (retry)="rescan()"
              />
            } @else {
              @for (h of discovery.hosts(); track h.url) {
                <n-row kind="srv" mono monoSub [name]="h.name" [sub]="h.url">
                  <button n-button small type="button" (click)="connect(h.url, h.name)">Connect</button>
                </n-row>
              } @empty {
                @if (discovery.available) {
                  <!-- Perpetual scan: a row with words, not a spinner. -->
                  <n-row kind="···" name="Still looking…" sub="Servers announce themselves on Wi-Fi" />
                } @else {
                  <!-- A browser cannot send a multicast query: say so, and offer the ways in that work. -->
                  <n-note>
                    <b>A browser cannot look for servers.</b> Enter an address below, or look around first.
                  </n-note>
                }
              }
            }
          </div>
        }

        <span class="grow"></span>

        @if (!sameOrigin()) {
          <div class="actions">
            <button n-button block type="button" (click)="manual()">Enter address</button>
            <!-- The honest answer to "there is no server yet": everything works, in-process,
                 against a scripted daemon. -->
            <button n-button block class="quiet" type="button" (click)="tryDemo()">
              Look around with sample data
            </button>
          </div>
        }
      </n-page-body>
    </ion-content>
  `,
  styleUrl: './discover.page.scss',
})
export class DiscoverPage {
  protected readonly discovery = inject(DiscoveryService);
  protected readonly connection = inject(ConnectionService);
  private readonly daemon = inject(DaemonService);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly modalCtrl = inject(ModalController);

  protected readonly connecting = computed(
    () => this.connection.state() === 'connecting' || this.connection.state() === 'reconnecting',
  );

  /** The phone has no network at all: said once under the top, with what still works. */
  protected readonly offline = signal(typeof navigator !== 'undefined' && !navigator.onLine);

  /** True once the probe has found a daemon behind this page's own origin (browser builds only). */
  protected readonly sameOrigin = signal(false);

  /** The pairing sheet was dismissed without pairing, so offer a way back into it. */
  protected readonly pairingCancelled = signal(false);

  /** The daemon's own name, shown on the retry button so it is clear what is being paired with. */
  protected readonly daemonName = signal('');

  constructor() {
    const destroyRef = inject(DestroyRef);
    const setOffline = () => this.offline.set(!navigator.onLine);
    window.addEventListener('online', setOffline);
    window.addEventListener('offline', setOffline);
    destroyRef.onDestroy(() => {
      window.removeEventListener('online', setOffline);
      window.removeEventListener('offline', setOffline);
    });
    void this.daemon.probeLocal().then((info) => {
      if (info) {
        // Served by a daemon: there is nothing to discover and nowhere else to go. Skip straight to
        // pairing with the origin this page came from — scanning the LAN here would offer other
        // daemons this page cannot be repointed at.
        this.sameOrigin.set(true);
        this.daemonName.set(info.name);
        void this.pairHere();
        return;
      }
      // Perpetual discovery: scan now, then re-scan on an interval so the spinner keeps listening
      // and newly-appearing daemons show up. Cleaned up when the page is destroyed.
      //
      // Only where scanning is a thing that can happen. A browser has no way to browse a LAN, so a
      // timer there would wake every four seconds for the rest of the session to do nothing.
      if (!this.discovery.available) return;
      void this.discovery.scan();
      const timer = setInterval(() => void this.discovery.scan(), RESCAN_MS);
      destroyRef.onDestroy(() => clearInterval(timer));
    });
  }

  protected async rescan(): Promise<void> {
    await this.discovery.scan();
  }

  /** The address sheet: host and port, labelled. */
  protected async manual(): Promise<void> {
    const modal = await this.modalCtrl.create({
      ...sheetOptions(),
      component: AddressSheet,
    });
    await modal.present();
    const { data } = await modal.onDidDismiss<Address | null>();
    if (data) await this.connect(data.url, data.host, data.code);
  }

  /** Enter the in-app demo: a scripted daemon behind the same wire protocol, no host involved. */
  protected async tryDemo(): Promise<void> {
    await this.connect(this.discovery.manualUrl(DEMO_HOST, 8765));
  }

  /** Pair with the daemon that served this page. Also the retry after a cancelled sheet. */
  protected async pairHere(): Promise<void> {
    this.pairingCancelled.set(false);
    await this.connect(this.daemon.localUrl());
  }

  /** Connect to a daemon, pairing first where this device has no bearer for it; `code` is a pairing
      code the address carried (the link `nocturn pair` printed, pasted whole), redeemed at once. */
  protected async connect(url: string, name?: string, code?: string): Promise<void> {
    // A browser served by the daemon has one candidate host and cannot be repointed, so remembering
    // it would only leave a stale entry to mislead a later LAN session.
    // The demo is refused by remember() itself, so this stays about the one case it is about.
    if (!this.sameOrigin()) await this.discovery.remember(url);
    // The demo has nothing to pair with, so it skips the pairing sheet. Nor is it persisted: the
    // next launch starts here again, which is the point — it is a look around, not a destination.
    let bearer = isDemoUrl(url) ? DEMO_BEARER : await this.auth.bearerFor(url);
    if (!bearer) {
      // Ask the daemon which way in it has open before offering one. A code is armed only while
      // nothing in the household can relay a join code, so guessing gets it wrong exactly once per
      // household — and the wrong guess is a code field for a code that does not exist.
      const info = await this.daemon.probe(url);
      // Not paired to this daemon yet → pairing overlay; it dismisses with the bearer.
      // A full page in the same flow, not a half sheet: it names the server, so it is told the name.
      const modal = await this.modalCtrl.create({
        ...sheetOptions({ full: true }),
        component: PairPage,
        componentProps: {
          url,
          serverName: info?.name ?? name ?? new URL(url).hostname,
          bootstrap: info?.bootstrap ?? true,
          paired: info?.paired ?? true,
          ...(code ? { linkCode: code } : {}),
        },
      });
      await modal.present();
      const { data } = await modal.onDidDismiss<string>();
      if (!data) {
        // Cancelled. In same-origin mode the host list and the manual footer are both hidden, so
        // without this the page is left as a spinner with nothing on it to press.
        this.pairingCancelled.set(true);
        return;
      }
      bearer = data;
    }
    this.connection.connect(url, bearer);
    // Root nav: replace history so you can't swipe/back into the discover screen from the app.
    await this.router.navigate(['/app', 'chat'], { replaceUrl: true });
  }
}
