import { describe, expect, it, vi } from 'vitest';
import type { AlertController } from '@ionic/angular/standalone';
import { confirmDestructive } from './confirm';

function alerts(role: string | undefined) {
  const created: unknown[] = [];
  const ctrl = {
    create: vi.fn(async (opts: unknown) => {
      created.push(opts);
      return { present: vi.fn(async () => undefined), onDidDismiss: vi.fn(async () => ({ role })) };
    }),
  };
  return { ctrl: ctrl as unknown as AlertController, created };
}

describe('confirmDestructive', () => {
  it('asks with a quiet key first and the destructive key last, in the app overlay style', async () => {
    const { ctrl, created } = alerts('cancel');
    await confirmDestructive(ctrl, { header: 'Remove github?', message: 'It goes.', confirm: 'Remove' });
    expect(created[0]).toMatchObject({
      header: 'Remove github?',
      message: 'It goes.',
      cssClass: 'n-overlay',
      buttons: [
        { text: 'Cancel', role: 'cancel' },
        { text: 'Remove', role: 'destructive' },
      ],
    });
  });

  it('is true only when the destructive key was pressed', async () => {
    expect(await confirmDestructive(alerts('destructive').ctrl, { header: 'h', message: 'm', confirm: 'Delete' })).toBe(
      true,
    );
    expect(await confirmDestructive(alerts('cancel').ctrl, { header: 'h', message: 'm', confirm: 'Delete' })).toBe(
      false,
    );
    expect(await confirmDestructive(alerts('backdrop').ctrl, { header: 'h', message: 'm', confirm: 'Delete' })).toBe(
      false,
    );
    expect(await confirmDestructive(alerts(undefined).ctrl, { header: 'h', message: 'm', confirm: 'Delete' })).toBe(
      false,
    );
  });
});
