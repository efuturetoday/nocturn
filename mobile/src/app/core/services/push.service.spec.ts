import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Capacitor } from '@capacitor/core';
import { Preferences } from '@capacitor/preferences';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AuthService } from './auth.service';
import { ConnectionService } from './connection.service';
import { NotificationService } from './notification.service';
import { NEWEST_WAITING, PUSH_DECLINED_KEY, PUSH_PLUGIN, PushService, landing } from './push.service';
import { WorkspaceService } from './workspace.service';
import { Navigator } from '../navigation/navigator';

// The plugin is a native bridge; on the test's "phone" it is these four calls, handed in by token.
const PushNotifications = {
  addListener: vi.fn(async () => ({ remove: async () => undefined })),
  checkPermissions: vi.fn(async () => ({ receive: 'prompt' })),
  requestPermissions: vi.fn(async () => ({ receive: 'granted' })),
  register: vi.fn(async () => undefined),
};

describe('where a tapped push lands', () => {
  it('an approval on its sheet, by its id, with the push text to show meanwhile', () => {
    expect(landing({ type: 'approval', approvalId: 'a2' }, 'backup wants to write')).toEqual({
      kind: 'approval',
      path: ['/app/inbox', 'a2'],
      text: 'backup wants to write',
    });
  });

  it('an approval push that names none: the newest waiting question', () => {
    expect(landing({ type: 'approval' })).toMatchObject({ path: ['/app/inbox', NEWEST_WAITING] });
  });

  it('a reminder or a notice in the chat it came from, nowhere without a workspace', () => {
    expect(landing({ type: 'remind', ws: 'main', chatId: 'c1' })).toEqual({ kind: 'open', ws: 'main', chatId: 'c1' });
    expect(landing({ type: 'remind', ws: 'main', itemId: 'w-1' })).toEqual({ kind: 'open', ws: 'main', itemId: 'w-1' });
    expect(landing({ type: 'work', ws: 'main', itemId: 'w-2', chatId: 'r1' })).toEqual({
      kind: 'open',
      ws: 'main',
      chatId: 'r1',
      itemId: 'w-2',
    });
    expect(landing({ type: 'notify' })).toBeNull();
    expect(landing({})).toBeNull();
  });
});

describe('asking for notifications', () => {
  const connected = signal(false);
  const open = vi.fn(async () => true);

  beforeEach(async () => {
    await Preferences.remove({ key: PUSH_DECLINED_KEY });
    connected.set(false);
    vi.spyOn(Capacitor, 'isNativePlatform').mockReturnValue(true);
    for (const fn of Object.values(PushNotifications)) fn.mockClear();
    TestBed.configureTestingModule({
      providers: [
        { provide: ConnectionService, useValue: { connected, currentUrl: signal('ws://homelab:8765/ws') } },
        { provide: AuthService, useValue: { registerPush: vi.fn() } },
        { provide: NotificationService, useValue: { openTarget: vi.fn() } },
        { provide: WorkspaceService, useValue: { active: signal('main'), setActive: vi.fn() } },
        { provide: Navigator, useValue: { open } },
        { provide: PUSH_PLUGIN, useValue: PushNotifications },
      ],
    });
  });
  afterEach(() => vi.restoreAllMocks());

  async function connect(): Promise<void> {
    TestBed.inject(PushService);
    connected.set(true);
    TestBed.tick();
    await vi.waitFor(() => expect(PushNotifications.checkPermissions).toHaveBeenCalled());
    await new Promise((r) => setTimeout(r, 0));
  }

  it('asks a phone that has not decided, once connected, and registers', async () => {
    await connect();
    expect(PushNotifications.requestPermissions).toHaveBeenCalledTimes(1);
    await vi.waitFor(() => expect(PushNotifications.register).toHaveBeenCalled());
  });

  it('never asks again after a stored "Not now"', async () => {
    await TestBed.runInInjectionContext(() => new PushService()).decline();
    await connect();
    expect(PushNotifications.requestPermissions).not.toHaveBeenCalled();
    expect(PushNotifications.register).not.toHaveBeenCalled();
  });

  it('a tap on an approval push opens its sheet', async () => {
    const push = TestBed.inject(PushService);
    await push.open({ type: 'approval', approvalId: 'a2' }, 'backup wants to write');
    expect(open).toHaveBeenCalledWith(['/app/inbox', 'a2'], { queryParams: { q: 'backup wants to write' } });
  });
});
