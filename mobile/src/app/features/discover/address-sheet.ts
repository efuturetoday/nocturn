import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { ModalController } from '@ionic/angular/standalone';
import { daemonAddress, defaultPortOf, DEFAULT_PORT, type DaemonAddress } from '../../core/util/daemon-url';
import { NButton, NNote, NSheet } from '../../shared/ui';

/** What the address sheet hands back: the socket URL, the host as typed, a pairing code it carried. */
export type Address = DaemonAddress;

/**
 * Enter a server by address: a sheet with two labelled fields, never an ion-alert. The host may be an
 * IP or a name (the LAN, plain `ws://`), an `https://` address (a reverse proxy: TLS, `wss://`, port
 * 443 unless another is given), or the whole link `nocturn pair` printed, whose code then pairs at
 * once. The port follows what the host says (443 for `https://`, a port written in it, else 8080)
 * until one is typed. Under the fields one line says where it will connect. Dismisses with an
 * `Address`, or with nothing when it was closed.
 */
@Component({
  selector: 'app-address-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NSheet, NButton, NNote],
  template: `
    <n-sheet heading="Where is nocturn running?" dismissLabel="Close" (dismiss)="close()">
      <form class="form" (submit)="$event.preventDefault(); submit()">
        <label class="field">
          <span class="cap">Host</span>
          <input
            class="input"
            name="host"
            type="text"
            inputmode="url"
            autocomplete="off"
            autocapitalize="off"
            spellcheck="false"
            placeholder="192.168.1.20 or https://nocturn.example"
            [value]="host()"
            (input)="typeHost($any($event.target).value)"
          />
        </label>
        <label class="field port">
          <span class="cap">Port</span>
          <input
            class="input"
            name="port"
            type="text"
            inputmode="numeric"
            autocomplete="off"
            [value]="port()"
            (input)="typePort($any($event.target).value)"
          />
        </label>
        @if (target(); as t) {
          <p class="where">
            {{ t.url.startsWith('wss:') ? 'Connects with TLS to' : 'Connects to' }} <code>{{ t.url }}</code>
          </p>
        }
        @if (error()) {
          <n-note tone="danger" class="error">{{ error() }}</n-note>
        }
        <button n-button kind="primary" block type="submit">Connect</button>
      </form>
    </n-sheet>
  `,
  styleUrl: './address-sheet.scss',
})
export class AddressSheet {
  private readonly modals = inject(ModalController);

  protected readonly host = signal('');
  protected readonly port = signal(String(DEFAULT_PORT));
  protected readonly error = signal('');
  /** A port was typed: it no longer follows the host. */
  private readonly portTyped = signal(false);

  /** Where Connect would go, once the host is one. */
  protected readonly target = computed(() => {
    const port = Number(this.port().trim() || defaultPortOf(this.host()));
    return this.host().trim() ? daemonAddress(this.host(), port) : null;
  });

  protected typeHost(v: string): void {
    this.host.set(v);
    if (!this.portTyped()) this.port.set(String(defaultPortOf(v)));
  }

  protected typePort(v: string): void {
    this.port.set(v);
    this.portTyped.set(true);
  }

  protected submit(): void {
    const host = this.host().trim();
    if (!host) {
      this.error.set('Type the address of the machine running nocturn.');
      return;
    }
    const port = Number(this.port().trim() || defaultPortOf(host));
    if (!Number.isInteger(port) || port < 1 || port > 65535) {
      this.error.set('The port is a number between 1 and 65535. nocturn uses 8080 unless told otherwise.');
      return;
    }
    const address = daemonAddress(host, port);
    if (!address) {
      this.error.set('That is not an address. Type a host such as 192.168.1.20, or https:// and a name.');
      return;
    }
    void this.modals.dismiss(address satisfies Address, 'connect');
  }

  protected close(): void {
    void this.modals.dismiss(null, 'cancel');
  }
}
