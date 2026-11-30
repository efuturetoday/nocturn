import { describe, expect, it } from 'vitest';
import { breakParts } from './sheet';

describe('a fact’s identifier', () => {
  it('breaks a URL after its slashes, never inside the scheme or a word', () => {
    expect(breakParts('https://portainer.home.example/mcp')).toEqual(['https://portainer.home.example/', 'mcp']);
    expect(breakParts('http://192.168.1.20:8080/api/v1/mcp?x=1&y=2')).toEqual([
      'http://192.168.1.20:8080/',
      'api/',
      'v1/',
      'mcp?',
      'x=',
      '1&',
      'y=',
      '2',
    ]);
  });

  it('breaks a host or an id without a slash after its dots and hyphens', () => {
    expect(breakParts('vault.home.example')).toEqual(['vault.', 'home.', 'example']);
    expect(breakParts('c1f0e6a2-4b7d')).toEqual(['c1f0e6a2-', '4b7d']);
    expect(breakParts('word')).toEqual(['word']);
  });

  it('keeps every character', () => {
    for (const t of ['https://a.b/c//d', 'a..b', 'x/', '/x', '']) expect(breakParts(t).join('')).toBe(t);
  });
});
