import { describe, expect, it } from 'vitest';
import { cronWords, nextWords } from '../../../features/automations/automations.model';
import { demoAgents } from './automations';

describe('the demo agents', () => {
  // The agent page read "Daily at 07:00" over "next tomorrow 03:59": the demo put the next run eight
  // hours after whenever it was opened instead of at the schedule's next 07:00.
  it('fire next when their schedule says, and last ran when it said', () => {
    for (const [h, m] of [
      [6, 59],
      [7, 0],
      [7, 1],
      [12, 0],
      [19, 59],
      [23, 59],
    ]) {
      const now = new Date(2026, 10, 29, h, m).getTime();
      const a = demoAgents(now).find((x) => x.when)!;
      const next = new Date(a.next!);
      expect(next.getTime()).toBeGreaterThan(now);
      expect(next.getTime() - now).toBeLessThanOrEqual(24 * 3_600_000);
      expect([next.getHours(), next.getMinutes()]).toEqual([7, 0]);
      expect(cronWords(a.when, a.next)).toBe('Daily at 07:00');
      expect(nextWords(a, now)).toMatch(/^next (today|tomorrow) 07:00$/);
      expect(Date.parse(a.last!.at)).toBeLessThanOrEqual(now);
      expect(next.getTime() - Date.parse(a.last!.at)).toBeLessThanOrEqual(24 * 3_600_000);
    }
  });
});
