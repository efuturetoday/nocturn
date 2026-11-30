import { Capacitor } from '@capacitor/core';
import { Haptics, ImpactStyle, NotificationType } from '@capacitor/haptics';

/** What the hand feels as a voice note is recorded: a tap when it starts, a firmer one when it locks,
    a warning when it is thrown away. Only on a phone; a browser has nothing to buzz. */
export function haptic(kind: 'start' | 'lock' | 'cancel'): void {
  if (!Capacitor.isNativePlatform()) return;
  const felt =
    kind === 'cancel'
      ? Haptics.notification({ type: NotificationType.Warning })
      : Haptics.impact({ style: kind === 'lock' ? ImpactStyle.Medium : ImpactStyle.Light });
  void felt.catch(() => undefined);
}
