import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NRichText, linkTarget } from './rich-text';

@Component({
  imports: [NRichText],
  template: `<n-rich-text label="body" placeholder="Write" [readonly]="off()" [(value)]="text" />`,
})
class Host {
  text = signal('Hi **Alice**,\n\n- one\n- two');
  off = signal(false);
}

function make() {
  const f = TestBed.createComponent(Host);
  f.detectChanges();
  const el = f.nativeElement as HTMLElement;
  return { f, el, area: () => el.querySelector<HTMLElement>('.area')! };
}

describe('n-rich-text', () => {
  it('loads the Markdown as the text it means, under a row of labelled keys', () => {
    const { el, area } = make();
    expect(area().getAttribute('contenteditable')).toBe('true');
    expect(area().getAttribute('role')).toBe('textbox');
    expect(area().getAttribute('aria-label')).toBe('body');
    expect(area().querySelector('strong')!.textContent).toBe('Alice');
    expect([...area().querySelectorAll('li')].map((li) => li.textContent)).toEqual(['one', 'two']);
    const keys = [...el.querySelectorAll('[role=toolbar] button')];
    expect(keys.map((k) => k.getAttribute('aria-label') ?? k.textContent!.trim())).toEqual([
      'Bold',
      'Italic',
      'Bulleted list',
      'Numbered list',
      'Link',
      'Quote',
      'Preview',
    ]);
    // A key keeps the text's selection: it takes no focus.
    const down = new MouseEvent('mousedown', { bubbles: true, cancelable: true });
    keys[0].dispatchEvent(down);
    expect(down.defaultPrevented).toBe(true);
  });

  it('writes Markdown back on every change, and its own echo leaves the text alone', () => {
    const { f, area } = make();
    const strong = area().querySelector('strong')!;
    area().querySelector('li')!.textContent = 'uno';
    area().dispatchEvent(new Event('input'));
    f.detectChanges();
    expect(f.componentInstance.text()).toBe('Hi **Alice**,\n\n- uno\n- two');
    expect(area().querySelector('strong')).toBe(strong);
  });

  it('loads a new value from outside', () => {
    const { f, area } = make();
    f.componentInstance.text.set('> quoted');
    f.detectChanges();
    expect(area().querySelector('blockquote')!.textContent!.trim()).toBe('quoted');
  });

  it('pastes plain text only', () => {
    const { area } = make();
    const e = new Event('paste', { cancelable: true }) as ClipboardEvent;
    Object.defineProperty(e, 'clipboardData', { value: { getData: () => '<b>x</b>' } });
    area().dispatchEvent(e);
    expect(e.defaultPrevented).toBe(true);
    expect(area().querySelector('b')).toBeNull();
  });

  it('previews the Markdown as it is sent, and read only shows only that', () => {
    const { f, el, area } = make();
    const preview = [...el.querySelectorAll<HTMLButtonElement>('[role=toolbar] button')].at(-1)!;
    preview.click();
    f.detectChanges();
    expect(preview.getAttribute('aria-pressed')).toBe('true');
    expect(area().hidden).toBe(true);
    expect(el.querySelector('.shown .markdown strong')!.textContent).toBe('Alice');
    // In the preview nothing formats: its keys are gone, and the one key left leads back.
    expect(el.querySelector('[aria-label=Bold]')).toBeNull();
    expect(preview.textContent!.trim()).toBe('Edit');

    f.componentInstance.off.set(true);
    f.detectChanges();
    expect(el.querySelector('[contenteditable]')).toBeNull();
    expect(el.querySelector('[role=toolbar]')).toBeNull();
    expect(el.querySelector('.shown .markdown li')!.textContent).toBe('one');
  });

  it('opens a link field on Cmd+K and refuses a link the mail could not carry', () => {
    const { f, el, area } = make();
    area().dispatchEvent(new KeyboardEvent('keydown', { key: 'k', metaKey: true, bubbles: true, cancelable: true }));
    f.detectChanges();
    const url = el.querySelector<HTMLInputElement>('.linkrow input')!;
    expect(url.getAttribute('aria-label')).toBe('Link to');
    url.value = 'javascript:alert(1)';
    url.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    f.detectChanges();
    expect(el.querySelector('.why')!.textContent).toContain('https://');
    el.querySelector<HTMLButtonElement>('.linkrow button:last-of-type')!.click();
    f.detectChanges();
    expect(el.querySelector('.linkrow')).toBeNull();
  });

  it('makes what is typed into the link field a destination', () => {
    expect(linkTarget('example.com/menu')).toBe('https://example.com/menu');
    expect(linkTarget('ich@firma.de')).toBe('mailto:ich@firma.de');
    expect(linkTarget(' https://x.de ')).toBe('https://x.de');
    expect(linkTarget('javascript:alert(1)')).toBe('javascript:alert(1)');
  });
});
