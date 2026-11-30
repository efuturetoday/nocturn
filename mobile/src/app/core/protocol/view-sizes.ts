// Generated from the daemon's register of view kinds (internal/widget, Builtin: RegisterView).
// Do not edit: go test ./internal/widget -run TestViewSizes -update-sizes
import type { WidgetSize } from './nocturn-protocol';

/** Each live view kind's sizes on Home, and the size a widget of it gets when nobody chose. */
export const VIEW_SIZES: Readonly<Record<string, { sizes: readonly WidgetSize[]; size: WidgetSize }>> = {
  chart: { sizes: ['wide', 'tall'], size: 'wide' },
  countdown: { sizes: ['small', 'wide'], size: 'small' },
  list: { sizes: ['wide', 'tall'], size: 'wide' },
  stat: { sizes: ['small', 'wide'], size: 'small' },
  status: { sizes: ['small', 'wide'], size: 'small' },
};
