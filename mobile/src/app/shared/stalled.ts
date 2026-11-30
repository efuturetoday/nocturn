import { effect, signal, type Signal } from '@angular/core';

/**
 * True when `waiting()` has been true for `ms` without turning false: the list was asked for and
 * the server has not answered. The daemon pushes state and never answers "failed" to a list, so a
 * list that stays unanswered is how a page learns to show its error state. Call in an injection
 * context. `retry()` is the page's own "ask again"; the clock starts over.
 */
export function stalled(waiting: () => boolean, ms = 8000): { stalled: Signal<boolean>; restart: () => void } {
  const out = signal(false);
  const tick = signal(0);
  effect((onCleanup) => {
    tick();
    out.set(false);
    if (!waiting()) return;
    const id = setTimeout(() => out.set(true), ms);
    onCleanup(() => clearTimeout(id));
  });
  return { stalled: out.asReadonly(), restart: () => tick.update((n) => n + 1) };
}
