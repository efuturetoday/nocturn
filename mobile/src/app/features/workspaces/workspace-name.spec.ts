import { describe, expect, it } from 'vitest';
import { NAME_RULE, nameProblem } from './workspace-name';

describe('nameProblem', () => {
  it('accepts what the daemon accepts', () => {
    expect(nameProblem('work', [])).toBeNull();
    expect(nameProblem('a_b-9', [])).toBeNull();
    expect(nameProblem('9lives', [])).toBeNull();
  });
  it('refuses the rest with the rule', () => {
    expect(nameProblem('Work', [])).toBe(NAME_RULE);
    expect(nameProblem('-x', [])).toBe(NAME_RULE);
    expect(nameProblem('a b', [])).toBe(NAME_RULE);
    expect(nameProblem('  ', [])).toContain(NAME_RULE);
  });
  it('refuses a name that exists', () => {
    expect(nameProblem('main', ['main'])).toContain('already exists');
  });
});
