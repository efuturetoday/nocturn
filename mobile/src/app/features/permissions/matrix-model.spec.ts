import { afterEach, describe, expect, it } from 'vitest';
import { holderGroup } from '../../core/holders/holder-kinds';
import type { PermissionCell } from '../../core/protocol/nocturn-protocol';
import {
  MAX_PINS,
  type MemberCell,
  groupSummary,
  loadPins,
  matrixLayout,
  pinKey,
  savePins,
  togglePin,
} from './matrix-model';
import { type HolderView, holderView, lookOf } from './permission-model';

const T0 = Date.UTC(2026, 7, 7, 9, 0, 0);

const H = (id: string, kind: string): HolderView => holderView({ id, kind: kind as never });

const HOLDERS = [
  H('chat', 'chat'),
  H('voice', 'voice'),
  H('agent:backup', 'agent'),
  H('agent:inbox-triage', 'agent'),
  H('agent:morning-briefing', 'agent'),
  H('widget:fuel-prices/cheapest', 'widget'),
  H('watch:parcel', 'watch'),
  H('remote:dv-remote', 'remote'),
  H('ext:weather', 'ext'),
];

function member(
  h: HolderView,
  cell: PermissionCell['cell'],
  origin: PermissionCell['origin'],
  beyond = false,
): MemberCell {
  const c: PermissionCell = { holder: h.id, cell, origin, where: '', ...(beyond ? { beyond } : {}) };
  return { holder: h, cell: c, look: lookOf(c, false, T0) };
}

describe('the matrix layout', () => {
  it('folds every holder but Chat and Voice into one column per group', () => {
    const l = matrixLayout(HOLDERS, null, []);
    expect(l.fixed.map((h) => h.id)).toEqual(['chat', 'voice']);
    expect(l.before.map((g) => [g.group.label, g.holders.length])).toEqual([
      ['Agents', 3],
      ['Widgets & watches', 2],
      ['Devices', 1],
      ['Extensions', 1],
    ]);
    expect(l.open).toBeNull();
  });

  it('unfolds one group where it stands, the others staying folded on either side', () => {
    const l = matrixLayout(HOLDERS, 'standing', []);
    expect(l.before.map((g) => g.group.id)).toEqual(['agents']);
    expect(l.open?.holders.map((h) => h.id)).toEqual(['widget:fuel-prices/cheapest', 'watch:parcel']);
    expect(l.after.map((g) => g.group.id)).toEqual(['devices', 'extensions']);
  });

  it('puts compared holders beside Chat and Voice, and not twice', () => {
    const l = matrixLayout(HOLDERS, 'agents', ['agent:backup', 'ext:weather', 'agent:gone']);
    expect(l.fixed.map((h) => h.id)).toEqual(['chat', 'voice', 'agent:backup', 'ext:weather']);
    expect(l.open?.holders.map((h) => h.id)).toEqual(['agent:inbox-triage', 'agent:morning-briefing']);
  });

  it('compares at most three', () => {
    let pins: string[] = [];
    for (const id of ['a', 'b', 'c', 'd']) pins = togglePin(pins, id);
    expect(pins).toEqual(['a', 'b', 'c']);
    expect(pins).toHaveLength(MAX_PINS);
    expect(togglePin(pins, 'b')).toEqual(['a', 'c']);
  });
});

describe('a group’s cell', () => {
  const agents = holderGroup('agents');
  const [, , backup, triage, briefing] = HOLDERS;

  it('shows the strongest state and how many hold it, and says every count', () => {
    const s = groupSummary(agents, [
      member(backup, 'allow', 'set'),
      member(triage, 'ask', 'set'),
      member(briefing, 'allow', 'set'),
    ]);
    expect(s.look).toMatchObject({ state: 'allow', word: 'allow', detail: '· 2', variant: 'set' });
    expect(s.label).toBe('Agents: 2 allow, 1 ask');
    expect(s.active.map((m) => m.holder.id)).toEqual(['agent:backup', 'agent:morning-briefing', 'agent:inbox-triage']);
  });

  it('is OFF, hollow and without a count when every one is off', () => {
    const s = groupSummary(agents, [member(backup, 'off', 'none'), member(triage, 'off', 'default')]);
    expect(s.look).toEqual({ state: 'off', word: 'off', variant: 'default' });
    expect(s.label).toBe('Agents: all 2 off');
    expect(s.active).toEqual([]);
  });

  it('leaves out who cannot reach the place, and is empty when nobody can', () => {
    const ext = holderGroup('extensions');
    const weather = HOLDERS[8];
    const s = groupSummary(ext, [member(weather, 'off', 'none', true)]);
    expect(s.state).toBeNull();
    expect(s.label).toBe('Extensions: none can reach this place');
    const t = groupSummary(agents, [member(backup, 'ask', 'set'), member(triage, 'allow', 'set', true)]);
    expect(t.label).toBe('Agents: 1 ask');
  });
});

describe('the pins', () => {
  afterEach(() => localStorage.removeItem(pinKey('main')));

  it('are kept per workspace on this device', () => {
    savePins('main', ['agent:backup']);
    expect(loadPins('main')).toEqual(['agent:backup']);
    expect(loadPins('other')).toEqual([]);
  });

  it('read as none when what is kept is not a list', () => {
    localStorage.setItem(pinKey('main'), '{"x":1}');
    expect(loadPins('main')).toEqual([]);
    localStorage.setItem(pinKey('main'), 'not json');
    expect(loadPins('main')).toEqual([]);
  });
});
