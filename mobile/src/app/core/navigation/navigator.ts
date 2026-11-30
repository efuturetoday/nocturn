import { Injectable, inject } from '@angular/core';
import { NavController, type AnimationBuilder } from '@ionic/angular/standalone';

type Commands = string | unknown[];

export interface OpenOptions {
  queryParams?: Record<string, string>;
  /** Replace the page on top instead of adding one (an item that turns into another). */
  replaceUrl?: boolean;
  /** A transition of its own (the start page's camera move into a chat). */
  animation?: AnimationBuilder;
}

/**
 * How the app moves between pages. There are two ways, and every navigation inside /app takes one:
 *
 * - `open`: a page on top of the current stack. Back (the header's key or the edge swipe) returns to
 *   where it was opened from. Opening a chat, an item, a run, a node or an approval from any page, a
 *   notification or a push, all open: a chat opened from the Inbox goes back to the Inbox.
 * - `root`: a new stack. Only the drawer does this, for its destinations and its chats, and the
 *   page it opens has the menu where a pushed page has Back.
 *
 * `n-page-header` shows Back whenever there is a page beneath on the stack, so a page never has to
 * know where it was opened from. Spec: navigator.spec.ts.
 */
@Injectable({ providedIn: 'root' })
export class Navigator {
  private readonly nav = inject(NavController);

  /** A page on top of the current stack; Back returns here. */
  open(commands: Commands, options: OpenOptions = {}): Promise<boolean> {
    leaveFocus();
    return this.nav.navigateForward(commands, options);
  }

  /** A new stack, starting at a section: the drawer's way, and only the drawer's. */
  root(commands: Commands, options: Pick<OpenOptions, 'queryParams'> = {}): Promise<boolean> {
    leaveFocus();
    return this.nav.navigateRoot(commands, options);
  }
}

/**
 * The page being left is hidden from assistive technology (Ionic sets `aria-hidden` on it), so the
 * focus must not stay on what was tapped there: the browser refuses to hide a focused element and
 * says so in the console. The page that comes takes the focus from here.
 */
function leaveFocus(): void {
  const el = typeof document === 'undefined' ? null : document.activeElement;
  if (el instanceof HTMLElement && el !== document.body) el.blur();
}
