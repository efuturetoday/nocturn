import { DestroyRef, inject, signal, type Signal } from '@angular/core';

/**
 * The system's "reduce motion" setting as a signal that follows it while the caller lives. Call it
 * in an injection context. Where there is no `matchMedia` (a test runner) motion is not reduced.
 */
export function prefersReducedMotion(): Signal<boolean> {
  const query =
    typeof window !== 'undefined' && window.matchMedia ? window.matchMedia('(prefers-reduced-motion: reduce)') : null;
  const reduced = signal(query?.matches ?? false);
  if (query) {
    const change = (e: MediaQueryListEvent): void => reduced.set(e.matches);
    query.addEventListener('change', change);
    inject(DestroyRef).onDestroy(() => query.removeEventListener('change', change));
  }
  return reduced.asReadonly();
}
