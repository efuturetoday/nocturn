import { describe, expect, it } from 'vitest';
import type { Widget } from '../../core/protocol/nocturn-protocol';
import { nameFor, widgetCell, widgetState } from './widget-block';

const W = { name: 'x', title: 'X', kind: 'widget', status: 'ok', spec: {} } as Widget;

describe('a widget as a cell of the front panel', () => {
  it('draws its model as a block of its view’s kind, its body the model as JSON', () => {
    const c = widgetCell({ ...W, view: 'stat', model: { value: 1.7 }, controls: [{ kind: 'drill', model: {} }] });

    expect(c.block).toEqual({ kind: 'stat', title: 'X', body: '{"value":1.7}' });
    expect(c.live).toMatchObject({ title: 'X', waiting: false, stale: false });
    expect(c.live.controls).toHaveLength(1);
  });

  it('draws a chart view as the chart block its model carries, under the widget’s own title', () => {
    const block = { kind: 'chart', title: 'Next 24 hours', body: '{"mark":"line"}' };
    const c = widgetCell({ ...W, title: 'Temperature', view: 'chart', model: { block } });

    expect(c.block).toEqual(block);
    expect(c.live.title).toBe('Temperature');
  });

  it('has an empty body before its first run', () => {
    expect(widgetCell({ ...W, view: 'list' }).block.body).toBe('');
  });

  it('waits while its request does, and is stale once a run failed', () => {
    expect(widgetCell({ ...W, status: 'pending' }).live).toMatchObject({ waiting: true, stale: false });
    expect(widgetCell({ ...W, status: 'error' }).live).toMatchObject({ waiting: false, stale: true });
  });
});

describe('widget words', () => {
  it('says a failure with an LED and one line', () => {
    const w = { ...W, status: 'error', error: 'timeout\nstack…' } as Widget;

    expect(widgetState(w)).toMatchObject({ state: 'danger', word: 'failed', line: 'timeout' });
    expect(widgetState({ ...w, status: 'paused' })).toMatchObject({ state: 'off', hollow: true });
  });

  it('makes a name of a title that no other widget has', () => {
    expect(nameFor('Wetter Zürich', [])).toBe('wetter-zurich');
    expect(nameFor('Weather', ['weather', 'weather-2'])).toBe('weather-3');
  });
});
