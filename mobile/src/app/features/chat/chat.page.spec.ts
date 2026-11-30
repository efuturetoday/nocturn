import { describe, expect, it } from 'vitest';
import { canRegenerate } from './chat.page';
import { grantIdent, runningGrants } from './components/grant-strip';
import { demoUserChats, openingSteps, resumeSteps } from '../../core/demo/data/chat';

describe('canRegenerate', () => {
  const messages = [
    { role: 'user' as const, content: 'first' },
    { role: 'assistant' as const, content: 'a' },
    { role: 'user' as const, content: 'second' },
    { role: 'assistant' as const, content: 'b' },
  ];

  it('offers Retry on the last answer', () => {
    expect(canRegenerate(messages, 3, false)).toBe(true);
  });

  it('offers nothing on an earlier answer, a question, or while a turn runs', () => {
    expect(canRegenerate(messages, 1, false)).toBe(false);
    expect(canRegenerate(messages, 2, false)).toBe(false);
    expect(canRegenerate(messages, 3, true)).toBe(false);
  });
});

describe('the grant strip', () => {
  const now = Date.parse('2026-11-29T16:00:00Z');
  const later = new Date(now + 40 * 60_000).toISOString();
  const earlier = new Date(now - 1).toISOString();

  it('shows the timed allows of this chat that have not run out', () => {
    const grants = [
      { node: 'mcp/portainer/deploy_stack', chat: 'c1', cell: 'allow', until: later, source: '' },
      { node: 'builtin/http_read', chat: 'c1', cell: 'allow', until: earlier, source: '' },
      { node: 'builtin/http_read', chat: 'c2', cell: 'allow', until: later, source: '' },
      { node: 'builtin/http_read', cell: 'allow', source: '' },
    ];
    expect(runningGrants(grants, 'c1', now).map(grantIdent)).toEqual(['portainer / deploy_stack']);
  });

  it('names a grant by its tool and target', () => {
    expect(grantIdent({ node: 'builtin/memory_write', target: 'drafts/*', cell: 'allow', source: '' })).toBe(
      'memory_write · drafts/*',
    );
  });
});

describe('the demo’s prose', () => {
  // breaks: false joins a wrapped line, but a demo that only reads right because the renderer
  // forgives it is not showing what a model's answer looks like: a paragraph is one line.
  it('does not wrap a sentence across lines', () => {
    const streamed = (steps: ReturnType<typeof openingSteps>): string =>
      steps.map((s) => (s.event.type === 'chat.token' ? s.event.text : '')).join('');
    const texts = [
      ...demoUserChats(Date.now()).flatMap((c) => c.messages.map((m) => m.content ?? '')),
      streamed(openingSteps('c', 'hello', 'ap1')),
      streamed(resumeSteps('c', true)),
      streamed(resumeSteps('c', false)),
    ];
    expect(texts.join('').length).toBeGreaterThan(500);
    for (const text of texts) {
      let fenced = false;
      for (const [i, line] of text.split('\n').entries()) {
        if (line.startsWith('```')) fenced = !fenced;
        const next = text.split('\n')[i + 1];
        if (fenced || !line || !next) continue;
        if (/^(\s*[-*|#]|\s*\d+\.)/.test(next) || /^(\s*[-*|#]|```)/.test(line)) continue;
        expect(`${line}⏎${next}`).not.toMatch(/[a-z,;]⏎[a-z]/);
      }
    }
  });
});
