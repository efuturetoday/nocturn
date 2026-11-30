import { TestBed } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { DrawnChart, Probe } from './chart';
import { ChartView, DRAW_CHART } from './chart-view';

/** A drawn chart of three columns at x 10, 20, 30; a probe reads the column nearest the pointer. */
const column = (at: number): Probe => ({
  readout: { title: `T${at}`, rows: [{ key: 'temp', value: String(at / 10), colour: '#e8e5de' }] },
  rule: { axis: 'x', at },
  area: { left: 0, top: 0, width: 300, height: 150 },
  marks: [{ x: at, y: 50, colour: '#e8e5de' }],
  at,
});
const COLUMNS = [10, 20, 30];
const nearest = (x: number): number => COLUMNS.reduce((a, b) => (Math.abs(b - x) < Math.abs(a - x) ? b : a));
const fake: DrawnChart = {
  svg: () => Promise.resolve(''),
  png: () => Promise.resolve(''),
  reads: 'x',
  probe: (x) => column(nearest(x)),
  step: (from, by) => {
    const i = from ? COLUMNS.indexOf(from.at) : -1;
    const next = by === 'first' ? 0 : by === 'last' ? 2 : from ? i + by : by > 0 ? 0 : 2;
    return column(COLUMNS[Math.max(0, Math.min(2, next))]);
  },
  destroy: () => undefined,
};

let fine = true;
beforeEach(() => {
  fine = true;
  TestBed.configureTestingModule({ providers: [{ provide: DRAW_CHART, useValue: () => Promise.resolve(fake) }] });
  vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('pointer: fine') && fine }) as MediaQueryList);
  vi.stubGlobal(
    'ResizeObserver',
    class {
      constructor(private readonly cb: ResizeObserverCallback) {}
      observe(): void {
        this.cb([{ contentRect: { width: 320, height: 160 } } as ResizeObserverEntry], this as never);
      }
      disconnect(): void {}
    },
  );
  vi.stubGlobal('requestAnimationFrame', (f: FrameRequestCallback) => setTimeout(() => f(0), 0));
  vi.stubGlobal('cancelAnimationFrame', (id: number) => clearTimeout(id));
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const settle = (ms = 0): Promise<void> => new Promise((r) => setTimeout(r, ms));

async function drawn(): Promise<{ el: HTMLElement; plot: HTMLElement; detect: () => void }> {
  const f = TestBed.createComponent(ChartView);
  f.componentRef.setInput('body', '{}');
  f.componentRef.setInput('label', 'Rain');
  // Rendered, measured, drawn (a task later), and drawn on the page.
  for (let i = 0; i < 4; i++) {
    f.detectChanges();
    await settle(5);
  }
  const el = f.nativeElement as HTMLElement;
  return { el, plot: el.querySelector('.plot') as HTMLElement, detect: () => f.detectChanges() };
}

const pointer = (type: string, init: PointerEventInit): PointerEvent => {
  const e = new MouseEvent(type, { bubbles: true, ...init }) as PointerEvent;
  Object.defineProperties(e, {
    pointerType: { value: init.pointerType },
    pointerId: { value: init.pointerId ?? 1 },
    isPrimary: { value: init.isPrimary ?? true },
  });
  return e;
};
const shown = (el: HTMLElement): boolean => !!el.querySelector('.cursor.on');

describe('app-chart-view, read where it is pointed at', () => {
  it('is a focusable chart that says the arrow keys read it', async () => {
    const { plot } = await drawn();
    expect(plot.getAttribute('tabindex')).toBe('0');
    expect(plot.getAttribute('aria-label')).toBe('Rain. Arrow keys read its values.');
  });

  it('follows a hovering mouse with a rule and the values there, and leaves with it', async () => {
    const { el, plot, detect } = await drawn();
    plot.dispatchEvent(pointer('pointermove', { pointerType: 'mouse', clientX: 19 }));
    await settle(5);
    detect();
    expect(shown(el)).toBe(true);
    expect((el.querySelector('.rule') as HTMLElement).style.left).toBe('20px');
    expect(el.querySelector('.readout .heading')!.textContent).toBe('T20');
    expect(el.querySelector('.readout .key')!.textContent).toBe('temp');
    expect(el.querySelector('.readout .value')!.textContent).toBe('2');
    expect((el.querySelector('.swatch') as HTMLElement).style.backgroundColor).toBeTruthy();
    // Not said to a screen reader on every move.
    expect(el.querySelector('.said')!.textContent).toBe('');

    plot.dispatchEvent(pointer('pointerleave', { pointerType: 'mouse' }));
    detect();
    expect(shown(el)).toBe(false);
  });

  it('does not hover where the pointer cannot (a touch screen that reports a mouse)', async () => {
    fine = false;
    const { el, plot, detect } = await drawn();
    plot.dispatchEvent(pointer('pointermove', { pointerType: 'mouse', clientX: 19 }));
    await settle(5);
    detect();
    expect(el.querySelector('.cursor')).toBeNull();
  });

  it('reads under a finger drawn sideways, and lets go a moment after it lifts', async () => {
    const { el, plot, detect } = await drawn();
    plot.dispatchEvent(pointer('pointerdown', { pointerType: 'touch', clientX: 5, clientY: 50 }));
    plot.dispatchEvent(pointer('pointermove', { pointerType: 'touch', clientX: 28, clientY: 52 }));
    await settle(5);
    detect();
    expect(shown(el)).toBe(true);
    expect(el.querySelector('.readout .heading')!.textContent).toBe('T30');

    plot.dispatchEvent(pointer('pointerup', { pointerType: 'touch', clientX: 28, clientY: 52 }));
    detect();
    expect(shown(el)).toBe(true);
    await settle(1300);
    detect();
    expect(shown(el)).toBe(false);
  });

  it('leaves a finger moved up or down to the page, and reads at a tap until a tap elsewhere', async () => {
    const { el, plot, detect } = await drawn();
    plot.dispatchEvent(pointer('pointerdown', { pointerType: 'touch', clientX: 10, clientY: 50 }));
    plot.dispatchEvent(pointer('pointermove', { pointerType: 'touch', clientX: 12, clientY: 90 }));
    await settle(5);
    detect();
    expect(el.querySelector('.cursor')).toBeNull();

    plot.dispatchEvent(pointer('pointerdown', { pointerType: 'touch', clientX: 11, clientY: 50 }));
    plot.dispatchEvent(pointer('pointerup', { pointerType: 'touch', clientX: 11, clientY: 50 }));
    detect();
    expect(el.querySelector('.readout .heading')!.textContent).toBe('T10');
    await settle(1300);
    detect();
    expect(shown(el)).toBe(true);

    document.body.dispatchEvent(pointer('pointerdown', { pointerType: 'touch' }));
    detect();
    expect(shown(el)).toBe(false);
  });

  it('steps over the columns by key, says each to a screen reader, and lets go on Escape', async () => {
    const { el, plot, detect } = await drawn();
    const key = (k: string): KeyboardEvent => {
      const e = new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true });
      plot.dispatchEvent(e);
      detect();
      return e;
    };
    expect(key('ArrowRight').defaultPrevented).toBe(true);
    expect(el.querySelector('.readout .heading')!.textContent).toBe('T10');
    expect(el.querySelector('.said')!.textContent).toBe('T10: temp 1');
    key('ArrowRight');
    key('ArrowRight');
    key('ArrowRight');
    expect(el.querySelector('.said')!.textContent).toBe('T30: temp 3');
    key('ArrowLeft');
    expect(el.querySelector('.readout .heading')!.textContent).toBe('T20');
    key('Home');
    expect(el.querySelector('.readout .heading')!.textContent).toBe('T10');
    expect(key('ArrowUp').defaultPrevented).toBe(false);

    const esc = key('Escape');
    expect(esc.defaultPrevented).toBe(true);
    expect(shown(el)).toBe(false);
    // With nothing shown, Escape is left to what holds the chart (full screen closes).
    expect(key('Escape').defaultPrevented).toBe(false);
  });
});
