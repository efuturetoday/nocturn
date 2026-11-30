import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { provideIonicAngular } from '@ionic/angular/standalone';
import { describe, expect, it } from 'vitest';
import { NPlaceholderPage } from './placeholder-page';

@Component({
  imports: [NPlaceholderPage],
  template: `<n-placeholder-page heading="Inbox" slice="E" back="/app/inbox" detail="ap-1" />`,
})
class Host {}

describe('n-placeholder-page', () => {
  it('names the page, the slice that builds it, and what the route was opened with', () => {
    TestBed.configureTestingModule({ providers: [provideIonicAngular({ mode: 'md' }), provideRouter([])] });
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const el: HTMLElement = f.nativeElement;
    expect(el.querySelector('h1')!.textContent).toBe('Inbox');
    expect(el.textContent).toContain('Slice E of the redesign builds this page.');
    expect(el.querySelector('.detail')!.textContent).toBe('ap-1');
    expect(el.querySelector('button[aria-label=Back]')).not.toBeNull();
  });
});
