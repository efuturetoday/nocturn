import type { AlertController } from '@ionic/angular/standalone';

/** A yes/no question before something that cannot be taken back. */
export interface Confirmation {
  /** The question: "Remove github?". */
  header: string;
  /** What happens, in a sentence or two. */
  message: string;
  /** The destructive key's word: "Remove", "Delete", "Forget". */
  confirm: string;
  /** The quiet key's word; "Cancel" by default. */
  cancel?: string;
}

/**
 * The one confirmation of the app: an `ion-alert` (styled in 4-ionic-parts.css as a square surface
 * with two keys side by side, the quiet one first and the destructive one in danger), opened for a
 * destructive action and resolved true only when its key was pressed. A tap outside, the back
 * gesture and the quiet key all resolve false.
 *
 *     if (await confirmDestructive(this.alerts, { header, message, confirm: 'Remove' })) remove();
 */
export async function confirmDestructive(alerts: AlertController, c: Confirmation): Promise<boolean> {
  const alert = await alerts.create({
    header: c.header,
    message: c.message,
    cssClass: 'n-overlay',
    buttons: [
      { text: c.cancel ?? 'Cancel', role: 'cancel' },
      { text: c.confirm, role: 'destructive' },
    ],
  });
  await alert.present();
  const { role } = await alert.onDidDismiss();
  return role === 'destructive';
}
