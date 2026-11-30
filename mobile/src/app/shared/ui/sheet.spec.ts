import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { NFact, NSheet, NSheetFoot, sheetOptions } from './sheet';

@Component({
  imports: [NSheet, NFact],
  template: `
    <n-sheet
      [label]="label()"
      [heading]="heading()"
      [dismissLabel]="dismissLabel()"
      [name]="name()"
      (dismiss)="dismissed = dismissed + 1"
    >
      <n-fact label="Tool">opnsense / unbound_add</n-fact>
      <n-fact label="Secret" note="Sent only to fw.home.example. The assistant never sees it.">opnsense-api</n-fact>
    </n-sheet>
  `,
})
class Host {
  label = signal('Workspace');
  heading = signal<string | undefined>('Switch workspace');
  dismissLabel = signal<string | undefined>('Close');
  name = signal<string | undefined>(undefined);
  dismissed = 0;
}

/** A form that gives its key to the sheet it stands in, and shows it in place anywhere else. */
@Component({
  selector: 'app-test-form',
  imports: [NSheetFoot],
  template: `<input /><ng-template nSheetFoot><button type="button" class="key">Make it</button></ng-template>`,
})
class TestForm {}

@Component({
  imports: [NSheet, TestForm],
  template: `
    <n-sheet heading="New thing" dismissLabel="Close">
      <p head class="queue">1 of 2</p>
      <app-test-form />
      <p foot class="why">A name is needed.</p>
    </n-sheet>
    <section class="page"><app-test-form /></section>
  `,
})
class Slots {}

describe('n-sheet', () => {
  it('keeps its head and foot apart from the content that scrolls', () => {
    const f = TestBed.createComponent(Slots);
    f.detectChanges();
    const sheet: HTMLElement = f.nativeElement.querySelector('n-sheet');
    const parts = [...sheet.children].map((c) => c.className);
    expect(parts).toEqual(['head', 'body', 'foot']);
    expect(sheet.querySelector('.head .queue')).not.toBeNull();
    expect(sheet.querySelector('.body input')).not.toBeNull();
    expect(sheet.querySelector('.body .key')).toBeNull();
    expect(sheet.querySelector('.foot .why')).not.toBeNull();
    expect(sheet.querySelector('.foot .key')!.textContent).toBe('Make it');
    // The same form outside a sheet shows its key in place.
    expect(f.nativeElement.querySelector('.page app-test-form .key')).not.toBeNull();
  });

  it('the title with its one quiet dismiss, the context under it, and the title as its name', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const sheet: HTMLElement = f.nativeElement.querySelector('n-sheet');
    expect(sheet.querySelector('.context .label')!.textContent!.trim()).toBe('Workspace');
    expect(sheet.querySelector('.top h2')!.textContent).toBe('Switch workspace');
    expect(sheet.querySelectorAll('button').length).toBe(1);
    expect(sheet.getAttribute('aria-label')).toBe('Switch workspace');
    (sheet.querySelector('.top .later') as HTMLButtonElement).click();
    expect(f.componentInstance.dismissed).toBe(1);
  });

  it('a sheet with a head of its own draws none and takes the name it is given', () => {
    const f = TestBed.createComponent(Host);
    f.componentInstance.label.set('');
    f.componentInstance.heading.set(undefined);
    f.componentInstance.dismissLabel.set(undefined);
    f.componentInstance.name.set('Add a DNS entry on fw.home.example?');
    f.detectChanges();
    const sheet: HTMLElement = f.nativeElement.querySelector('n-sheet');
    expect(sheet.querySelector('.top')).toBeNull();
    expect(sheet.querySelector('.context')).toBeNull();
    expect(sheet.getAttribute('aria-label')).toBe('Add a DNS entry on fw.home.example?');
  });

  it('facts: label, value, and the note under the value', () => {
    const f = TestBed.createComponent(Host);
    f.detectChanges();
    const facts = [...f.nativeElement.querySelectorAll('n-fact')] as HTMLElement[];
    expect(facts[0].querySelector('.label')!.textContent).toBe('Tool');
    expect(facts[1].querySelector('small')!.textContent).toContain('never sees it');
  });

  it('sheetOptions: no grabber, as tall as its content unless full', () => {
    expect(sheetOptions()).toMatchObject({
      handle: false,
      cssClass: ['n-sheet'],
      breakpoints: [0, 1],
      initialBreakpoint: 1,
    });
    const full = sheetOptions({ full: true });
    expect(full.breakpoints).toBeUndefined();
    expect(full.cssClass).toEqual(['n-sheet', 'n-sheet-full']);
  });
});
