import type { ThemeColours } from '../tokens';
import { inkRamp } from './ink';

/**
 * A diagram block, drawn from its Mermaid source by Mermaid in the app (ADR-33), loaded the first time
 * a diagram is drawn (`import()`).
 *
 * The source is model output. Mermaid runs at `securityLevel: 'strict'` (labels are text, `click` does
 * nothing, its own DOMPurify pass) and the SVG it makes is shown as an image (`<img>` of a data URL),
 * where no script runs and nothing loads, rather than put into the app's DOM. Labels are SVG text in a
 * system monospace, because an image cannot use the app's own fonts and Mermaid measures them first.
 */

/** The font the diagram is measured and drawn in: one an image has without the app's @font-face. */
export const DIAGRAM_FONT = 'Menlo, ui-monospace, "DejaVu Sans Mono", monospace';

let queue: Promise<unknown> = Promise.resolve();
let seq = 0;

/** Render `source` to SVG text. Throws Mermaid's own reason for a source it cannot read. */
export function renderDiagram(source: string, theme: ThemeColours): Promise<string> {
  // Mermaid is configured globally, so one diagram is drawn at a time.
  const run = queue.then(async () => {
    const { default: mermaid } = await import('mermaid');
    mermaid.initialize(diagramConfig(theme) as never);
    const { svg } = await mermaid.render(`n-diagram-${++seq}`, source);
    return squareCorners(svg);
  });
  queue = run.catch(() => undefined);
  return run;
}

/**
 * The SVG with every edge's corners square. Mermaid 12 rounds a bend of an edge whatever curve it is
 * given, with a quadratic segment whose control point is the bend itself (`Q bend end`), so two
 * straight segments through the bend draw the corner it rounded.
 */
export function squareCorners(svg: string): string {
  const n = '(-?[\\d.]+(?:e-?\\d+)?)';
  const bend = new RegExp(`Q\\s*${n}[ ,]+${n}[ ,]+${n}[ ,]+${n}`, 'g');
  return svg.replace(/<path\b[^>]*>/g, (tag) =>
    /data-edge="true"|flowchart-link/.test(tag)
      ? tag.replace(/\bd="([^"]*)"/, (_, d: string) => `d="${d.replace(bend, 'L$1,$2L$3,$4')}"`)
      : tag,
  );
}

/** The SVG as an image's source. */
export function svgDataUrl(svg: string): string {
  return 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg);
}

/**
 * The keys a diagram's own `%%{init}%%` directive or front matter cannot change: Mermaid's own
 * (`secure` and the security level, start, text size, error rendering, edge count), then the theme,
 * so a source cannot restyle what the app colours (the daemon refuses both forms, the app does not
 * rely on it), and labels as SVG text.
 */
export const DIAGRAM_SECURE = [
  'secure',
  'securityLevel',
  'startOnLoad',
  'maxTextSize',
  'suppressErrorRendering',
  'maxEdges',
  'theme',
  'themeVariables',
  'themeCSS',
  'darkMode',
  'fontFamily',
  'altFontFamily',
  'fontSize',
  'look',
  'handDrawnSeed',
  'htmlLabels',
];

/** Mermaid's configuration: strict, nothing started on its own, the app's ink and hairlines. */
export function diagramConfig(t: ThemeColours): Record<string, unknown> {
  const ramp = inkRamp(t);
  const pies = Object.fromEntries(Array.from({ length: 12 }, (_, i) => [`pie${i + 1}`, ramp[i % ramp.length]]));
  return {
    startOnLoad: false,
    securityLevel: 'strict',
    secure: DIAGRAM_SECURE,
    maxTextSize: 50_000,
    htmlLabels: false,
    flowchart: { htmlLabels: false, curve: 'linear' },
    fontFamily: DIAGRAM_FONT,
    theme: 'base',
    // Mermaid's own look since 11 ("neo") casts shadows and rounds an edge's corners: the classic
    // one draws hairlines and, with a linear curve, square corners.
    look: 'classic',
    // Hairlines, not shadows: the app draws no shadow anywhere. An edge's label stands on the page's
    // colour, whole, so the edge does not run through its words.
    themeCSS:
      '.node rect, .node polygon, .node circle, .node path, .cluster rect { filter: none; }' +
      ` .edgeLabel rect, .edgeLabel .background, .labelBkg { opacity: 1; fill: ${t.bg}; background-color: ${t.bg}; }`,
    darkMode: t.dark,
    themeVariables: {
      darkMode: t.dark,
      fontFamily: DIAGRAM_FONT,
      fontSize: '13px',
      background: t.bg,
      primaryColor: t.surface,
      primaryTextColor: t.text,
      primaryBorderColor: t.ruleStrong,
      secondaryColor: t.fill,
      secondaryTextColor: t.text,
      secondaryBorderColor: t.ruleStrong,
      tertiaryColor: t.bg,
      tertiaryTextColor: t.text,
      tertiaryBorderColor: t.rule,
      mainBkg: t.surface,
      nodeBorder: t.ruleStrong,
      nodeTextColor: t.text,
      textColor: t.text,
      titleColor: t.text,
      lineColor: t.muted,
      edgeLabelBackground: t.bg,
      clusterBkg: t.bg,
      clusterBorder: t.rule,
      noteBkgColor: t.fill,
      noteTextColor: t.text,
      noteBorderColor: t.ruleStrong,
      actorBkg: t.surface,
      actorBorder: t.ruleStrong,
      actorTextColor: t.text,
      actorLineColor: t.muted,
      signalColor: t.text,
      signalTextColor: t.text,
      labelBoxBkgColor: t.surface,
      labelBoxBorderColor: t.ruleStrong,
      labelTextColor: t.text,
      loopTextColor: t.text,
      activationBkgColor: t.fill,
      activationBorderColor: t.ruleStrong,
      sequenceNumberColor: t.bg,
      pieStrokeColor: t.bg,
      pieOuterStrokeColor: t.rule,
      pieTitleTextColor: t.text,
      pieSectionTextColor: t.bg,
      pieLegendTextColor: t.text,
      ...pies,
    },
  };
}
