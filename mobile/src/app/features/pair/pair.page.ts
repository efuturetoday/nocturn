import { Component, ChangeDetectionStrategy, inject, signal, computed, Input, OnInit } from '@angular/core';
import { Capacitor } from '@capacitor/core';
import { PushNotifications } from '@capacitor/push-notifications';
import { IonContent, IonInputOtp, ModalController } from '@ionic/angular/standalone';
import { AuthService } from '../../core/services/auth.service';
import { DaemonService } from '../../core/services/daemon.service';
import { PushService } from '../../core/services/push.service';
import { NButton, NNote, NPageHeader, NPageBody, NRow, NSectionHead, NState, NStrip } from '../../shared/ui';

/**
 * Pairing, a full page in the flow (presented as a full-screen modal from Discover). Redeem the
 * daemon's 6-digit code (→ /pair) or join an already-paired daemon by relaying a code (→ /join →
 * /join/confirm). The four states of what the daemon offers (`bootstrap` x `paired`) each have a way
 * forward and a way back. After pairing, on a phone, one more page asks for notifications.
 * On success it dismisses with the bearer; the caller connects. `url` is passed via componentProps.
 */
type Step = 'code' | 'join' | 'stuck' | 'notify';

@Component({
  selector: 'app-pair',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonContent, IonInputOtp, NButton, NNote, NPageHeader, NPageBody, NRow, NSectionHead, NState, NStrip],
  template: `
    <n-page-header
      [heading]="step() === 'notify' ? 'Notifications' : 'Pair this phone'"
      [sub]="serverName + ' · ' + address"
      close
      (closed)="cancel()"
    />
    @if (offline()) {
      <n-strip kind="offline" label="No network">This phone is offline. Pairing needs the same Wi-Fi as the server.</n-strip>
    }

    <ion-content>
      <n-page-body fill end="screen">
        @switch (step()) {
          @case ('code') {
            <p class="lead">
              @if (bootstrap) {
                Enter the six digits shown in the terminal where nocturn is running.
              } @else {
                No code is active on {{ serverName }}. Run <code>nocturn pair</code> there for one, or ask a device
                that is already paired.
              }
            </p>
            <ion-input-otp
              shape="rectangular"
              [length]="6"
              type="number"
              [disabled]="busy()"
              [value]="code()"
              (ionInput)="code.set($any($event.detail).value ?? '')"
              (ionComplete)="pair()"
            />
            <div class="meter cap">
              <span>{{ code().length }} / 6</span>
              <span class="grow"></span>
              <span>code lasts 5 min</span>
            </div>
            <n-note class="where">
              No code on screen? Run <code>nocturn pair</code> on that machine. A code lasts five minutes.
            </n-note>
            @if (paired) {
              <n-section-head label="Other way" />
              <n-row name="Ask a device that is already paired" sub="It shows a code for you to type here">
                <button n-button small type="button" [disabled]="busy()" (click)="startJoin()">Ask</button>
              </n-row>
            }
          }
          @case ('join') {
            <p class="lead">
              @if (reachable() === 0) {
                No paired device is connected to show a code. Open nocturn on a device you already have, or run
                <code>nocturn pair</code> on the server for a code of your own.
              } @else {
                Open nocturn on a paired device and type the code from Settings, Pairing requests.
              }
            </p>
            <ion-input-otp
              shape="rectangular"
              [length]="6"
              type="number"
              [disabled]="busy()"
              [value]="joinCode()"
              (ionInput)="joinCode.set($any($event.detail).value ?? '')"
              (ionComplete)="confirmJoin()"
            />
            <div class="meter cap"><span>{{ joinCode().length }} / 6</span></div>
            <!-- Never a one-way door: whatever brought us here, there is a way back to the other way in. -->
            <n-section-head label="Other way" />
            <n-row name="Enter a code from the server instead" sub="Run nocturn pair on that machine">
              <button n-button small type="button" (click)="backToCode()">Back</button>
            </n-row>
          }
          @case ('stuck') {
            <!-- No code armed and nothing that could relay one: there is genuinely nothing to type. -->
            <p class="lead">
              No pairing code is active on {{ serverName }}, and no paired device is available to let this one in.
            </p>
            <n-note class="where">
              On the machine running nocturn, run <code>nocturn pair</code>. It prints a fresh code and a link, any
              time.
            </n-note>
            <div class="buttons">
              <button n-button kind="primary" block type="button" [disabled]="busy()" (click)="retry()">
                I have run it, check again
              </button>
              <button n-button block type="button" (click)="cancel()">Back to servers</button>
            </div>
          }
          @case ('notify') {
            <p class="lead">Allow notifications so an approval can reach you when the app is closed.</p>
            <n-note class="where">
              A notification only says that something is waiting. Nothing can be allowed from it: you open the app
              and decide there.
            </n-note>
            <div class="buttons">
              <button n-button kind="primary" block type="button" [disabled]="busy()" (click)="allowNotifications()">
                Allow notifications
              </button>
              <button n-button block class="quiet" type="button" [disabled]="busy()" (click)="notNow()">Not now</button>
            </div>
          }
        }

        @if (busy()) {
          <n-state kind="loading" [rows]="1" />
        }
        @if (error(); as err) {
          <n-note tone="danger" class="where">{{ err }}</n-note>
        }
      </n-page-body>
    </ion-content>
  `,
  styleUrl: './pair.page.scss',
})
export class PairPage implements OnInit {
  /** ws:// (or wss://) URL of the daemon to pair with (set via modal componentProps). */
  @Input() url = '';

  /** The daemon's own name, for the header and for the sentences that name it. */
  @Input() serverName = '';

  /** A pairing code is armed on the daemon right now (from `daemon.json`). */
  @Input() bootstrap = true;

  /**
   * Something in the household can already bring another device in (from `daemon.json`).
   *
   * Together with `bootstrap` this is what decides which of four screens appears. One bit could not:
   * "no code armed" means *ask a paired device* when one exists and *there is no way in at all* when
   * none does, and an earlier version of this page treated both as the first — auto-starting a join
   * that asked for a code no device in existence could display, with no link back.
   */
  @Input() paired = true;

  /** A pairing code the address carried (the link `nocturn pair` printed, typed or pasted whole as the
      address): redeemed at once, as a link's code in this page's own address is. */
  @Input() linkCode = '';

  private readonly auth = inject(AuthService);
  private readonly daemon = inject(DaemonService);
  private readonly modalCtrl = inject(ModalController);
  private readonly push = inject(PushService);

  protected readonly code = signal('');
  protected readonly joinId = signal<string | null>(null);
  protected readonly joinCode = signal('');
  /** How many paired devices are connected to display the join code. 0 means nobody is watching. */
  protected readonly reachable = signal<number | null>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);
  protected readonly step = signal<Step>('code');
  protected readonly offline = signal(typeof navigator !== 'undefined' && !navigator.onLine);
  /** The bearer once paired, held while the notification page is up. */
  private bearer: string | null = null;

  protected get address(): string {
    try {
      return new URL(this.url).host;
    } catch {
      return this.url;
    }
  }

  ngOnInit(): void {
    this.serverName ||= this.address;
    this.step.set(this.entryStep());
    // A code handed over in the link `nocturn pair` printed: redeem it and be done. The fragment is
    // scrubbed either way — it never reached the server, and it must not sit in the address bar or
    // survive into a bookmark.
    const code = /^\d{6}$/.test(this.linkCode) ? this.linkCode : this.codeFromLink();
    if (code) {
      this.code.set(code);
      void this.pair();
    }
  }

  /**
   * The pairing code from `#c=…`, if this page was opened by the link `nocturn pair` printed.
   *
   * The FRAGMENT specifically: it is never sent to a server, so it appears in no access log and no
   * Referer header. It is scrubbed from the address bar immediately, and it is single-use, five
   * minutes and five attempts anyway — a spent code is worth nothing to whoever finds it in history.
   */
  private codeFromLink(): string | null {
    const match = /(?:^|[#&])c=(\d{6})\b/.exec(location.hash);
    if (!match) return null;
    history.replaceState(null, '', location.pathname + location.search);
    return match[1];
  }

  /** Which of the four states the daemon's descriptor puts us in. */
  private entryStep(): Step {
    return !this.bootstrap && !this.paired ? 'stuck' : 'code';
  }

  protected async pair(): Promise<void> {
    await this.run(
      () => this.auth.pair(this.url, this.code()),
      'That code did not work. Check the digits, or run nocturn pair for a new one.',
    );
  }

  protected async startJoin(): Promise<void> {
    await this.guard(async () => {
      const { joinId, reachable } = await this.auth.join(this.url);
      this.reachable.set(reachable);
      this.joinId.set(joinId);
      this.step.set('join');
    }, 'The server did not accept the request.');
  }

  /** Leave the join flow for the code field. The link whose absence made an expired code a trap. */
  protected backToCode(): void {
    this.joinId.set(null);
    this.joinCode.set('');
    this.step.set(this.entryStep());
    this.error.set(null);
  }

  /** Re-ask the daemon after the user has run `nocturn pair`, so the screen can move on by itself. */
  protected async retry(): Promise<void> {
    await this.guard(async () => {
      const info = await this.daemon.probe(this.url);
      if (!info) return;
      this.bootstrap = info.bootstrap;
      this.paired = info.paired;
      this.step.set(this.entryStep());
      if (this.step() === 'stuck') this.error.set('Still no code. Run nocturn pair on the machine running nocturn.');
    }, `Could not reach ${this.serverName}.`);
  }

  protected async confirmJoin(): Promise<void> {
    const jid = this.joinId();
    if (jid)
      await this.run(
        () => this.auth.joinConfirm(this.url, jid, this.joinCode()),
        'That code did not work. Check it on the paired device.',
      );
  }

  protected cancel(): void {
    void this.modalCtrl.dismiss(null, 'cancel');
  }

  /** Ask the OS for the permission now, while the reason is on screen; the push token follows by itself. */
  protected async allowNotifications(): Promise<void> {
    this.busy.set(true);
    try {
      await PushNotifications.requestPermissions();
    } catch {
      // Denied or unavailable: the app works without, and Settings can ask again.
    } finally {
      this.busy.set(false);
    }
    await this.finish();
  }

  /** Not now is a decision: stored, so the system is not asked again once the app connects. */
  protected async notNow(): Promise<void> {
    await this.push.decline();
    await this.finish();
  }

  protected async finish(): Promise<void> {
    await this.modalCtrl.dismiss(this.bearer, 'paired');
  }

  /** Paired: ask about notifications once on a phone that has not decided, otherwise be done. */
  private async onPaired(bearer: string): Promise<void> {
    this.bearer = bearer;
    let ask = Capacitor.isNativePlatform();
    if (ask) {
      try {
        ask = (await PushNotifications.checkPermissions()).receive === 'prompt';
      } catch {
        ask = false;
      }
    }
    if (ask) this.step.set('notify');
    else await this.finish();
  }

  /** Run a bearer-producing action, then go on to the notification page or dismiss with the bearer. */
  private async run(action: () => Promise<string>, failure: string): Promise<void> {
    let bearer: string | null = null;
    await this.guard(async () => {
      bearer = await action();
    }, failure);
    if (bearer) await this.onPaired(bearer);
  }

  /**
   * Every failure becomes a sentence that says what to do. A fetch that never got an answer is the
   * phone not reaching the server, which no daemon text can explain, so it is named as that.
   */
  private async guard(fn: () => Promise<void>, failure: string): Promise<void> {
    this.busy.set(true);
    this.error.set(null);
    try {
      await fn();
    } catch (e) {
      this.code.set('');
      this.joinCode.set('');
      this.error.set(this.sentence(e, failure));
    } finally {
      this.busy.set(false);
    }
  }

  private sentence(e: unknown, failure: string): string {
    if (e instanceof TypeError || (e instanceof DOMException && e.name === 'AbortError')) {
      return `Could not reach ${this.serverName}. Is this phone on the same Wi-Fi?`;
    }
    const said = e instanceof Error ? e.message.trim() : '';
    // The daemon's own words help when it says why (too many tries); a bare status code does not.
    return said && !/^HTTP \d+$/.test(said) ? `${failure} The server said: ${said}` : failure;
  }
}
