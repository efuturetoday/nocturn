import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { NavController, provideIonicAngular } from '@ionic/angular/standalone';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { NPageHeader } from './page-header';
import { NKey } from './key';

@Component({
  imports: [NPageHeader, NKey],
  template: `
    <n-page-header
      heading="Install Immich"
      sub="homelab · standard / medium"
      [subAction]="subAction()"
      [readout]="readout()"
      [back]="back()"
      [close]="close()"
      (closed)="closes = closes + 1"
      (subTap)="taps = taps + 1"
    >
      <button n-key tone="bare" end aria-label="Voice">V</button>
    </n-page-header>
  `,
})
class Host {
  back = signal<string | undefined>(undefined);
  close = signal(false);
  subAction = signal<string | undefined>(undefined);
  readout = signal<string[] | undefined>(undefined);
  closes = 0;
  taps = 0;
}

describe('n-page-header', () => {
  const nav = { pop: vi.fn(), navigateBack: vi.fn() };

  beforeEach(() => {
    nav.pop.mockReset();
    nav.navigateBack.mockReset();
    TestBed.configureTestingModule({
      providers: [provideIonicAngular({ mode: 'md' }), provideRouter([]), { provide: NavController, useValue: nav }],
    });
  });

  it('a top-level page: the menu button, the title over its sub-line, the end keys', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const el: HTMLElement = f.nativeElement;
    expect(el.querySelector('ion-menu-button')).not.toBeNull();
    expect(el.querySelector('h1')!.textContent).toBe('Install Immich');
    expect(el.querySelector('.sub')!.textContent).toBe('homelab · standard / medium');
    expect(el.querySelector('ion-buttons[slot=end] button[aria-label=Voice]')).not.toBeNull();
  });

  it('a sub-line can be a control: a chat names its model there and a tap chooses another', () => {
    const f = TestBed.createComponent(Host);
    f.componentInstance.subAction.set('Change the model');
    f.detectChanges();
    const sub = f.nativeElement.querySelector('button.sub') as HTMLButtonElement;
    expect(sub.getAttribute('aria-label')).toBe('Change the model');
    expect(sub.textContent!.trim()).toBe('homelab · standard / medium');
    sub.click();
    expect(f.componentInstance.taps).toBe(1);
  });

  it('a readout leads the sub-line behind an LED, its parts separated, as a status', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    expect(f.nativeElement.querySelector('.readout')).toBeNull();
    f.componentInstance.readout.set(['homelab', '12 ms']);
    f.detectChanges();
    const line: HTMLElement = f.nativeElement.querySelector('.subline');
    expect(line.querySelector('n-led')).not.toBeNull();
    const readout = line.querySelector('.readout')!;
    expect(readout.getAttribute('role')).toBe('status');
    expect([...readout.querySelectorAll('.part')].map((p) => p.textContent!.trim())).toEqual(['homelab', '· 12 ms']);
    expect(line.querySelector('.sub')!.textContent).toBe('homelab · standard / medium');
  });

  it('a pushed page goes back to its parent when there is no history', () => {
    const f = TestBed.createComponent(Host);
    f.componentInstance.back.set('/app/automations');
    f.detectChanges();
    const el: HTMLElement = f.nativeElement;
    expect(el.querySelector('ion-menu-button')).toBeNull();
    (el.querySelector('button[aria-label=Back]') as HTMLButtonElement).click();
    expect(nav.navigateBack).toHaveBeenCalledWith('/app/automations');
  });

  it('a full-screen page closes', () => {
    const f = TestBed.createComponent(Host);
    f.componentInstance.close.set(true);
    f.detectChanges();
    (f.nativeElement.querySelector('button[aria-label=Close]') as HTMLButtonElement).click();
    expect(f.componentInstance.closes).toBe(1);
  });
});
