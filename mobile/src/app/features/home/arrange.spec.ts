import { describe, expect, it, vi } from 'vitest';
import type { Widget } from '../../core/protocol/nocturn-protocol';
import { Arrangement, placed, pinsOf, stepped } from './arrange';

const w = (name: string, view: string) =>
  ({ name, title: name, kind: 'widget', status: 'ok', view, spec: {} }) as Widget;
const names = (a: { name: string; size: string }[]) => a.map((p) => `${p.name}:${p.size}`);

describe('Home’s arrangement', () => {
  it('places the widgets in the daemon’s order, a new one after them at its default, a size the kind refuses at its default', () => {
    const cells = placed(
      [w('fuel', 'stat'), w('trains', 'list'), w('curve', 'chart'), w('new', 'list')],
      [
        { name: 'curve', size: 'tall' },
        { name: 'gone', size: 'small' },
        { name: 'trains', size: 'small' },
        { name: 'fuel', size: 'wide' },
      ],
    );
    expect(names(pinsOf(cells))).toEqual(['curve:tall', 'trains:wide', 'fuel:wide', 'new:wide']);
  });

  it('moves and resizes here, and Done sends the arrangement once', () => {
    const send = vi.fn();
    const a = new Arrangement(
      [
        { name: 'a', size: 'small' },
        { name: 'b', size: 'small' },
        { name: 'c', size: 'wide' },
      ],
      send,
    );
    a.move(2, 0);
    a.resize('c', 'tall');
    a.step('a', 1);
    expect(send).not.toHaveBeenCalled();
    expect(names(a.pins())).toEqual(['c:tall', 'b:small', 'a:small']);

    expect(a.done()).toBe(true);
    expect(a.done()).toBe(false);
    expect(send).toHaveBeenCalledTimes(1);
    expect(names(send.mock.calls[0][0])).toEqual(['c:tall', 'b:small', 'a:small']);
  });

  it('sends nothing when it ends where it started, a forgotten widget aside', () => {
    const send = vi.fn();
    const a = new Arrangement(
      [
        { name: 'a', size: 'small' },
        { name: 'b', size: 'wide' },
      ],
      send,
    );
    a.move(0, 1);
    a.move(1, 0);
    a.forget('b');
    expect(a.done()).toBe(false);
    expect(send).not.toHaveBeenCalled();
  });

  it('moves one widget a place from its menu, and not past either end', () => {
    const home = [
      { name: 'a', size: 'small' as const },
      { name: 'b', size: 'wide' as const },
    ];
    expect(names(stepped(home, 'b', -1)!)).toEqual(['b:wide', 'a:small']);
    expect(stepped(home, 'a', -1)).toBeNull();
    expect(stepped(home, 'b', 1)).toBeNull();
  });
});
