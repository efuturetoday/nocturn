import { describe, expect, it } from 'vitest';
import type { ChatMessageView } from '../../../core/services/chat-view';
import { explainFailure, failedTurn } from './failure';

const msg = (role: 'user' | 'assistant', over: Partial<ChatMessageView> = {}): ChatMessageView => ({
  role,
  content: '',
  thinking: '',
  tools: [],
  pending: false,
  ...over,
});

describe('explainFailure', () => {
  it('names the model endpoint’s common answers in words', () => {
    expect(explainFailure('openai: POST https://x/v1/chat/completions: HTTP 404: model not found')).toEqual({
      reason: 'The model endpoint said Not Found (404). Check the server’s model settings.',
      model: true,
    });
    expect(explainFailure('status 401 Unauthorized').reason).toContain('refused the credentials (401)');
    expect(explainFailure('HTTP 402').reason).toContain('payment (402)');
    expect(explainFailure('HTTP 429: slow down')).toEqual({
      reason: 'Rate limited by the model provider (429). Try again in a moment.',
      model: false,
    });
    expect(explainFailure('HTTP 503').reason).toBe('The model provider had a problem (503). Try again in a moment.');
  });

  it('tells a network failure and a timeout', () => {
    expect(explainFailure('dial tcp 10.0.0.2:8080: connection refused').model).toBe(true);
    expect(explainFailure('context deadline exceeded').reason).toBe('The model took too long to answer. Try again.');
  });

  it('keeps an unknown error to its first line, trimmed', () => {
    expect(explainFailure('boom\nstack…').reason).toBe('boom');
    expect(explainFailure('x'.repeat(300)).reason).toHaveLength(140);
    expect(explainFailure('   ').reason).toBe('The answer failed.');
    expect(explainFailure('read 5000 tokens').reason).toBe('read 5000 tokens');
  });
});

describe('failedTurn', () => {
  const own = msg('user', { content: 'hello' });

  it('shows after a reload from the chat’s stored err, with the owner’s message to retry', () => {
    const f = failedTurn([own], false, undefined, 'HTTP 404');
    expect(f?.reason).toContain('Not Found (404)');
    expect(f?.retry).toEqual({ text: 'hello', images: [], resend: false });
  });

  it('shows the turn’s own error as it streamed', () => {
    const f = failedTurn([own, msg('assistant', { error: 'HTTP 429' })], false, undefined, undefined);
    expect(f?.reason).toContain('Rate limited');
  });

  it('shows a refusal that came before any turn, and sends a refused message again as it was', () => {
    const f = failedTurn([own], false, { text: 'model "x" cannot see pictures', retry: false }, undefined);
    expect(f?.reason).toContain('cannot see');
    expect(f?.retry?.resend).toBe(true);
  });

  it('retries the failed turn on the daemon, not as a new message, after its own retry was refused', () => {
    const f = failedTurn([own], false, { text: 'chat.retry: model "x" cannot see pictures', retry: true }, 'HTTP 404');
    expect(f?.reason).toContain('cannot see');
    expect(f?.retry?.resend).toBe(false);
  });

  it('is gone once a later turn succeeded or one runs', () => {
    const answered = [own, msg('assistant', { content: 'hi' })];
    expect(failedTurn(answered, false, undefined, 'HTTP 404')).toBeNull();
    expect(failedTurn([own], true, undefined, 'HTTP 404')).toBeNull();
    expect(failedTurn([own], false, undefined, undefined)).toBeNull();
  });

  it('says nothing of a stop', () => {
    expect(
      failedTurn([own, msg('assistant', { error: 'cancelled' })], false, undefined, 'context canceled'),
    ).toBeNull();
  });

  it('retries pictures and a recording as they were sent', () => {
    const image = { ref: 'r1', mime: 'image/png' } as never;
    const f = failedTurn([msg('user', { content: '', images: [image] })], false, undefined, 'HTTP 500');
    expect(f?.retry?.images).toEqual([image]);
  });
});
