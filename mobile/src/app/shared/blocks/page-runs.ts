import { Injectable, signal } from '@angular/core';

/**
 * The pages the person started in this session (ADR-33). An html block is drawn without its scripts
 * until a tap on Run, because a page's script runs on the app's own thread and one that never ends
 * would freeze the app each time the chat is opened. Once started, that page runs wherever it is
 * shown (inline, full screen, the chat opened again) until the app is closed. A block's page never
 * changes, so the page's own text is the key, compared whole: no other page can pass for it.
 */
@Injectable({ providedIn: 'root' })
export class PageRuns {
  private readonly pages = signal<ReadonlySet<string>>(new Set());

  /** Whether the person started this page in this session. */
  started(page: string): boolean {
    return this.pages().has(page);
  }

  /** The person started it. */
  start(page: string): void {
    if (!this.started(page)) this.pages.update((s) => new Set(s).add(page));
  }
}
