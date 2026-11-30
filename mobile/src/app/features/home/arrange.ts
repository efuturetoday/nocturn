import { signal, type Signal, type WritableSignal } from '@angular/core';
import type { Widget, WidgetPin, WidgetSize } from '../../core/protocol/nocturn-protocol';
import { sizeOf } from '../../shared/blocks/registry';

/** A widget where Home has it: the widget and the size it stands at. */
export interface Placed {
  widget: Widget;
  size: WidgetSize;
}

/** Home's widgets in the order `home` (the daemon's arrangement) names them, each at its size where
    its kind allows it. A widget no pin names yet (made a moment ago, its arrangement still on the
    way) follows at its kind's default; a pin whose widget is gone is skipped. */
export function placed(widgets: readonly Widget[], home: readonly WidgetPin[]): Placed[] {
  const byName = new Map(widgets.map((w) => [w.name, w]));
  const out: Placed[] = [];
  for (const p of home) {
    const w = byName.get(p.name);
    if (!w) continue;
    byName.delete(p.name);
    out.push({ widget: w, size: sizeOf(w.view ?? '', p.size) });
  }
  for (const w of byName.values()) out.push({ widget: w, size: sizeOf(w.view ?? '') });
  return out;
}

/** The arrangement `placed` shows, as the daemon takes it. */
export function pinsOf(cells: readonly Placed[]): WidgetPin[] {
  return cells.map((c) => ({ name: c.widget.name, size: c.size }));
}

function same(a: readonly WidgetPin[], b: readonly WidgetPin[]): boolean {
  return a.length === b.length && a.every((p, i) => p.name === b[i].name && p.size === b[i].size);
}

/**
 * Home being arranged: the widgets moved and resized here, on this device, until Done. Nothing is
 * sent while it lasts; `done` sends the arrangement once, and only when it differs from where it
 * started. A widget removed meanwhile is forgotten (`forget`); one made meanwhile elsewhere is not in
 * it, and the daemon keeps it after the ones sent.
 */
export class Arrangement {
  private readonly start: readonly WidgetPin[];
  private readonly _pins: WritableSignal<WidgetPin[]>;
  private ended = false;

  /** The arrangement as it stands now. */
  readonly pins: Signal<WidgetPin[]>;

  constructor(
    start: readonly WidgetPin[],
    private readonly send: (home: WidgetPin[]) => void,
  ) {
    this.start = start.map((p) => ({ ...p }));
    this._pins = signal(start.map((p) => ({ ...p })));
    this.pins = this._pins.asReadonly();
  }

  /** Move the widget at `from` to stand at `to` (as a drop names them). */
  move(from: number, to: number): void {
    const pins = [...this._pins()];
    if (from < 0 || to < 0 || from >= pins.length || from === to) return;
    const [p] = pins.splice(from, 1);
    pins.splice(Math.min(pins.length, to), 0, p);
    this._pins.set(pins);
  }

  /** Move the named widget one place earlier (-1) or later (1); its new place, or -1 when it cannot
      go further. */
  step(name: string, by: -1 | 1): number {
    const from = this._pins().findIndex((p) => p.name === name);
    const to = from + by;
    if (from < 0 || to < 0 || to >= this._pins().length) return -1;
    this.move(from, to);
    return to;
  }

  resize(name: string, size: WidgetSize): void {
    this._pins.update((ps) => ps.map((p) => (p.name === name ? { ...p, size } : p)));
  }

  /** A widget removed while arranging leaves the arrangement. */
  forget(name: string): void {
    this._pins.update((ps) => ps.filter((p) => p.name !== name));
  }

  /** Whether anything differs from where it started. */
  changed(): boolean {
    return !same(this._pins(), this.kept());
  }

  /** End it: send the arrangement once, when it changed. Reports whether it sent. */
  done(): boolean {
    if (this.ended) return false;
    this.ended = true;
    if (!this.changed()) return false;
    this.send(this._pins().map((p) => ({ ...p })));
    return true;
  }

  /** Where it started, without the widgets forgotten since. */
  private kept(): WidgetPin[] {
    const now = new Set(this._pins().map((p) => p.name));
    return this.start.filter((p) => now.has(p.name));
  }
}

/** One widget's arrangement moved one place earlier or later, as the menu's Move up and Move down
    send it; null when it cannot go further. */
export function stepped(home: readonly WidgetPin[], name: string, by: -1 | 1): WidgetPin[] | null {
  const a = new Arrangement(home, () => undefined);
  return a.step(name, by) < 0 ? null : a.pins();
}
