import type { KindWords } from './kind';

export const FILE: KindWords = {
  kind: 'file',
  label: 'File access',
  ask: (t) => (t ? `Open ${t}?` : 'Open a file?'),
};
