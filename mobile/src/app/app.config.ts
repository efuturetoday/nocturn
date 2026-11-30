import { ApplicationConfig, provideBrowserGlobalErrorListeners, provideAppInitializer, inject } from '@angular/core';
import {
  provideRouter,
  withComponentInputBinding,
  withHashLocation,
  withPreloading,
  PreloadAllModules,
} from '@angular/router';
import { provideIonicAngular } from '@ionic/angular/standalone';
import { provideLucideConfig } from '@lucide/angular';
import { Capacitor } from '@capacitor/core';
import { StatusBar } from '@capacitor/status-bar';

import { routes } from './app.routes';
import { pageTransition } from './shared/page-transition';
import { ToastService } from './core/services/toast.service';
import { KeyboardService } from './core/services/keyboard.service';
import { PresenceService } from './core/services/presence.service';
import { PushService } from './core/services/push.service';
import { NotificationService } from './core/services/notification.service';
import { ThemeService } from './core/theme/theme.service';
import { DEMO_SITE } from './core/demo/demo-site';

export const appConfig: ApplicationConfig = {
  providers: [
    provideBrowserGlobalErrorListeners(),
    // withComponentInputBinding: route params/query/data bind straight to component input()s.
    // Preloading matters for the FEEL, not just the speed: the hero → chat hand-off plays a custom
    // transition, and a lazy chunk fetched at the moment of navigation delays its first frame by a
    // few hundred ms. The screen sits still, then moves — which reads as a broken animation rather
    // than as a slow one. Fetching the routes in idle time after the first paint removes the stall.
    //
    // The demo site (demo-site.ts) routes by hash: GitHub Pages serves a file per path and has no
    // fallback to index.html below /nocturn/demo/, so /nocturn/demo/app/inbox would be a 404 on
    // reload or as a link. /nocturn/demo/#/app/inbox is always index.html. Everywhere else, paths.
    provideRouter(
      routes,
      withComponentInputBinding(),
      withPreloading(PreloadAllModules),
      ...(DEMO_SITE ? [withHashLocation()] : []),
    ),
    // scrollPadding OFF. With `resize: none` Ionic switches on a fallback that pads the focused
    // ion-content by its ESTIMATED keyboard height — a 290px default, not the real one — and clears
    // it on a 120ms timeout after focusout (@ionic/core utils/input-shims/hacks/scroll-padding.js).
    // On the hero that padding shrinks the content box and shoves the centred lockup upward: a
    // layout jump nobody wrote, on a page whose whole requirement is that the keyboard just overlays
    // it. scrollAssist stays ON — that is the separate hack stopping WebKit from relocating the
    // focused input and dragging the page with it.
    //
    // Mode md on BOTH platforms (a-spec.md, layer 3): md's base is flat and square, with an underline
    // segment indicator and no translucency, so the theme bridge stays short and there is one
    // rendering to test. The iOS feel worth keeping is configured in rather than inherited: the
    // edge swipe back and the push transition.
    provideIonicAngular({
      scrollPadding: false,
      mode: 'md',
      swipeBackEnabled: true,
      navAnimation: pageTransition,
    }),
    // Icons are drawn at a 1.5px stroke (square caps: styles.scss). Set once here so no icon has to
    // carry the value at its call site.
    provideLucideConfig({ strokeWidth: 1.5 }),
    // Eagerly construct the always-on listeners at startup (their constructors wire the effects:
    // error toasts, keyboard-follow, the inbox and push) + native chrome setup.
    provideAppInitializer(() => {
      // The stored appearance, before the first route renders. System is already right without it.
      void inject(ThemeService).restore();
      inject(ToastService);
      inject(KeyboardService);
      inject(PresenceService);
      // Explicit, not left to PushService's transitive injection: the in-app delivery of a fired
      // reminder must work on every platform, including where there is no push at all.
      inject(NotificationService);
      inject(PushService); // registers the APNs token once connected (native only)
      if (Capacitor.isNativePlatform()) {
        // Immersive: webview draws under the status bar (Ionic headers still offset via safe-area).
        // Its icon colour follows the theme (ThemeService).
        void StatusBar.setOverlaysWebView({ overlay: true });
      }
    }),
  ],
};
