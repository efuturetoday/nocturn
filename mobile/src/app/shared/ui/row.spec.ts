import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NRow } from './row';

@Component({
  imports: [NRow],
  template: `
    <n-row
      [name]="name()"
      sub="12 tools · connected"
      [kind]="kind()"
      [action]="action()"
      [tree]="tree()"
      [interactive]="interactive()"
      [nav]="nav()"
      (click)="clicks = clicks + 1"
      ><span class="value">ON</span></n-row
    >
  `,
})
class Host {
  name = signal('portainer');
  kind = signal<string | undefined>('mcp');
  action = signal(false);
  tree = signal<'mid' | 'last' | null>(null);
  interactive = signal(false);
  nav = signal(false);
  clicks = 0;
}

function render(patch: (h: Host) => void = () => {}) {
  const f = TestBed.createComponent(Host);
  patch(f.componentInstance);
  f.detectChanges();
  return { f, row: f.nativeElement.querySelector('n-row') as HTMLElement };
}

describe('n-row', () => {
  it('lays out kind, name, sub-line and one thing at the end', () => {
    const { row } = render();
    expect(row.querySelector('.kind')!.textContent).toBe('mcp');
    expect(row.querySelector('.name')!.textContent).toBe('portainer');
    expect(row.querySelector('.sub')!.textContent).toBe('12 tools · connected');
    expect(row.querySelector('.end .value')!.textContent).toBe('ON');
    expect(row.getAttribute('role')).toBeNull();
  });

  it('an action row puts the one + glyph (n-plus) in the kind column, not a text +', () => {
    const { row } = render((h) => {
      h.kind.set(undefined);
      h.action.set(true);
      h.name.set('Add an MCP server by address');
    });
    const kind = row.querySelector('.kind')!;
    expect(kind.querySelector('n-plus svg.lucide')).not.toBeNull();
    expect(kind.textContent!.trim()).toBe('');
    expect(row.classList).toContain('action');
  });

  it('a tree child draws its guide', () => {
    expect(render((h) => h.tree.set('mid')).row.querySelector('.guide')!.textContent).toBe('├');
    const { row } = render((h) => h.tree.set('last'));
    expect(row.querySelector('.guide')!.textContent).toBe('└');
    expect(row.classList).toContain('tree');
  });

  it('an interactive row is a focusable button that Enter clicks', () => {
    const { f, row } = render((h) => h.interactive.set(true));
    expect(row.getAttribute('role')).toBe('button');
    expect(row.getAttribute('tabindex')).toBe('0');
    row.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
    expect(f.componentInstance.clicks).toBe(1);
  });

  it('only a row that opens a page ends in a chevron, and it is a button too', () => {
    expect(render((h) => h.interactive.set(true)).row.querySelector('.chev')).toBeNull();
    const { f, row } = render((h) => h.nav.set(true));
    expect(row.querySelector('.chev')!.textContent).toBe('›');
    expect(row.querySelector('.chev')!.getAttribute('aria-hidden')).toBe('true');
    expect(row.getAttribute('role')).toBe('button');
    row.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
    expect(f.componentInstance.clicks).toBe(1);
  });
});
