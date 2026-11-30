import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NId } from './id';

@Component({
  imports: [NId],
  template: `<span style="text-transform: uppercase">MCP · <n-id>portainer</n-id></span>`,
})
class Host {}

describe('n-id', () => {
  it('holds the identifier as written, inside a cap label', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const id: HTMLElement = f.nativeElement.querySelector('n-id');
    expect(id.textContent).toBe('portainer');
  });
});
