import { Injectable, signal } from '@angular/core';
import { Capacitor } from '@capacitor/core';
import { PushNotifications } from '@capacitor/push-notifications';

/** What the phone says about showing a notification: granted, refused, not asked yet, or no push here. */
export type PushStatus = 'unknown' | 'granted' | 'denied' | 'prompt' | 'unavailable';

/**
 * The operating system's permission to wake this phone with a push. The daemon holds no setting for
 * which kinds reach a device, so this is the whole of "Notifications": the permission, and the word
 * of the settings page about what a push carries. A browser has no push registration in this app.
 */
@Injectable({ providedIn: 'root' })
export class PushPermission {
  private readonly _status = signal<PushStatus>('unknown');
  readonly status = this._status.asReadonly();

  async refresh(): Promise<void> {
    if (!Capacitor.isNativePlatform()) {
      this._status.set('unavailable');
      return;
    }
    try {
      const p = await PushNotifications.checkPermissions();
      this._status.set(p.receive === 'granted' ? 'granted' : p.receive === 'denied' ? 'denied' : 'prompt');
    } catch {
      this._status.set('unavailable');
    }
  }

  /** Ask the system. Once refused the system will not ask again; the page then points to its settings. */
  async request(): Promise<void> {
    if (!Capacitor.isNativePlatform()) return;
    try {
      const p = await PushNotifications.requestPermissions();
      if (p.receive === 'granted') await PushNotifications.register();
    } finally {
      await this.refresh();
    }
  }
}
