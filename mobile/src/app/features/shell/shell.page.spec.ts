import { NavigationEnd, NavigationStart, type Event as RouterEvent } from '@angular/router';
import { Subject } from 'rxjs';
import { describe, expect, it, vi } from 'vitest';
import { closeDrawerOnNavigation } from './shell.page';

describe('closeDrawerOnNavigation', () => {
  const start = () => new NavigationStart(1, '/app/settings/workspaces');

  it('closes an open drawer and the sheet when a navigation starts', async () => {
    const events = new Subject<RouterEvent>();
    const menu = { isOpen: vi.fn().mockResolvedValue(true), close: vi.fn().mockResolvedValue(true) };
    const sheet = vi.fn();
    closeDrawerOnNavigation(events, menu, sheet).subscribe();
    events.next(start());
    await Promise.resolve();
    await Promise.resolve();
    expect(sheet).toHaveBeenCalledTimes(1);
    expect(menu.close).toHaveBeenCalledWith('main');
  });

  it('leaves a closed drawer alone and ignores other router events', async () => {
    const events = new Subject<RouterEvent>();
    const menu = { isOpen: vi.fn().mockResolvedValue(false), close: vi.fn() };
    const sheet = vi.fn();
    closeDrawerOnNavigation(events, menu, sheet).subscribe();
    events.next(new NavigationEnd(1, '/a', '/a'));
    events.next(start());
    await Promise.resolve();
    await Promise.resolve();
    expect(menu.close).not.toHaveBeenCalled();
    expect(sheet).toHaveBeenCalledTimes(1);
  });
});
