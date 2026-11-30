import { describe, expect, it } from 'vitest';
import { DEMO_SITE } from './demo-site';
import { DEMO_DEVICE } from './is-demo';

describe('the demo site flag', () => {
  it('is off outside the demo-site build, so the apps and the served bundle never start in the demo', () => {
    expect(DEMO_SITE).toBe(false);
    expect(DEMO_DEVICE).toBe('phone');
  });
});
