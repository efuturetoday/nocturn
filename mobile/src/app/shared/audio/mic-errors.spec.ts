import { describe, it, expect } from 'vitest';
import { describeMicError } from './mic-errors';

describe('describeMicError', () => {
  it.each([
    ['NotAllowedError', 'denied'],
    ['SecurityError', 'denied'],
    ['NotFoundError', 'missing'],
    ['NotReadableError', 'busy'],
    ['SomethingElse', 'unknown'],
  ])('%s is %s', (name, kind) => {
    expect(describeMicError({ name }).kind).toBe(kind);
  });

  it('tells the person where to turn the microphone on when it was refused', () => {
    expect(describeMicError({ name: 'NotAllowedError' }).message).toMatch(/Settings/);
  });

  it('copes with something that is not an error object at all', () => {
    expect(describeMicError(undefined).kind).toBe('unknown');
    expect(describeMicError('boom').kind).toBe('unknown');
  });
});
