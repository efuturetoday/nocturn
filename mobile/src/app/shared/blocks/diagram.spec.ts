import { describe, expect, it } from 'vitest';
import { DIAGRAM_SECURE, diagramConfig, squareCorners } from './diagram';
import type { ThemeColours } from '../tokens';

const THEME: ThemeColours = {
  dark: true,
  bg: '#0c0d0d',
  surface: '#151616',
  fill: '#242525',
  text: '#e8e5de',
  muted: '#a6a39c',
  faint: '#858379',
  rule: '#242525',
  ruleStrong: '#3a3b3b',
  sans: 'Plex',
  mono: 'Plex Mono',
};

describe('the diagram config', () => {
  it('keeps Mermaid’s own secure keys and adds the theme’s', async () => {
    const { default: mermaid } = await import('mermaid');
    const own = (mermaid.mermaidAPI.defaultConfig as { secure?: string[] }).secure ?? [];
    expect(own.length).toBeGreaterThan(0);
    for (const k of own) expect(DIAGRAM_SECURE).toContain(k);
    for (const k of ['theme', 'themeVariables', 'themeCSS', 'darkMode', 'fontFamily', 'htmlLabels'])
      expect(DIAGRAM_SECURE).toContain(k);
    expect(diagramConfig(THEME)['secure']).toBe(DIAGRAM_SECURE);
  }, 30_000); // Mermaid is a large import

  it('is what a directive in the source cannot change', async () => {
    const { default: mermaid } = await import('mermaid');
    mermaid.initialize(diagramConfig(THEME) as never);
    await mermaid.parse(
      '%%{init: {"theme":"forest","themeCSS":".node{fill:red}","themeVariables":{"primaryColor":"#ff0000"},"securityLevel":"loose"}}%%\n' +
        'flowchart TD\n  A --> B',
    );
    const config = mermaid.mermaidAPI.getConfig() as Record<string, unknown>;
    expect(config['theme']).toBe('base');
    expect(config['securityLevel']).toBe('strict');
    expect(config['themeCSS']).toBe(diagramConfig(THEME)['themeCSS']);
    expect((config['themeVariables'] as Record<string, string>)['primaryColor']).toBe(THEME.surface);
  }, 30_000);
});

describe('squareCorners', () => {
  it('draws an edge’s rounded bend as the corner it rounded, and leaves everything else alone', () => {
    const svg =
      '<svg><path d="M1,2L1,10Q1,15 6,15L20,15" class="flowchart-link" data-edge="true"></path>' +
      '<path d="M0,18 Q 18,0 36,18" class="marker"></path></svg>';
    expect(squareCorners(svg)).toBe(
      '<svg><path d="M1,2L1,10L1,15L6,15L20,15" class="flowchart-link" data-edge="true"></path>' +
        '<path d="M0,18 Q 18,0 36,18" class="marker"></path></svg>',
    );
  });
});
