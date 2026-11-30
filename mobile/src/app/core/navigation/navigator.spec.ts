import { Component, EventEmitter } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { IonRouterOutlet, NavController, provideIonicAngular } from '@ionic/angular/standalone';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { NPageHeader } from '../../shared/ui/page-header';
import { Navigator } from './navigator';

/**
 * The navigation rule: a page opened from another page (a chat from the Inbox, a run from
 * Automations, an item's full chat, a notification) goes on top of the current stack and Back
 * returns to where it came from; only the drawer starts a new stack. The header shows Back whenever
 * a page lies beneath, so no page has to know where it was opened from.
 */
describe('Navigator', () => {
  const nav = { navigateForward: vi.fn(async () => true), navigateRoot: vi.fn(async () => true) };

  beforeEach(() => {
    nav.navigateForward.mockClear();
    nav.navigateRoot.mockClear();
    TestBed.configureTestingModule({ providers: [{ provide: NavController, useValue: nav }] });
  });

  it('opens a page on top of the current stack', async () => {
    await TestBed.inject(Navigator).open(['/app/chat', 'c1']);
    expect(nav.navigateForward).toHaveBeenCalledWith(['/app/chat', 'c1'], {});
    expect(nav.navigateRoot).not.toHaveBeenCalled();
  });

  it('keeps what a page is opened with: its query, a replaced top, an animation of its own', async () => {
    const animation = vi.fn();
    await TestBed.inject(Navigator).open('/app/work/all', { queryParams: { tab: 'open' }, animation });
    expect(nav.navigateForward).toHaveBeenCalledWith('/app/work/all', { queryParams: { tab: 'open' }, animation });
  });

  it('starts a new stack only when asked to, as the drawer does', async () => {
    await TestBed.inject(Navigator).root('/app/inbox');
    expect(nav.navigateRoot).toHaveBeenCalledWith('/app/inbox', {});
    expect(nav.navigateForward).not.toHaveBeenCalled();
  });
});

@Component({ imports: [NPageHeader], template: `<n-page-header heading="Release notes" />` })
class ChatLike {}

describe('the header of a page that names no parent', () => {
  const nav = { pop: vi.fn(), navigateBack: vi.fn() };
  let beneath = false;
  const outlet = { canGoBack: () => beneath, stackWillChange: new EventEmitter<unknown>() };

  function render(): HTMLElement {
    TestBed.configureTestingModule({
      providers: [
        provideIonicAngular({ mode: 'md' }),
        provideRouter([]),
        { provide: NavController, useValue: nav },
        { provide: IonRouterOutlet, useValue: outlet },
      ],
    });
    const f = TestBed.createComponent(ChatLike);
    f.detectChanges();
    return f.nativeElement;
  }

  beforeEach(() => nav.pop.mockClear());

  it('has Back when it was opened on top of another page, and Back pops to that page', () => {
    beneath = true;
    const el = render();
    expect(el.querySelector('ion-menu-button')).toBeNull();
    (el.querySelector('button[aria-label=Back]') as HTMLButtonElement).click();
    expect(nav.pop).toHaveBeenCalled();
  });

  it('has the menu at the root of the stack, where the drawer put it', () => {
    beneath = false;
    const el = render();
    expect(el.querySelector('ion-menu-button')).not.toBeNull();
    expect(el.querySelector('button[aria-label=Back]')).toBeNull();
  });
});
