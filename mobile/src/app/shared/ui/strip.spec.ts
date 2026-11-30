import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NStrip, type StripKind } from './strip';

@Component({
  imports: [NStrip],
  template: `<n-strip
    [kind]="kind()"
    label="Allowed in this chat"
    end="Until 16:40"
    ident="portainer / deploy_stack"
    [remaining]="remaining()"
  />`,
})
class Host {
  kind = signal<StripKind>('grant');
  remaining = signal<number | undefined>(0.58);
}

describe('n-strip', () => {
  it('a grant: green LED, label, end, identifier and the time-left track', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const strip: HTMLElement = f.nativeElement.querySelector('n-strip');
    expect(strip.getAttribute('role')).toBe('status');
    expect(strip.querySelector('n-led')!.classList).toContain('allow');
    expect(strip.querySelector('.label')!.textContent).toBe('Allowed in this chat');
    expect(strip.querySelector('.end')!.textContent).toBe('Until 16:40');
    expect(strip.querySelector('.ident')!.textContent).toBe('portainer / deploy_stack');
    expect(strip.querySelector('n-track')).not.toBeNull();
  });

  it('each kind has its LED', () => {
    const f = TestBed.createComponent(Host);
    const led = (kind: StripKind) => {
      f.componentInstance.kind.set(kind);
      f.componentInstance.remaining.set(undefined);
      f.detectChanges();
      return f.nativeElement.querySelector('n-led') as HTMLElement;
    };
    expect(led('pairing').classList).toContain('ask');
    expect(led('offline').classList).toContain('off');
    expect(led('error').classList).toContain('danger');
    const info = led('info');
    expect(info.classList).toContain('faint');
    expect(info.classList).toContain('hollow');
    expect(f.nativeElement.querySelector('n-track')).toBeNull();
  });
});
