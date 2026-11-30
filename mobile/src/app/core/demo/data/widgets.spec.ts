import { describe, it, expect } from 'vitest';
import type { ClientCommand, ServerEvent, Widget } from '../../protocol/nocturn-protocol';
import { BLOCK_KINDS } from '../../../shared/blocks/registry';
import { BLOCK_CONTROLS } from '../../../shared/widgets';
import { DemoDaemon } from '../demo-daemon';

/** Run commands on a fresh daemon whose schedule drains in time order, and return what it said. */
function play(...cmds: ClientCommand[]): ServerEvent[] {
  const events: ServerEvent[] = [];
  const queue: { at: number; seq: number; fn: () => void }[] = [];
  let clock = 0;
  let order = 0;
  const daemon = new DemoDaemon({
    emit: (e) => events.push(e),
    schedule: (delayMs, fn) => queue.push({ at: clock + delayMs, seq: order++, fn }),
    now: () => Date.UTC(2026, 10, 30, 9, 0, 0) + clock,
  });
  for (const cmd of cmds) daemon.handle(cmd);
  while (queue.length) {
    queue.sort((a, b) => a.at - b.at || a.seq - b.seq);
    const next = queue.shift()!;
    clock = next.at;
    next.fn();
  }
  return events;
}

const WS = 'main';
const of = <T extends ServerEvent['type']>(events: ServerEvent[], type: T) =>
  events.filter((e): e is Extract<ServerEvent, { type: T }> => e.type === type);

function lastWidget(events: ServerEvent[], name: string): Widget | undefined {
  return of(events, 'widget.update')
    .filter((e) => e.name === name)
    .at(-1)?.widget;
}

describe('the demo’s widgets', () => {
  it('shows one widget of each plugin, every view and control one this app draws', () => {
    const [list] = of(play({ cmd: 'widget.list', ws: WS }), 'widget.list');
    const widgets = list.widgets.filter((w) => w.kind === 'widget');

    expect(widgets.map((w) => w.template)).toEqual([
      'fuel-prices/cheapest',
      'open-meteo/now',
      'db-departures/departures',
      'open-meteo/curve',
    ]);
    for (const w of widgets) {
      expect(BLOCK_KINDS[w.view!], w.view).toBeTruthy();
      expect(w.model, w.name).toBeTruthy();
      for (const c of w.controls ?? []) expect(BLOCK_CONTROLS[c.kind], c.kind).toBeTruthy();
    }
    expect(list.templates.map((t) => `${t.plugin}/${t.id}`)).toContain('open-meteo/curve');
    expect(list.templates.every((t) => t.params?.type === 'object')).toBe(true);
  });

  it('has a watch on the parcel whose request waits, accepted by the hash it was shown with', () => {
    const [list] = of(play({ cmd: 'widget.list', ws: WS }), 'widget.list');
    const watches = list.widgets.filter((w) => w.kind === 'watch');
    expect(watches.map((w) => [w.name, w.status, w.item])).toEqual([
      ['parcel', 'ok', 'w-parcel'],
      ['parcel-pickup', 'pending', 'w-parcel'],
    ]);

    const [shown] = of(play({ cmd: 'widget.request', ws: WS, name: 'parcel-pickup' }), 'widget.request');
    expect(shown.request).toMatchObject({ kind: 'watch', holder: 'watch:parcel-pickup', accepted: false });

    const stale = play({ cmd: 'widget.accept', ws: WS, name: 'parcel-pickup', hash: 'old' });
    expect(of(stale, 'error')).toHaveLength(1);
    const events = play({ cmd: 'widget.accept', ws: WS, name: 'parcel-pickup', hash: shown.request.hash });
    expect(lastWidget(events, 'parcel-pickup')?.status).toBe('ok');
    expect(of(events, 'widget.request')[0].request.accepted).toBe(true);
  });

  it('removes a watch that is rejected', () => {
    const events = play({ cmd: 'widget.delete', ws: WS, name: 'parcel-pickup' });
    expect(of(events, 'widget.update')).toEqual([expect.objectContaining({ name: 'parcel-pickup', removed: true })]);
  });

  it('turns the temperature from hours to days with its segment, and the chart is a chart block', () => {
    const events = play({ cmd: 'widget.control', ws: WS, name: 'temperature', index: 0, input: { value: 'days' } });
    const w = lastWidget(events, 'temperature')!;
    const block = (w.model as { block: { kind: string; body: string } }).block;

    expect(block.kind).toBe('chart');
    expect(JSON.parse(block.body).data.values.some((v: { kind: string }) => v.kind === 'max')).toBe(true);
    expect((w.controls![0].model as { selected: string }).selected).toBe('days');
  });

  it('refuses a value no option offers, as the engine does', () => {
    const events = play({ cmd: 'widget.control', ws: WS, name: 'temperature', index: 0, input: { value: 'weeks' } });

    expect(of(events, 'error')).toHaveLength(1);
    expect(of(events, 'widget.update')).toHaveLength(0);
  });

  it('answers a drill-in with its detail', () => {
    const events = play({ cmd: 'widget.control', ws: WS, name: 'trains-home', index: 1 });
    const [res] = of(events, 'widget.control');

    expect(res.result).toMatchObject({ kind: 'countdown' });
  });

  it('makes a widget from a template that waits for its request, and runs it once accepted by hash', () => {
    const create: ClientCommand = {
      cmd: 'widget.create',
      ws: WS,
      name: 'fuel-work',
      from: { plugin: 'fuel-prices', id: 'nearby', params: { place: 'work' } },
    };
    const made = play(create);
    const [req] = of(made, 'widget.request');

    expect(lastWidget(made, 'fuel-work')!.status).toBe('pending');
    expect(req.request.accepted).toBe(false);
    expect(req.request.tools.map((t) => t.tool)).toEqual(['fuel-prices_stations', 'http_read']);
    expect(req.request.tools[1].targets).toEqual(['creativecommons.tankerkoenig.de']);

    const stale = play(create, { cmd: 'widget.accept', ws: WS, name: 'fuel-work', hash: 'stale' });
    expect(of(stale, 'error').at(-1)!.text).toContain('changed');

    const ok = play(create, { cmd: 'widget.accept', ws: WS, name: 'fuel-work', hash: req.request.hash });
    expect(lastWidget(ok, 'fuel-work')!.status).toBe('ok');
    expect(lastWidget(ok, 'fuel-work')!.model).toBeTruthy();
  });

  it('saves the profile and offers its places in every picker', () => {
    const [p] = of(play({ cmd: 'profile.get', ws: WS }), 'profile');
    const events = play({
      cmd: 'profile.set',
      ws: WS,
      profile: { ...p.profile, places: [...p.profile.places, { name: 'gym', lat: 52.5, lon: 13.4 }] },
    });
    const picker = lastWidget(events, 'temperature-now')!.controls![0].model as { options: { value: string }[] };

    expect(picker.options.map((o) => o.value)).toEqual(['home', 'work', 'gym']);
  });

  it('stores a plugin’s settings and says a key is stored without ever sending it back', () => {
    const events = play({
      cmd: 'plugin.configure',
      ws: WS,
      plugin: 'fuel-prices',
      values: { radius: '10' },
      secrets: { apikey: 'not-a-real-key-1234' },
    });
    const [info] = of(events, 'plugin.settings');

    expect(info.settings.values).toEqual({ radius: '10' });
    expect(info.settings.credentials).toEqual([
      expect.objectContaining({ name: 'apikey', set: true, host: 'creativecommons.tankerkoenig.de' }),
    ]);
    expect(JSON.stringify(events)).not.toContain('not-a-real-key-1234');
  });

  it('keeps Home’s arrangement as the daemon does: each widget once, at a size its view allows', () => {
    const [list] = of(play({ cmd: 'widget.list', ws: WS }), 'widget.list');
    expect(list.home).toEqual([
      { name: 'fuel-home', size: 'small' },
      { name: 'temperature-now', size: 'small' },
      { name: 'trains-home', size: 'wide' },
      { name: 'temperature', size: 'wide' },
    ]);

    const events = play({
      cmd: 'widget.layout',
      ws: WS,
      home: [
        { name: 'temperature', size: 'tall' },
        { name: 'trains-home', size: 'tall' },
      ],
    });
    expect(
      of(events, 'widget.layout')
        .at(-1)
        ?.home.map((p) => `${p.name}:${p.size}`),
    ).toEqual(['temperature:tall', 'trains-home:tall', 'fuel-home:small', 'temperature-now:small']);

    for (const [home, says] of [
      [[{ name: 'ghost', size: 'small' }], 'no widget'],
      [[{ name: 'trains-home', size: 'small' }], 'not small'],
      [[{ name: 'fuel-home', size: 'tall' }], 'not tall'],
    ] as const) {
      const out = play({ cmd: 'widget.layout', ws: WS, home: [...home] });
      expect(of(out, 'widget.layout')).toEqual([]);
      expect(of(out, 'error')[0]?.text).toContain(says);
    }
  });

  it('takes a widget off Home when it is deleted, and tells every device', () => {
    const events = play({ cmd: 'widget.delete', ws: WS, name: 'trains-home' });
    expect(
      of(events, 'widget.layout')
        .at(-1)
        ?.home.map((p) => p.name),
    ).toEqual(['fuel-home', 'temperature-now', 'temperature']);
  });
});
