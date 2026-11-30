import { TestBed } from '@angular/core/testing';
import { describe, expect, it, vi } from 'vitest';
import type { WorkItem, WorkType } from '../../core/protocol/nocturn-protocol';
import { DEMO_TYPES } from '../../core/demo/data/work';
import { WorkBlocks, type Tick } from './work-blocks';
import { CallEditor, type CallEdit } from './blocks/call-editor';

const type = (name: string) => DEMO_TYPES.find((t) => t.name === name) as WorkType;

const base: WorkItem = {
  id: 'w-1',
  title: 'x',
  type: 'task',
  attachments: [],
  created: '2026-11-29T06:00:00Z',
  updated: '2026-11-29T06:00:00Z',
  history: [],
};

function render(item: WorkItem, editable = false) {
  const f = TestBed.createComponent(WorkBlocks);
  f.componentRef.setInput('item', item);
  f.componentRef.setInput('type', type(item.type));
  f.componentRef.setInput('ws', 'main');
  f.componentRef.setInput('editable', editable);
  const ticks: Tick[] = [];
  const acts: number[] = [];
  const edits: CallEdit[] = [];
  f.componentInstance.tick.subscribe((t) => ticks.push(t));
  f.componentInstance.act.subscribe((b) => acts.push(b));
  f.componentInstance.callEdit.subscribe((e) => edits.push(e));
  f.detectChanges();
  return { el: f.nativeElement as HTMLElement, ticks, acts, edits, f };
}

/** A waiting mail_send draft to one address, with the tool's schema as the daemon renders it. */
function mailDraft(to: string): WorkItem {
  return {
    ...base,
    type: 'draft',
    status: 'waiting',
    call: {
      tool: 'mail_send',
      kind: 'mail.send',
      target: to,
      holder: 'agent:mail',
      run: 'r1',
      args: JSON.stringify({ to: [to], subject: 'Re: Heating', body: 'Hello' }),
      schema: {
        type: 'object',
        properties: {
          to: { type: 'array', items: { type: 'string', format: 'email' } },
          subject: { type: 'string' },
          body: { type: 'string' },
        },
        required: ['to', 'subject', 'body'],
      },
    },
  };
}

describe('app-work-blocks', () => {
  it('lays a recipe out from its type: facts, ingredients to tick, numbered steps, its source', () => {
    const { el, ticks, acts } = render({
      ...base,
      type: 'recipe',
      data: {
        totalTime: '35 min',
        yield: '2 portions',
        ingredients: [{ text: '4 eggs' }, { text: 'Feta', done: true }],
        steps: ['Soften', 'Simmer'],
        url: 'https://example.com/s',
      },
    });
    expect(el.querySelector('.facts')!.textContent).toContain('35 min');
    const boxes = [...el.querySelectorAll<HTMLButtonElement>('.check button')];
    expect(boxes.map((b) => b.getAttribute('aria-checked'))).toEqual(['false', 'true']);
    expect([...el.querySelectorAll('.steps .n')].map((n) => n.textContent)).toEqual(['1', '2']);
    expect(el.querySelector('.links a')!.getAttribute('href')).toBe('https://example.com/s');

    boxes[0].click();
    expect(ticks).toEqual([{ block: 3, index: 0, done: true }]);
    const add = el.querySelector<HTMLButtonElement>('button.act')!;
    expect(add.textContent).toContain('Add ticked to shopping list · 1');
    add.click();
    expect(acts).toEqual([3]);
  });

  it('lays a task out from its type: its body and its place, nothing else', () => {
    const { el } = render({ ...base, body: 'Bring the **letter**', place: 'Hauptstraße 12' });
    expect(el.querySelector('.markdown strong')!.textContent).toBe('letter');
    expect(el.querySelector('.place')!.textContent).toContain('Hauptstraße 12');
    expect(el.querySelector('.check, .steps, .facts')).toBeNull();
  });

  it('shows a draft’s call as a mail form, editable while it waits', () => {
    const draft: WorkItem = {
      ...base,
      type: 'draft',
      status: 'waiting',
      call: {
        tool: 'mail_send',
        kind: 'mail.send',
        target: 'alice@example.com',
        holder: 'agent:mail',
        run: 'r1',
        args: JSON.stringify({ to: ['alice@example.com'], subject: 'Re: Dinner', body: 'Hi' }),
        schema: {
          type: 'object',
          properties: {
            to: { type: 'array', items: { type: 'string', format: 'email' } },
            subject: { type: 'string' },
            body: { type: 'string' },
          },
        },
      },
    };
    const { el, edits } = render(draft, true);
    expect([...el.querySelectorAll('app-call-editor .label')].map((l) => l.textContent)).toEqual([
      'to',
      'subject',
      'body',
    ]);
    expect(el.querySelector('.chip')!.textContent).toContain('alice@example.com');
    expect(el.querySelector('app-call-editor .chips input')!.getAttribute('inputmode')).toBe('email');
    const subject = el.querySelector<HTMLInputElement>('app-call-editor input[aria-label="subject"]')!;
    subject.value = 'Re: Dinner on Friday';
    subject.dispatchEvent(new Event('input'));
    expect(edits.at(-1)).toMatchObject({ edited: true, problem: null });
    expect(JSON.parse(edits.at(-1)!.json).subject).toBe('Re: Dinner on Friday');
  });

  it('keeps a recipient through a stray Backspace: the first marks it, the second removes it', () => {
    const { el, edits, f } = render(mailDraft('bob@hausverwaltung.example'), true);
    // Each property once, with its value.
    expect([...el.querySelectorAll('app-call-editor .label')].map((l) => l.textContent)).toEqual([
      'to',
      'subject',
      'body',
    ]);
    const chips = () => [...el.querySelectorAll('app-call-editor .chip')];
    expect(chips().map((c) => c.textContent!.trim())).toEqual(['bob@hausverwaltung.example']);
    const input = el.querySelector<HTMLInputElement>('app-call-editor .chips input')!;
    const backspace = () => input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Backspace', bubbles: true }));

    backspace();
    f.detectChanges();
    expect(chips()).toHaveLength(1);
    expect(chips()[0].classList).toContain('marked');
    expect(edits).toEqual([]);

    input.dispatchEvent(new Event('blur'));
    f.detectChanges();
    expect(chips()[0].classList).not.toContain('marked');

    backspace();
    backspace();
    f.detectChanges();
    expect(chips()).toHaveLength(0);
    expect(edits.at(-1)).toMatchObject({ problem: 'to needs at least one entry.' });
    // The page says why once, beside the key it holds back; the editor does not repeat it.
    expect(el.querySelector('app-call-editor n-note')).toBeNull();
  });

  it('edits a body the schema calls Markdown as rich text, and sends the Markdown', () => {
    const draft = mailDraft('alice@example.com');
    const schema = draft.call!.schema as { properties: Record<string, object> };
    schema.properties['body'] = { type: 'string', format: 'markdown' };
    draft.call = {
      ...draft.call!,
      args: JSON.stringify({ to: ['alice@example.com'], subject: 'Hi', body: 'Hi **Alice**' }),
    };
    const { el, edits, f } = render(draft, true);
    // Through the field registry: the editor knows Markdown, not mail.
    expect(el.querySelector('app-call-editor app-form-markdown n-rich-text')).not.toBeNull();
    expect(el.querySelector('app-call-editor textarea')).toBeNull();
    const area = el.querySelector<HTMLElement>('n-rich-text .area')!;
    expect(area.querySelector('strong')!.textContent).toBe('Alice');
    expect(edits).toEqual([]);

    area.querySelector('strong')!.insertAdjacentHTML('afterend', ', <em>thanks</em>');
    area.dispatchEvent(new Event('input'));
    f.detectChanges();
    expect(JSON.parse(edits.at(-1)!.json).body).toBe('Hi **Alice**, *thanks*');
    expect(edits.at(-1)).toMatchObject({ edited: true, problem: null });
    // The page's echo of the edit does not reload the text under the caret.
    expect(el.querySelector('n-rich-text .area em')).not.toBeNull();
  });

  it('shows an answered draft’s Markdown body as it was sent', () => {
    const draft = mailDraft('alice@example.com');
    const schema = draft.call!.schema as { properties: Record<string, object> };
    schema.properties['body'] = { type: 'string', format: 'markdown' };
    draft.status = 'done';
    draft.call = {
      ...draft.call!,
      args: JSON.stringify({ to: ['a@b.de'], subject: 'Hi', body: '- one\n- <b>two</b>' }),
    };
    const { el } = render(draft, false);
    expect(el.querySelector('n-rich-text [contenteditable]')).toBeNull();
    expect(el.querySelector('n-rich-text [role=toolbar]')).toBeNull();
    const shown = el.querySelector('n-rich-text .shown .markdown')!;
    expect([...shown.querySelectorAll('li')].map((li) => li.textContent)).toEqual(['one', '<b>two</b>']);
  });

  it('shows an answered draft’s call read-only: nothing to edit, nothing emitted', () => {
    const answered: WorkItem = {
      ...base,
      type: 'draft',
      status: 'done',
      call: { tool: 'x', kind: 'x', holder: 'h', run: 'r', args: '{"a":"b"}' },
    };
    const { el } = render(answered, false);
    expect(el.querySelector<HTMLTextAreaElement>('app-call-editor textarea')!.readOnly).toBe(true);
  });

  it('draws nothing for a kind of block it has none of, and the rest as ever', () => {
    const f = TestBed.createComponent(WorkBlocks);
    f.componentRef.setInput('item', { ...base, type: 'parcel', body: 'On its way' });
    f.componentRef.setInput('type', {
      name: 'parcel',
      label: 'Parcel',
      short: 'pcl',
      layout: [{ block: 'timeline', path: '/events' }, { block: 'toString' }, { block: 'markdown' }],
    } satisfies WorkType);
    f.componentRef.setInput('ws', 'main');
    f.detectChanges();
    const el = f.nativeElement as HTMLElement;
    expect(el.querySelector('.markdown')!.textContent).toContain('On its way');
    // A development build names what it cannot draw, quietly; nothing else stands for it.
    expect([...el.querySelectorAll('.unknown')].map((p) => p.textContent)).toEqual([
      'No block “timeline” in this app',
      'No block “toString” in this app',
    ]);
  });
});

describe('app-call-editor', () => {
  it('is read-only once the draft was answered', () => {
    const f = TestBed.createComponent(CallEditor);
    f.componentRef.setInput('call', { tool: 'x', kind: 'x', holder: 'h', run: 'r', args: '{"a":"b"}' });
    f.componentRef.setInput('readonly', true);
    f.detectChanges();
    const el = f.nativeElement as HTMLElement;
    expect(el.querySelector<HTMLTextAreaElement>('textarea')!.readOnly).toBe(true);
    expect(vi.isMockFunction(f.componentInstance.edit.emit)).toBe(false);
  });
});
