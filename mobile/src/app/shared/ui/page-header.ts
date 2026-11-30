import {
  booleanAttribute,
  ChangeDetectionStrategy,
  ChangeDetectorRef,
  Component,
  computed,
  ElementRef,
  inject,
  input,
  output,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import {
  IonButtons,
  IonHeader,
  IonMenuButton,
  IonRouterOutlet,
  IonToolbar,
  NavController,
} from '@ionic/angular/standalone';
import { LucideChevronDown, LucideChevronLeft, LucideMenu, LucideX } from '@lucide/angular';
import { NKey } from './key';
import { NLed } from './led';
import type { Signal } from './types';
import { NStatusStrip } from './status-strip';

/**
 * The page header: a 52px toolbar with a hairline below, one 44px icon button on the left, the title
 * in the head style over a cap sub-line in faint (workspace, model or kind), and at most two icon
 * keys on the right (`<button n-key tone="bare" end>`).
 *
 * - A page with a page beneath it on the stack has Back, whichever page it is: a chat opened from the
 *   Inbox goes back to the Inbox (core/navigation/navigator.ts). An edge swipe goes back as well
 *   (the router outlet's gesture).
 * - `back` is the parent's URL for a page that always has one: it shows Back even at the bottom of
 *   the stack (a deep link, a cold start) and goes there.
 * - Otherwise the page is the root of its stack (the drawer opened it) and has the menu button.
 * - A full-screen modal page has `close`, which emits `closed`.
 *
 * The status strip (offline, demo data) sits under the header row by itself on every `/app` page.
 *
 * `subAction` makes the sub-line tappable (with a small ▾), emitting `subTap`.
 *
 * `readout` puts a live readout after the sub-line, behind an LED in `led` (the start page's
 * connection: `STANDARD · MEDIUM ▾ · ■ DEMO · 4 MS`), so a page needs no strip of its own for it. It is a status (read out
 * when it changes) and gives way first when the line is too long: given as parts, the later parts
 * drop out whole (the round trip before the server's name); the sub-line after it keeps its width.
 *
 * `mono` sets an identifier title in Mono 600 15. `rule="false"` drops the hairline when tabs follow;
 * put tabs (or a strip of its own) in the default content and they stay fixed with the header.
 */
@Component({
  selector: 'n-page-header',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    IonHeader,
    IonToolbar,
    IonButtons,
    IonMenuButton,
    NKey,
    NLed,
    NStatusStrip,
    LucideMenu,
    LucideChevronLeft,
    LucideChevronDown,
    LucideX,
  ],
  template: `
    <ion-header>
      <ion-toolbar [class.no-rule]="!rule()">
        <ion-buttons slot="start">
          @if (close()) {
            <button n-key tone="bare" type="button" aria-label="Close" (click)="closed.emit()">
              <svg lucideX [size]="20" />
            </button>
          } @else if (backable()) {
            <button n-key tone="bare" type="button" aria-label="Back" (click)="goBack()">
              <svg lucideChevronLeft [size]="20" />
            </button>
          } @else {
            <ion-menu-button menu="main" aria-label="Menu"><svg lucideMenu [size]="20" /></ion-menu-button>
          }
        </ion-buttons>
        <div class="title">
          <h1 class="name" [class.mono]="mono()">{{ heading() }}</h1>
          @if (sub() || readoutParts().length) {
            <div class="subline" [class.read]="readoutParts().length > 0">
              @if (sub()) {
                @if (subAction()) {
                  <button type="button" class="sub action" [attr.aria-label]="subAction()" (click)="subTap.emit()">
                    <span class="text">{{ sub() }}</span><svg lucideChevronDown [size]="12" [strokeWidth]="2" aria-hidden="true" />
                  </button>
                } @else {
                  <div class="sub">{{ sub() }}</div>
                }
              }
              @if (readoutParts().length) {
                @if (sub()) {
                  <span class="sep" aria-hidden="true">·</span>
                }
                <n-led [state]="led()" [hollow]="ledHollow()" />
                <span class="readout" role="status">
                  @for (p of readoutParts(); track $index) {
                    <span class="part">{{ $index ? '· ' + p : p }}</span>
                  }
                </span>
              }
            </div>
          }
        </div>
        <ion-buttons slot="end"><ng-content select="[end]" /></ion-buttons>
      </ion-toolbar>
      <n-status-strip />
      <ng-content />
    </ion-header>
  `,
  styleUrl: './page-header.scss',
})
export class NPageHeader {
  readonly heading = input.required<string>();
  readonly sub = input<string>();
  readonly mono = input(false, { transform: booleanAttribute });
  /** The parent's URL: makes this a pushed page with a back button. */
  readonly back = input<string>();
  readonly close = input(false, { transform: booleanAttribute });
  readonly rule = input(true, { transform: booleanAttribute });
  /** Makes the sub-line a control that emits `subTap`; the value is what it does, for a screen reader
      ("Change the model"). A chat's sub-line names its model, and tapping it chooses another. */
  readonly subAction = input<string>();
  /** A live readout after the sub-line ("demo · 4 ms"), behind an LED. */
  readonly readout = input<string | readonly string[]>();
  readonly led = input<Signal | 'text' | 'faint'>('allow');
  readonly ledHollow = input(false, { transform: booleanAttribute });
  readonly closed = output<void>();
  readonly subTap = output<void>();

  protected readonly readoutParts = computed(() => {
    const r = this.readout();
    return (typeof r === 'string' ? [r] : (r ?? [])).filter(Boolean);
  });

  private readonly nav = inject(NavController);
  private readonly outlet = inject(IonRouterOutlet, { optional: true });
  private readonly host: HTMLElement = inject(ElementRef).nativeElement;
  /** Whether a page lies beneath this one on the stack, read when the page is put on it. */
  private beneath: boolean | undefined;

  constructor() {
    // The stack is read once each time this page enters (it keeps its place while it lives), after
    // Ionic has put it on the stack: a page coming back keeps what it showed, a page the drawer made
    // the root again reads it anew.
    const cdr = inject(ChangeDetectorRef);
    this.outlet?.stackWillChange.pipe(takeUntilDestroyed()).subscribe((e) => {
      if (!e.enteringView.element?.contains(this.host)) return;
      this.beneath = undefined;
      cdr.markForCheck();
    });
  }

  /** Back rather than the menu: a page beneath on the stack, or a parent the page names. */
  protected backable(): boolean {
    if (this.back() !== undefined) return true;
    this.beneath ??= this.outlet?.canGoBack() ?? false;
    return this.beneath;
  }

  protected goBack(): void {
    if (this.outlet?.canGoBack()) void this.nav.pop();
    else void this.nav.navigateBack(this.back() || '/app/chat');
  }
}
