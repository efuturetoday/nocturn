import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { ConversationService } from '../../core/services/conversation.service';
import type { ChatMessageView } from '../../core/services/chat-view';
import { TranscriptMemory } from './transcript-memory';
import { MessageComponent, clock } from './message';
import { voiceClock } from './voice-note';

/** The component's compiled stylesheet, as Angular attaches it (`:host(.own)` reads as `.own[_nghost-…]`). */
// The compiled styles as the renderer writes them: Angular 22.3 marks every custom property with a
// %NS% placeholder that the renderer fills from CSS_VAR_NAMESPACE, empty unless an app sets one.
const styles = ((MessageComponent as unknown as { ɵcmp: { styles: string[] } }).ɵcmp.styles ?? [])
  .join('\n')
  .replaceAll('%NS%', '');

function render(message: ChatMessageView, kind: 'user' | 'agent' = 'user'): HTMLElement {
  TestBed.configureTestingModule({
    providers: [
      TranscriptMemory,
      { provide: ConversationService, useValue: { activeChatId: signal('c1'), parkedToolIds: signal(new Set()) } },
    ],
  });
  const f = TestBed.createComponent(MessageComponent);
  f.componentRef.setInput('message', message);
  f.componentRef.setInput('index', 0);
  f.componentRef.setInput('chatId', 'c1');
  f.componentRef.setInput('kind', kind);
  f.detectChanges();
  return f.nativeElement as HTMLElement;
}

const view = (over: Partial<ChatMessageView>): ChatMessageView => ({
  role: 'assistant',
  content: '',
  thinking: '',
  tools: [],
  pending: false,
  ...over,
});

describe('app-message', () => {
  it('draws the owner’s message as the one inset block, keyed YOU and its time', () => {
    const el = render(view({ role: 'user', content: 'Put Immich on nas-2.' }));
    expect(el.classList).toContain('own');
    const meta = [...el.querySelectorAll('.meta span')].map((s) => s.textContent!.trim());
    expect(meta[0]).toBe('You');
    expect(meta[1]).toMatch(/^\d\d:\d\d$/);
    expect(el.querySelector('.plain')!.textContent).toBe('Put Immich on nas-2.');
  });

  it('shows a message’s context as a chip above the owner’s words, never as their text', () => {
    const el = render(
      view({
        role: 'user',
        content: 'what goes in?',
        context: { label: 'About · Shakshuka', text: '<work-item id="w1"># Shakshuka</work-item>' },
      }),
    );
    expect(el.querySelector('button.about')!.textContent!.trim()).toBe('About · Shakshuka');
    expect(el.querySelector('.plain')!.textContent).toBe('what goes in?');
    expect(el.textContent).not.toContain('<work-item');
  });

  it('opens the context in a sheet when its chip is tapped', () => {
    TestBed.configureTestingModule({
      providers: [
        TranscriptMemory,
        { provide: ConversationService, useValue: { activeChatId: signal('c1'), parkedToolIds: signal(new Set()) } },
      ],
    });
    const f = TestBed.createComponent(MessageComponent);
    f.componentRef.setInput('message', view({ role: 'user', content: '', context: { text: 'Run now.' } }));
    f.componentRef.setInput('index', 0);
    f.componentRef.setInput('chatId', 'c1');
    f.componentRef.setInput('kind', 'agent');
    f.detectChanges();
    const el = f.nativeElement as HTMLElement;
    const modal = el.querySelector('ion-modal') as HTMLElement & { isOpen: boolean };
    expect(el.querySelector('button.about')!.textContent!.trim()).toBe('With context');
    expect(el.querySelector('.plain')).toBeNull();
    expect(modal.isOpen).toBe(false);
    (el.querySelector('button.about') as HTMLButtonElement).click();
    f.detectChanges();
    expect(modal.isOpen).toBe(true);
  });

  it('shows no chip on a message without a context', () => {
    const el = render(view({ role: 'user', content: 'hi' }));
    expect(el.querySelector('button.about')).toBeNull();
  });

  it('keys an agent run’s first message as its task', () => {
    const el = render(view({ role: 'user', content: 'Back up the photos.' }), 'agent');
    expect(el.querySelector('.meta')!.textContent).toContain('Task');
  });

  it('lays the answer on the page: steps as log lines, the text in full', () => {
    const el = render(
      view({
        content: 'The left box is **nas-2**.',
        tools: [
          {
            key: 's1',
            id: 1,
            tool: 'http_read',
            args: '{"url":"https://immich.app"}',
            running: false,
            depth: 0,
            durationMs: 4200,
          },
        ],
      }),
    );
    expect(el.classList).toContain('answer');
    const line = el.querySelector('n-log-line')!;
    expect(line.querySelector('.key')!.textContent).toBe('OK');
    expect(line.querySelector('.text')!.textContent).toContain('read immich.app');
    expect(line.querySelector('.duration')!.textContent).toBe('4.2s');
    expect(el.querySelector('.markdown strong')!.textContent).toBe('nas-2');
    expect(el.querySelector('.meta')!.textContent).toContain('nocturn');
  });

  it('shows the newest sentence of its thinking while it has said nothing yet', () => {
    const el = render(view({ pending: true, thinking: 'The ask is clear. Reading the compose file…' }));
    expect(el.querySelector('.thinking')!.textContent).toBe('Reading the compose file…');
  });

  it('ends a stopped turn with a grey line saying so, and says nothing of a failed one (the page does)', () => {
    expect(render(view({ content: 'Half', error: 'cancelled' })).querySelector('.mark')!.textContent).toContain(
      'you stopped this answer',
    );
    TestBed.resetTestingModule();
    expect(render(view({ error: 'model unreachable' })).querySelector('.mark')).toBeNull();
  });
});

describe('the transcript’s two sides (message.scss)', () => {
  // The owner's decision: the answer uses the whole column, the owner's message alone is inset.
  it('insets only the owner’s message, by a token', () => {
    expect(styles).toMatch(/--n-chat-own-indent:\s*var\(--n-space-\d+\)/);
    expect(styles).toMatch(/\.own[^{,]*{[^}]*margin-left:\s*var\(--n-chat-own-indent\)/);
  });

  it('draws the owner’s message as a square box: fill, hairline, padding by tokens', () => {
    const own = /\.own[^{,]*{([^}]*)}/.exec(styles)?.[1] ?? '';
    expect(own).toMatch(/border:\s*var\(--n-line\)\s+solid\s+var\(--n-rule\)/);
    expect(own).toMatch(/border-radius:\s*var\(--n-radius\)/);
    expect(own).toMatch(/background:\s*var\(--n-fill\)/);
    expect(own).toMatch(/padding:\s*var\(--n-space-\d+\)/);
    expect(own).not.toMatch(/border-left/);
  });

  it('gives the answer no measure of its own', () => {
    expect(styles.length).toBeGreaterThan(200); // an empty sheet would pass the rest
    expect(styles).not.toMatch(/max-width/);
    expect(styles).not.toMatch(/\.answer[^{,]*{[^}]*margin/);
  });
});

describe('clock', () => {
  it('writes a time as hh:mm', () => {
    expect(clock(new Date(2026, 10, 29, 9, 5).getTime())).toBe('09:05');
  });
});

describe('a voice note in the owner’s box', () => {
  it('shows its recording as a play control with its length, and its words under it', () => {
    const el = render(
      view({
        role: 'user',
        content: 'Turn the heating down.',
        audio: { ref: 'a'.repeat(64), mime: 'audio/ogg', durationMs: 7300 },
      }),
    );
    const note = el.querySelector('app-voice-note')!;
    expect(note.querySelector('button')!.getAttribute('aria-label')).toBe('Play voice note');
    expect(note.querySelector('.clock')!.textContent!.trim()).toBe('0:07');
    expect(el.querySelector('.plain.transcript')!.textContent).toBe('Turn the heating down.');
  });

  it('is a typed message without a recording', () => {
    expect(render(view({ role: 'user', content: 'typed' })).querySelector('app-voice-note')).toBeNull();
  });
});

describe('a voice note’s readout', () => {
  it('is its length at rest and the time played while playing', () => {
    expect(voiceClock(7300, 0, false)).toBe('0:07');
    expect(voiceClock(7300, 3100, true)).toBe('0:03 / 0:07');
    expect(voiceClock(7300, 3100, false)).toBe('0:03 / 0:07'); // paused part-way
  });
});
