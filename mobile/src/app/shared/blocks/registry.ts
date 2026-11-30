import type { Type } from '@angular/core';
import type { WidgetSize } from '../../core/protocol/nocturn-protocol';
import { ChartView } from './chart-view';
import { CountdownView } from './countdown-view';
import { DiagramView } from './diagram-view';
import { HtmlView } from './html-view';
import { ListView } from './list-view';
import type { BlockRenderer } from './renderer';
import { StatView } from './stat-view';
import { StatusView } from './status-view';
import { TableView } from './table-view';

/** A kind of block, as the app draws it. */
export interface BlockKind {
  /** What the cap line, and the template picker's kind column, call it. */
  label: string;
  /** The component that draws it. */
  renderer: Type<BlockRenderer>;
  /** Its body is JSON, indented when its source is shown. */
  json?: boolean;
  /** The sizes it reads well at in a panel's cell, as the daemon's view kinds declare them
      (`core/protocol/view-sizes.ts`): `small` half a line (two stand side by side), `wide` a line,
      `tall` a line and taller (more rows, more height). A glance is small or wide; rows and curves are
      wide or tall. */
  sizes: readonly WidgetSize[];
  /** The size a cell of it has when nobody chose one. */
  size: WidgetSize;
  /** It is worth the whole screen: FULL on its cap line, and a finger held on it where it is drawn
      bare (or in a panel's cell) opens it there. A glance (a stat, a state) is not. */
  full: boolean;
  /** It is read where it is pointed at (a chart: hovered, scrubbed, tapped): a tap on it in a cell is
      its own, not the cell's drill-in, which stays a key under it. */
  pointer?: boolean;
}

/**
 * Every kind of block the app draws, by `Block.kind` (the show tools' own word for it, ADR-33) or a
 * live view's kind (ADR-38's views, ADR-40): one registry for everything shown, in every place. The
 * one place a kind is named: a new kind is a renderer component and a line here, and a kind not
 * listed is a box that says it cannot be drawn.
 */
export const BLOCK_KINDS: Readonly<Record<string, BlockKind>> = {
  chart: {
    label: 'Chart',
    renderer: ChartView,
    json: true,
    sizes: ['wide', 'tall'],
    size: 'wide',
    full: true,
    pointer: true,
  },
  table: { label: 'Table', renderer: TableView, json: true, sizes: ['wide', 'tall'], size: 'wide', full: true },
  diagram: { label: 'Diagram', renderer: DiagramView, sizes: ['wide', 'tall'], size: 'wide', full: true },
  html: { label: 'Page', renderer: HtmlView, sizes: ['wide', 'tall'], size: 'wide', full: true },
  stat: { label: 'Stat', renderer: StatView, json: true, sizes: ['small', 'wide'], size: 'small', full: false },
  list: { label: 'List', renderer: ListView, json: true, sizes: ['wide', 'tall'], size: 'wide', full: false },
  countdown: {
    label: 'Time',
    renderer: CountdownView,
    json: true,
    sizes: ['small', 'wide'],
    size: 'small',
    full: false,
  },
  status: { label: 'State', renderer: StatusView, json: true, sizes: ['small', 'wide'], size: 'small', full: false },
};

/** The size a cell of `kind` is drawn at: `size` where the kind allows it, else the kind's default
    (and `wide` for a kind the app does not know). */
export function sizeOf(kind: string, size?: WidgetSize | null): WidgetSize {
  const k = BLOCK_KINDS[kind];
  if (!k) return 'wide';
  return size && k.sizes.includes(size) ? size : k.size;
}
