import { Injectable, InjectionToken, effect, inject } from '@angular/core';
import { Capacitor } from '@capacitor/core';
import { Preferences } from '@capacitor/preferences';
import { PushNotifications } from '@capacitor/push-notifications';
import { AuthService } from './auth.service';
import { ConnectionService } from './connection.service';
import { NotificationService } from './notification.service';
import { WorkspaceService } from './workspace.service';
import { isDemoUrl } from '../demo/is-demo';
import { Navigator } from '../navigation/navigator';

/**
 * The native push plugin, as a token so a test hands its own. `vi.mock` of the package is not
 * reliable under the Angular test runner (a worker that loaded the real module first keeps it), and
 * the real one throws "not implemented on web".
 */
export const PUSH_PLUGIN = new InjectionToken<typeof PushNotifications>('PUSH_PLUGIN', {
  providedIn: 'root',
  factory: () => PushNotifications,
});

/** Set once the owner said "Not now" to notifications: the app does not ask the system again. */
export const PUSH_DECLINED_KEY = 'nocturn.push.declined';

/** The inbox route's word for "the question that woke the phone", when the push does not name one. */
export const NEWEST_WAITING = 'waiting';

/** What a push carries for the app (`internal/devicepush`): its kind, and where it came from. */
export interface PushData {
  type?: string;
  ws?: string;
  chatId?: string;
  /** The work item it is about: one whose time came, a draft to review. */
  itemId?: string;
  /** The approval it is about, once the daemon sends it; until then the newest waiting one. */
  approvalId?: string;
  id?: string;
}

/** Where a tapped push lands: an approval on its sheet (`/app/inbox/:id`, its text shown while the
    socket comes up), anything else in the chat it came from. Null for a push with nowhere to go. */
export function landing(
  data: PushData,
  body?: string,
):
  | { kind: 'approval'; path: string[]; text?: string }
  | { kind: 'open'; ws: string; chatId?: string; itemId?: string }
  | null {
  if (data.type === 'approval') {
    return { kind: 'approval', path: ['/app/inbox', data.approvalId || data.id || NEWEST_WAITING], text: body };
  }
  if ((data.type === 'remind' || data.type === 'work' || data.type === 'notify') && data.ws) {
    return { kind: 'open', ws: data.ws, chatId: data.chatId, ...(data.itemId ? { itemId: data.itemId } : {}) };
  }
  return null;
}

/**
 * PushService registers this device's native push token (APNs on iOS, FCM on Android) with the
 * daemon so it can be woken while backgrounded. A push is only a WAKE and carries no authority — no
 * approval token ever rides it. Native platforms only (the browser has no token).
 *
 * **Asking.** The pairing flow asks for the permission with its reason on screen. A "Not now" there
 * is stored (`decline()`), and this service never asks the system again after it: Settings is where
 * notifications are turned on later. Otherwise, once connected, a phone that has not decided is asked
 * once; a granted permission registers, and the OS answers with a token on `registration`, which is
 * POSTed to `/register` (bearer-authed) via AuthService.
 *
 * **A tap** is routed by the push's `type`. An approval opens `/app/inbox/:id`, which shows the
 * question's text while the socket comes up and then the sheet; the listener is added at start-up,
 * so a tap that launched the app (a cold start) lands there too. A work item's notice opens the item,
 * a notice the chat it came from, as the in-app toast does.
 */
@Injectable({ providedIn: 'root' })
export class PushService {
  private readonly auth = inject(AuthService);
  private readonly conn = inject(ConnectionService);
  private readonly notifications = inject(NotificationService);
  private readonly workspaces = inject(WorkspaceService);
  private readonly navigator = inject(Navigator);
  private readonly push = inject(PUSH_PLUGIN);
  private started = false;

  constructor() {
    if (!Capacitor.isNativePlatform()) return;

    void this.push.addListener('registration', (t) => {
      const url = this.conn.currentUrl();
      if (url) void this.auth.registerPush(url, t.value);
    });

    void this.push.addListener('pushNotificationActionPerformed', (a) => {
      void this.open((a.notification.data ?? {}) as PushData, a.notification.body);
    });

    // Register once per session, the first time we're connected (a bearer exists by then).
    effect(() => {
      if (this.conn.connected()) void this.ensure();
    });
  }

  /** The owner said "Not now": remember it, so the system is not asked again behind their back. */
  async decline(): Promise<void> {
    await Preferences.set({ key: PUSH_DECLINED_KEY, value: '1' });
  }

  async declined(): Promise<boolean> {
    const { value } = await Preferences.get({ key: PUSH_DECLINED_KEY });
    return value === '1';
  }

  /** Follow a tapped push. */
  async open(data: PushData, body?: string): Promise<void> {
    const to = landing(data, body);
    if (!to) return;
    if (to.kind === 'open') {
      await this.notifications.openTarget(to.ws, to.chatId, to.itemId);
      return;
    }
    if (data.ws && data.ws !== this.workspaces.active()) await this.workspaces.setActive(data.ws);
    await this.navigator.open(to.path, { queryParams: to.text ? { q: to.text } : {} });
  }

  private async ensure(): Promise<void> {
    if (this.started) return;
    // No daemon means nothing can ever wake this device, so asking for the permission would be a
    // prompt with no payoff — and in the demo it would be the first thing a reviewer sees.
    if (isDemoUrl(this.conn.currentUrl())) return;
    this.started = true;
    try {
      let perm = await this.push.checkPermissions();
      if (perm.receive === 'prompt' || perm.receive === 'prompt-with-rationale') {
        if (await this.declined()) return;
        perm = await this.push.requestPermissions();
      }
      if (perm.receive === 'granted') await this.push.register();
    } catch {
      // No push on this device: the app works without, and Settings says so.
    }
  }
}
