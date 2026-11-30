import { agentLamp, agentSub, cronWords, mayWords, zoneShift } from './automations.model';
import { dayKey, dueIn } from '../../shared/time/words';

describe('automations model', () => {
  it('words a cron line', () => {
    expect(cronWords('0 7 * * *')).toBe('Daily at 07:00');
    expect(cronWords('30 9 * * 1-5')).toBe('Weekdays at 09:30');
    expect(cronWords('0 2 * * 1')).toBe('Mondays at 02:00');
    expect(cronWords('*/15 * * * *')).toBe('Every 15 minutes');
    expect(cronWords('')).toBe('By hand only');
    expect(cronWords('0 7 1 * *')).toBe('0 7 1 * *');
  });

  it("says a cron line in the phone's clock when the server runs in another zone", () => {
    // The next firing of 0 7 * * * as a server writes it whose clock is an hour behind the phone's:
    // the same instant, written with the phone's offset less 60 minutes.
    const at = new Date(2026, 10, 30, 8, 0); // 08:00 on the phone
    const phone = -at.getTimezoneOffset();
    const iso = (offset: number): string => {
      const wall = new Date(at.getTime() + offset * 60_000);
      const sign = offset < 0 ? '-' : '+';
      const o = Math.abs(offset);
      const p = (v: number) => String(v).padStart(2, '0');
      return `${wall.toISOString().slice(0, 19)}${sign}${p(Math.floor(o / 60))}:${p(o % 60)}`;
    };
    const behind = iso(phone - 60);
    expect(zoneShift(behind)).toBe(60);
    expect(cronWords('0 7 * * *', behind)).toBe('Daily at 08:00');
    expect(cronWords('30 23 * * *', behind)).toBe('Daily at 00:30');
    // A weekday rule that the shift would carry into the next day keeps the server's clock.
    expect(cronWords('30 23 * * 1-5', behind)).toBe('Weekdays at 23:30 server time');
    expect(cronWords('30 9 * * 1-5', behind)).toBe('Weekdays at 10:30');
    // The same zone, or an instant without an offset, changes nothing.
    expect(zoneShift(iso(phone))).toBe(0);
    expect(cronWords('0 7 * * *', iso(phone))).toBe('Daily at 07:00');
    expect(cronWords('0 7 * * *', '2026-11-30T07:00:00')).toBe('Daily at 07:00');
    // Z is UTC.
    expect(zoneShift('2026-11-30T07:00:00Z')).toBe(-new Date('2026-11-30T07:00:00Z').getTimezoneOffset() || 0);
  });

  it('lights an agent by running, then by its last run', () => {
    expect(agentLamp({ name: 'a', asks: false }, false).word).toBe('IDLE');
    expect(agentLamp({ name: 'a', asks: false, last: { id: 'x', at: '' } }, false).word).toBe('OK');
    expect(agentLamp({ name: 'a', asks: false, last: { id: 'x', at: '', err: 'no' } }, false).word).toBe('FAILED');
    expect(agentLamp({ name: 'a', asks: false, running: true }, false).word).toBe('RUNNING');
    expect(agentLamp({ name: 'a', asks: false, running: true }, true).word).toBe('WAITING');
  });

  it('says how an agent stands', () => {
    expect(agentSub({ name: 'a', asks: false }, Date.now())).toBe('By hand only · never run');
    expect(mayWords({ name: 'a', asks: true, tools: ['x', 'y'], pending: ['z'] })).toBe('May do 2 things, asks for 1');
  });

  it('keys runs and reminders by time', () => {
    const now = new Date(2026, 5, 10, 12, 0).getTime();
    expect(dayKey(new Date(2026, 5, 10, 7, 2).toISOString(), now)).toBe('07:02');
    expect(dayKey(new Date(2026, 5, 9, 7, 2).toISOString(), now)).toBe('Yest');
    expect(dayKey(new Date(2026, 5, 7, 7, 2).toISOString(), now)).toBe('Sun');
    expect(dayKey(new Date(2026, 4, 28, 7, 2).toISOString(), now)).toBe('28/05');
    for (const k of ['07:02', 'Yest', 'Sun', '28/05']) expect(k.length).toBeLessThanOrEqual(5);
    expect(dueIn(new Date(now + 20 * 60_000).toISOString(), now)).toBe('in 20 min');
    expect(dueIn(new Date(now + 3 * 3_600_000).toISOString(), now)).toBe('in 3 h');
  });
});
