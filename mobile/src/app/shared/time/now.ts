import { DestroyRef, inject, signal, type Signal } from '@angular/core';

/** The clock as a signal, moved on every `ms`, so relative words ("in 20 min") stay true on screen. Call in an injection context. */
export function nowTick(ms = 30_000): Signal<number> {
  const now = signal(Date.now());
  const id = setInterval(() => now.set(Date.now()), ms);
  inject(DestroyRef).onDestroy(() => clearInterval(id));
  return now.asReadonly();
}
